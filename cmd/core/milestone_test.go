package main

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

type milestoneContext struct {
	Ticket struct {
		Type       string
		Branch     string `json:"work_branch"`
		Target     string `json:"target_branch"`
		Gate       string `json:"completion_gate"`
		Definition json.RawMessage
	}
	Scope *struct {
		ID          uuid.UUID `json:"ticket_id"`
		Parent      uuid.UUID `json:"parent_id"`
		Source      uuid.UUID `json:"goal_source"`
		Available   bool      `json:"goal_available"`
		Version     int       `json:"task_version"`
		GoalVersion int       `json:"goal_version"`
	} `json:"milestone"`
	Ancestors []struct {
		ID         uuid.UUID `json:"ticket_id"`
		Definition struct {
			Goal       string
			Acceptance []struct{ Text string }
		}
	}
}

func readMilestone(t *testing.T, data json.RawMessage) milestoneContext {
	t.Helper()
	var c milestoneContext
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func testMilestoneTree(t *testing.T, project, native uuid.UUID, send func(string, remote.Request, int) remote.Response) {
	call := func(action string, in remote.Request, want int) remote.Response {
		t.Helper()
		in.Native = native.String()
		in.Project = project
		return send(action, in, want)
	}
	view := func(id uuid.UUID) remote.Response { return call("context", remote.Request{Ticket: id}, 200) }
	edit := func(id uuid.UUID, v int64, data any) remote.Request {
		raw, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		return remote.Request{Object: id, Key: uuid.New(), Version: v, Kind: "task", Task: raw}
	}
	create := func(kind, goal string, parent *uuid.UUID) uuid.UUID {
		id := uuid.New()
		task := db.BoardEdit{Title: kind, Tags: []string{"preserve"}, Goal: &goal, Description: "keep", Move: parent != nil, Parent: parent, Plan: &db.BoardPlan{Type: kind, Criteria: []string{"usable"}}}
		if kind == "code" {
			task.Plan.WorkBranch = "feature/keep"
			task.Plan.TargetBranch = "release"
		}
		call("manage", edit(id, 0, task), 200)
		return id
	}
	convert := func(id uuid.UUID, kind string) remote.Request {
		return edit(id, view(id).Version, map[string]any{"Plan": map[string]string{"Type": kind}})
	}
	outer := create("milestone", "outer", nil)
	inner := create("general", "inner", &outer)
	middle := create("general", "", &inner)
	leaf := create("general", "local", &middle)
	prior := view(leaf)
	if s := readMilestone(t, prior.Context).Scope; s == nil || s.ID != outer {
		t.Fatal("missing outer milestone")
	}
	before := view(inner)
	change := convert(inner, "milestone")
	first := call("manage", change, 200)
	if second := call("manage", change, 200); second.Version != first.Version {
		t.Fatal("replayed conversion changed version")
	}
	change.Key = uuid.New()
	call("manage", change, 409)
	after := view(inner)
	history := call("history", remote.Request{Object: inner}, 200)
	var h struct {
		Tasks []struct{ Type string }
		Edits []struct{ Type string } `json:"ticket_edits"`
	}
	if json.Unmarshal(history.Context, &h) != nil || len(h.Tasks) != 1 || h.Tasks[0].Type != "milestone" ||
		len(h.Edits) != 2 || h.Edits[0].Type != "milestone" || h.Edits[1].Type != "general" {
		t.Fatal("type history differs from committed conversions")
	}
	if after.TicketKey != before.TicketKey || after.Version != before.Version+1 || string(readMilestone(t, before.Context).Ticket.Definition) != string(readMilestone(t, after.Context).Ticket.Definition) {
		t.Fatal("conversion lost identity or requirements")
	}
	current := view(leaf)
	s := readMilestone(t, current.Context).Scope
	if *current.Snapshot == *prior.Snapshot || s == nil || s.ID != inner || s.Parent != outer || s.Source != inner || !s.Available || s.Version != 2 || s.GoalVersion != 2 {
		t.Fatalf("nested scope: %+v", s)
	}
	call("manage", convert(inner, "general"), 200)
	if s := readMilestone(t, view(leaf).Context).Scope; s == nil || s.ID != outer {
		t.Fatal("stale inner milestone after revert")
	}
	empty := create("milestone", "", nil)
	move := func(parent *uuid.UUID) {
		call("manage", edit(middle, view(middle).Version, map[string]any{"Move": true, "Parent": parent}), 200)
	}
	move(&empty)
	if s := readMilestone(t, view(leaf).Context).Scope; s == nil || s.ID != empty || s.Available || s.Source != uuid.Nil {
		t.Fatalf("stale goal after move: %+v", s)
	}
	move(nil)
	if readMilestone(t, view(leaf).Context).Scope != nil {
		t.Fatal("ordinary tree inherited a milestone")
	}
	referenced := uuid.New()
	call("manage", edit(referenced, 0, map[string]any{
		"Title": "linked", "Tags": []string{}, "Parent": outer, "Move": true, "GoalSource": outer,
		"Plan": map[string]string{"Type": "milestone"},
	}), 200)
	if s := readMilestone(t, view(referenced).Context).Scope; s == nil || !s.Available || s.Source != outer {
		t.Fatal("missing explicit reference")
	}
	call("manage", edit(referenced, view(referenced).Version, map[string]any{"Move": true, "Parent": inner}), 200)
	call("manage", edit(inner, view(inner).Version, map[string]any{"Move": true, "Parent": nil}), 200)
	if s := readMilestone(t, view(referenced).Context).Scope; s == nil || s.Available || s.Source != uuid.Nil {
		t.Fatal("reparenting silently substituted another goal")
	}
	code := create("code", "ship", nil)
	call("manage", convert(code, "milestone"), 200)
	call("manage", convert(code, "general"), 400)
	for _, kind := range []string{"milestone", "code"} {
		if kind == "code" {
			call("manage", convert(code, "code"), 200)
		}
		card := readMilestone(t, view(code).Context).Ticket
		if card.Type != kind || card.Gate != "merged" || card.Branch != "feature/keep" || card.Target != "release" {
			t.Fatalf("lost branch protection: %+v", card)
		}
	}
}
