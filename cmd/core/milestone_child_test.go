package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

func (j progressJourney) newScope() progressJourney {
	j.t.Helper()
	j.id = uuid.New()
	j.call("manage", remote.Request{Kind: "task", Object: j.id, Task: json.RawMessage(`{"Title":"release","Tags":[],"Goal":"verify","Plan":{"Type":"milestone","Criteria":["watch"]}}`)}, 200)
	return j
}

func (j progressJourney) crossScopeDependency() {
	j.t.Helper()
	old, next := j.newScope(), j.newScope()
	up := old.create("general", uuid.Nil, "")
	child := next.create("general", up, "")
	next.ready(child, false, "")
	c := j.call("context", remote.Request{Ticket: up}, 200)
	in := remote.Request{Kind: "force_close_preview", Object: up, Key: uuid.New(), Version: c.Version}
	preview := j.call("manage", in, 200)
	in.Kind, in.Source, in.Key, in.Summary = "force_close", in.Key.String(), uuid.New(), "isolated owner closure fixture"
	in.Task, _ = json.Marshal(map[string]any{"owner_authorized": true, "ticket_key": preview.TicketKey})
	j.call("manage", in, 200)
	next.ready(child, true, "closed_unverified")
	next.ready(child, true, `"completion_id":null`)
	for _, gate := range []string{"merged", "deployed"} {
		next.ready(next.create("general", up, gate), false, "")
	}
	old.ready(old.create("general", up, ""), false, "")
	next.submit(child)
	c = j.call("context", remote.Request{Ticket: child}, 200)
	close := remote.Request{Kind: "milestone_child", Ticket: child, Snapshot: *c.Snapshot, Version: c.Version, Key: uuid.New()}
	j.call("complete", close, 200)
	j.call("complete", close, 200)
	close.Key = uuid.New()
	j.call("complete", close, 409)
	// A returned local completion becomes actionable again, without
	// invalidating any other child or confusing its old receipt with a pass.
	p := next.read()
	c = j.call("context", remote.Request{Ticket: next.id}, 200)
	issue, _ := json.Marshal(db.GoalReview{Manifest: p.Manifest, Issue: "ticket", Ticket: child})
	j.call("complete", remote.Request{Kind: "milestone_review", Ticket: next.id, Snapshot: *c.Snapshot, Version: c.Version, Task: issue, Summary: "repair"}, 200)
	if j.call("context", remote.Request{Ticket: child}, 200).State != "in_progress" {
		j.t.Fatal("returned child")
	}
	next.submit(child)
	j.t.Log("force-closed predecessor without handoff releases ordinary cross-milestone claim and start only")
}

