package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

func testResultHandoff(t *testing.T, send func(string, bool, remote.Request, int) remote.Response) {
	create := func(kind string, parent *uuid.UUID) uuid.UUID {
		t.Helper()
		id := uuid.New()
		goal := "shared outcome"
		plan := &db.BoardPlan{Type: kind, Prepared: kind != "milestone", Criteria: []string{"Works", "Documented"}}
		if kind == "code" {
			plan.WorkBranch = "feature/local"
			plan.TargetBranch = "integration"
		}
		edit := db.BoardEdit{Title: kind, Tags: []string{}, Description: "test", Goal: &goal, Move: parent != nil, Parent: parent, Plan: plan}
		if parent != nil && kind == "general" {
			source := parent.String()
			edit.Goal, edit.GoalSource = nil, &source
		}
		raw, err := json.Marshal(edit)
		if err != nil {
			t.Fatal(err)
		}
		send("manage", false, remote.Request{Kind: "task", Object: id, Key: uuid.New(), Task: raw}, 200)
		return id
	}
	read := func(id uuid.UUID) db.MilestoneResultView {
		t.Helper()
		receipt := send("manage", true, remote.Request{Kind: "milestone_results", Ticket: id}, 200)
		var v db.MilestoneResultView
		if err := json.Unmarshal(receipt.Context, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	start := func(id uuid.UUID, second, code bool) remote.Request {
		t.Helper()
		c := send("context", second, remote.Request{Ticket: id}, 200)
		in := remote.Request{Ticket: id, Snapshot: *c.Snapshot, Version: c.Version, Key: uuid.New()}
		in.Version = send("claim", second, in, 200).Version
		if second && read(id).Current != nil {
			t.Fatal("old result survived new claim")
		}
		in.Workspace = json.RawMessage(`{"checkout":"isolated"}`)
		if code {
			in.Workspace = json.RawMessage(`{"checkout":"isolated","github_id":42,"branch":"feature/local","target_branch":"integration","base_commit":"cccccccccccccccccccccccccccccccccccccccc","dirty":false}`)
		}
		in.Key = uuid.New()
		run := send("start", second, in, 200)
		return remote.Request{Ticket: id, Snapshot: *c.Snapshot, Key: uuid.New(), Version: run.Version, Execution: *run.Execution, Kind: "milestone_result", Summary: "ready", Evidence: map[string]string{"AC-1": "verified", "AC-2": "docs"}}
	}
	ordinary := start(create("general", nil), false, false)
	send("complete", false, ordinary, 400)
	milestone := create("milestone", nil)
	general := start(create("general", &milestone), false, false)
	send("complete", false, general, 200)
	if v := read(general.Ticket); v.Current == nil || v.Current.Type != "general" || v.Current.ResultCommit != "" {
		t.Fatal("non-code handoff")
	}
	id := create("code", &milestone)
	in := start(id, false, true)
	const code = `{"result_commit":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","changed_paths":["src/main.go"],"unit_tests":{"status":"passed","command":"go test ./src","evidence":"ok"}}`
	reject := func(raw string, want int) {
		t.Helper()
		in.Task = json.RawMessage(raw)
		in.Key = uuid.New()
		send("complete", false, in, want)
	}
	reject("{}", 400)
	reject(strings.Replace(code, "passed", "failed", 1), 422)
	reject(strings.Replace(code, "src/main.go", "../escape", 1), 400)
	delete(in.Evidence, "AC-2")
	reject(code, 400)
	in.Evidence["AC-2"] = "documented"
	bad := in
	bad.Key, bad.Snapshot = uuid.New(), uuid.New()
	send("complete", false, bad, 409)
	in.Key = uuid.New()
	send("complete", true, in, 409)
	in.Key = uuid.New()
	first := send("complete", false, in, 200)
	replay := send("complete", false, in, 200)
	if first.Version != replay.Version || first.State != "in_progress" {
		t.Fatal("bad receipt")
	}
	in.Key = uuid.New()
	send("complete", false, in, 409)
	c := send("context", false, remote.Request{Ticket: id}, 200)
	v := read(id)
	if c.Assigned || c.Execution != nil || c.State != "in_progress" || v.Status != "pending_integration" || len(v.History) != 1 || v.Current == nil || v.Current.Milestone != milestone || v.Current.Execution != in.Execution || v.Current.BaseCommit != strings.Repeat("c", 40) || v.Current.ResultCommit != strings.Repeat("a", 40) || v.Current.Repository != 42 || v.Current.Branch != "feature/local" || v.Current.Target != "integration" || v.Current.UnitTests.Status != "passed" || len(v.Current.ChangedPaths) != 1 {
		t.Fatalf("invalid result: %+v", v)
	}
	revision := start(id, true, true)
	revision.Task = json.RawMessage(strings.ReplaceAll(code, strings.Repeat("a", 40), strings.Repeat("b", 40)))
	send("complete", true, revision, 200)
	after := read(id)
	if after.Current == nil || len(after.History) != 2 || after.History[1].ID != v.Current.ID || after.Current.ID != after.History[0].ID || after.Current.Execution != revision.Execution || after.Current.Version <= v.Current.Version {
		t.Fatal("invalid rework history")
	}
}
