package main

import (
	"encoding/json"
	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"strings"
	"testing"
)

type progressJourney struct {
	t    *testing.T
	call func(string, remote.Request, int) remote.Response
	id   uuid.UUID
}

func (j progressJourney) create(kind string, upstream uuid.UUID, gate string) uuid.UUID {
	j.t.Helper()
	plan := &db.BoardPlan{Type: kind, Prepared: kind != "milestone", Criteria: []string{"Works"}}
	if upstream != uuid.Nil {
		plan.Dependencies = []uuid.UUID{upstream}
	}
	if gate != "" {
		plan.DependencyGates = map[string]string{upstream.String(): gate}
	}
	child := uuid.New()
	raw, _ := json.Marshal(db.BoardEdit{Title: kind, Tags: []string{}, Move: true, Parent: &j.id, Plan: plan, Description: "test"})
	j.call("manage", remote.Request{Kind: "task", Object: child, Task: raw}, 200)
	return child
}
func (j progressJourney) ready(id uuid.UUID, want bool, commit string) {
	j.t.Helper()
	c := j.call("context", remote.Request{Ticket: id}, 200)
	var req db.Requirements
	if json.Unmarshal(c.Context, &req) != nil || req.Ready == nil || *req.Ready != want || !strings.Contains(string(c.Context), commit) {
		j.t.Fatal(string(c.Context))
	}
}
func (j progressJourney) submit(id uuid.UUID) {
	j.t.Helper()
	c := j.call("context", remote.Request{Ticket: id}, 200)
	in := remote.Request{Ticket: id, Snapshot: *c.Snapshot, Version: c.Version}
	in.Version = j.call("claim", in, 200).Version
	in.Workspace = json.RawMessage(`{"checkout":"isolated"}`)
	run := j.call("start", in, 200)
	j.call("complete", remote.Request{Ticket: id, Snapshot: *c.Snapshot, Execution: *run.Execution, Version: run.Version, Summary: "verified", Kind: "milestone_result", Evidence: map[string]string{"AC-1": "verified"}}, 200)
}
func (j progressJourney) read() db.MilestoneProgress {
	j.t.Helper()
	var p db.MilestoneProgress
	c := j.call("manage", remote.Request{Kind: "milestone_progress", Ticket: j.id}, 200)
	if err := json.Unmarshal(c.Context, &p); err != nil {
		j.t.Fatal(err)
	}
	return p
}
func (j progressJourney) progress(n int, gap string) {
	j.t.Helper()
	p := j.read()
	if p.Total != 23 || p.Implemented != n || p.Goal != "verify" || p.Ready != (gap == "") || gap != "" && (len(p.Gaps) != 1 || !strings.HasSuffix(p.Gaps[0], ":"+gap)) {
		j.t.Fatal(p.Total, p.Implemented, p.Gaps, p.Ready, p.Goal)
	}
	j.t.Log(n, p.Total, p.Gaps, p.Ready)
}