func (j progressJourney) mergedBeforeRegistration() {
	j.t.Helper()
	j = j.newScope()
	c := j.call("context", remote.Request{Ticket: j.id}, 200)
	j.call("manage", remote.Request{Kind: "milestone_baseline", Object: j.id, Snapshot: *c.Snapshot, Task: json.RawMessage(`{"requirements":"r1","contract":"api","verification":"e2e","environment":"test","gaps":[],"github_id":42,"repository":"team/result","branch":"ms/early","target_branch":"main","base_commit":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","protection":"direct"}`)}, 200)
	f := &integrationFixture{chain: map[string][2]string{}}
	old := http.DefaultTransport
	http.DefaultTransport = f
	defer func() { http.DefaultTransport = old }()
	base := strings.Repeat("b", 40)
	before := base
	var last uuid.UUID
	for i := range 7 {
		branch := fmt.Sprintf("feature/child-%d", i)
		child := uuid.New()
		raw, _ := json.Marshal(db.BoardEdit{Title: branch, Tags: []string{}, Move: true, Parent: &j.id, Description: "unit", Plan: &db.BoardPlan{Type: "code", Prepared: true, WorkBranch: branch, Criteria: []string{"unit"}}})
		j.call("manage", remote.Request{Object: child, Kind: "task", Task: raw}, 200)
		c := j.call("context", remote.Request{Ticket: child}, 200)
		in := remote.Request{Ticket: child, Snapshot: *c.Snapshot, Version: c.Version}
		in.Version = j.call("claim", in, 200).Version
		in.Workspace, _ = json.Marshal(map[string]any{"checkout": "/" + branch, "github_id": 42, "branch": branch, "target_branch": "ms/early", "base_commit": before, "integration_head": before, "dirty": false, "milestone_id": j.id, "baseline_revision": 1, "protection": "direct"})
		run := j.call("start", in, 200)
		source, after := fmt.Sprintf("%040x", 100+i), fmt.Sprintf("%040x", 200+i)
		if i == 6 {
			after = strings.Repeat("8", 40)
		}
		f.tip = after
		f.chain[after] = [2]string{before, source}
		raw, _ = json.Marshal(map[string]any{"result_commit": source, "changed_paths": []string{"file"}, "unit_tests": map[string]string{"status": "passed", "command": "go test", "evidence": "ok"}})
		receipt := j.call("complete", remote.Request{Kind: "milestone_result", Ticket: child, Execution: *run.Execution, Snapshot: *c.Snapshot, Version: run.Version, Task: raw, Summary: "unit", Evidence: map[string]string{"AC-1": "verified"}}, 200)
		var view db.MilestoneResultView
		if json.Unmarshal(receipt.Context, &view) != nil || view.Current == nil {
			j.t.Fatal("handoff")
		}
		raw, _ = json.Marshal(map[string]any{"result_id": view.Current.ID, "baseline_revision": 1, "before": before, "after": after})
		req := remote.Request{Kind: "milestone_integrate", Ticket: child, Version: receipt.Version, Snapshot: *c.Snapshot, Task: raw, Key: uuid.New()}
		if got := j.call("manage", req, 200); got.State != "done" || got.Version != receipt.Version+1 {
			j.t.Fatal("integration receipt", got.State)
		}
		j.call("manage", req, 200)
		if current := j.call("context", remote.Request{Ticket: child}, 200); current.State != "done" || current.Version != receipt.Version+1 {
			j.t.Fatal("child", i, current.State)
		}
		before, last = after, child
	}
	next := j.newScope()
	gated := next.create("general", last, "merged")
	next.ready(gated, false, "")
	next.ready(next.create("general", last, ""), true, before)
	p := j.read()
	if p.Total != 7 || p.Implemented != 7 || !p.Ready || p.State == "done" || len(p.Deliveries) != 0 {
		j.t.Fatal(p.Gaps, p.State)
	}
	for _, x := range p.Items {
		if x.State != "done" || x.Result == nil || x.Integration == nil {
			j.t.Fatal(x.Key)
		}
	}
	c = j.call("context", remote.Request{Ticket: j.id}, 200)
	v := db.PublicationRequest{Candidate: db.Candidate{Manifest: p.Manifest, Repository: 42, Base: base, Head: before, Checks: map[string]db.PassingCheck{}, Remaining: "none"}, PR: 51, Result: strings.Repeat("7", 40)}
	submit := func() remote.Request {
		raw, _ := json.Marshal(v)
		return remote.Request{Kind: "milestone_delivery", Ticket: j.id, Key: uuid.New(), Snapshot: *c.Snapshot, Version: c.Version, Task: raw}
	}
	f.chain[v.Result] = [2]string{base, before}
	f.merged = true
	j.call("manage", submit(), 422)
	for _, k := range []string{"integration", "e2e", "build", "regression", "goal"} {
		v.Checks[k] = db.PassingCheck{Passed: true, Evidence: "pass"}
	}
	f.wrong = true
	j.call("manage", submit(), 422)
	f.wrong = false
	pulls := f.pulls
	in := submit()
	j.call("manage", in, 200)
	j.call("manage", in, 200)
	p = j.read()
	if f.pulls != pulls+1 || len(p.Deliveries[42].Contributions) != 7 || len(p.DeliveryGaps) != 0 {
		j.t.Fatal(p.DeliveryGaps, f.pulls)
	}
	j.closeVerified()
	next.ready(gated, true, v.Result)
	next.ready(next.create("general", last, "deployed"), false, "")
	j.t.Log("7 closed children, 1 reconciled PR, no duplicate publication")
}
