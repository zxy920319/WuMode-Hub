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
	if view.Review == nil || view.Review.Status != "achieved" || view.State != "done" || len(view.Deliveries) != 2 {
		j.t.Fatal(view.Review, view.State, view.DeliveryGaps)
	}
	for _, x := range p.Items {
		if got := j.call("context", remote.Request{Ticket: x.Ticket}, 200); got.State != "done" {
			j.t.Fatal(x.Key, got.State)
		}
	}
	j.t.Log("verified and reread 23 children and milestone")
}
