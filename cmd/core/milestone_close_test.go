package main

import (
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

func (j progressJourney) closeVerified() {
	j.t.Helper()
	current := j.call("context", remote.Request{Ticket: j.id}, 200)
	p := j.read()
	steps := []string{"A upload", "B download", "equal content"}
	v := db.GoalReview{Manifest: p.Manifest, Goal: p.Goal, Entry: "fixture", Scenarios: []db.GoalScenario{{Criterion: "AC-1", Environment: "isolated", Version: strings.Repeat("1", 40), Expected: steps, Observed: []string{"A upload", "A download", "equal content"}, Passed: true, Evidence: "fixture comparison"}}}
	if pub, ok := p.Deliveries[42]; ok {
		v.Scenarios[0].Version = pub.Result
	}
	request := func() remote.Request {
		raw, _ := json.Marshal(v)
		return remote.Request{Ticket: j.id, Key: uuid.New(), Snapshot: *current.Snapshot, Version: current.Version, Kind: "milestone_close", Task: raw, Summary: "verified", Evidence: map[string]string{"AC-1": "verified", "goal.status": "achieved", "goal.result": "observed", "goal.evidence": "scenario", "goal.gaps": "none"}}
	}
	j.call("complete", request(), 422)
	v.Scenarios[0].Observed = steps
	v.Runtime = "unverified"
	j.call("complete", request(), 422)
	v.Runtime = ""
	in := request()
	j.call("complete", in, 200)
	j.call("complete", in, 200)
	j.call("complete", request(), 409)
	view := j.read()
	if view.Review == nil || view.Review.Status != "achieved" || view.State != "done" || len(view.Deliveries) != len(p.Deliveries) {
		j.t.Fatal(view.Review, view.State, view.DeliveryGaps)
	}
	for _, x := range p.Items {
		if got := j.call("context", remote.Request{Ticket: x.Ticket}, 200); got.State != "done" {
			j.t.Fatal(x.Key, got.State)
		}
	}
	j.t.Log("verified and reread children and milestone", p.Total)
}

func (j progressJourney) nestedValidation() {
	j.t.Helper()
	j.call("manage", remote.Request{Object: j.id, Kind: "task", Task: json.RawMessage(`{"Title":"outer","Tags":[],"Goal":"Read archive","Plan":{"Type":"milestone","Criteria":["Read"]}}`)}, 200)
	inner := progressJourney{j.t, j.call, uuid.New()}
	j.call("manage", remote.Request{Object: inner.id, Kind: "task", Task: json.RawMessage(`{"Title":"inner","Tags":[],"Goal":"Write archive","Move":true,"Parent":"` + j.id.String() + `","Plan":{"Type":"milestone","Criteria":["Write"]}}`)}, 200)
	first := inner.create("general", uuid.Nil, "")
	inner.submit(first)
	second := inner.create("general", uuid.Nil, "")
	inner.submit(second)
	if p := j.read(); p.Total != 1 || p.Ready || p.Items[0].Status != "inner_validation" {
		j.t.Fatal("premature validation", p.Gaps)
	}
	validate := func(scope progressJourney, step string) {
		j.t.Helper()
		p := scope.read()
		c := scope.call("context", remote.Request{Ticket: scope.id}, 200)
		s := db.GoalScenario{Criterion: "AC-1", Environment: "lab", Version: "v1", Expected: []string{step}, Observed: []string{step}, Passed: true, Evidence: "fixture"}
		raw, _ := json.Marshal(db.GoalReview{Manifest: p.Manifest, Goal: p.Goal, Entry: "archive", Scenarios: []db.GoalScenario{s}})
		scope.call("complete", remote.Request{Kind: "milestone_close", Ticket: scope.id, Version: c.Version, Snapshot: *c.Snapshot, Summary: step, Task: raw,
			Evidence: map[string]string{"AC-1": step, "goal.result": step, "goal.status": "achieved", "goal.evidence": "fixture", "goal.gaps": "none"}}, 200)
	}
	validate(inner, "write")
	p, child := j.read(), inner.read()
	if child.State == "done" || child.Total != 2 || child.Review == nil || child.Review.Status != "validated" ||
		!p.Ready || p.Implemented != 1 || p.Total != 1 || p.Items[0].InnerManifest != child.Manifest || child.Manifest == "" {
		j.t.Fatal("lost nested proof", p.Gaps, child.State)
	}
	validate(j, "read")
	for _, id := range []uuid.UUID{j.id, inner.id, first, second} {
		if j.call("context", remote.Request{Ticket: id}, 200).State != "done" {
			j.t.Fatal("unfinished nested scope", id)
		}
	}
}
