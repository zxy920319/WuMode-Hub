package main

import (
	"encoding/json"
	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"strings"
	"time"
)

func (j progressJourney) publish(f *integrationFixture) {
	j.t.Helper()
	c := j.call("context", remote.Request{Ticket: j.id}, 200)
	p := j.read()
	v := db.PublicationRequest{Candidate: db.Candidate{Manifest: p.Manifest, Repository: 42, Base: strings.Repeat("b", 40), Head: strings.Repeat("f", 40), Checks: map[string]db.PassingCheck{}, Remaining: "none"}}
	for _, k := range []string{"integration", "e2e", "build", "regression", "goal"} {
		v.Checks[k] = db.PassingCheck{Passed: true, Evidence: "passed " + k}
	}
	request := func(kind string) remote.Request {
		raw, _ := json.Marshal(v)
		return remote.Request{Key: uuid.New(), Kind: kind, Ticket: j.id, Version: c.Version, Snapshot: *c.Snapshot, Task: raw}
	}
	v.Manifest = "old"
	j.call("manage", request("milestone_candidate"), 409)
	v.Manifest = p.Manifest
	f.merged = true
	j.call("manage", request("milestone_candidate"), 422)
	f.merged = false
	// Candidate moved, then an unrelated candidate missing a contribution.
	f.candidate = true
	j.call("manage", request("milestone_candidate"), 422)
	v.Head = strings.Repeat("9", 40)
	f.reject = true
	j.call("manage", request("milestone_candidate"), 422)
	f.candidate, f.reject = false, false
	v.Head = strings.Repeat("f", 40)
	candidate := request("milestone_candidate")
	f.limited = true
	j.call("manage", candidate, 429)
	f.limited = false
	calls := f.calls
	j.call("manage", candidate, 429)
	if f.calls != calls || len(j.read().Deliveries) != 0 {
		j.t.Fatal("cooldown contacted provider or recorded candidate")
	}
	time.Sleep(2100 * time.Millisecond)
	j.call("manage", candidate, 200)
	calls = f.calls
	j.call("manage", candidate, 200)
	if f.calls != calls || j.read().Deliveries[42].Revision != 1 {
		j.t.Fatal("candidate replay was not idempotent")
	}
	v.Previous = 1
	v.PR = 51
	v.Result = strings.Repeat("1", 40)
	f.wrong = true
	f.merged = true
	j.call("manage", request("milestone_delivery"), 422)
	f.wrong = false
	pulls := f.pulls
	in := request("milestone_delivery")
	j.call("manage", in, 200)
	j.call("manage", in, 200)
	view := j.read()
	proof := view.Deliveries[42]
	if len(view.DeliveryGaps) != 1 || view.DeliveryGaps[0] != "team/tool:candidate" || len(proof.Contributions) != 2 || proof.Result != v.Result || proof.PR != 51 || f.pulls != pulls+1 {
		j.t.Fatal(view.DeliveryGaps, proof, f.pulls)
	}
	j.t.Log("verified PR reads", f.pulls-pulls, "contributions", len(proof.Contributions))
	v.Repository = 93
	v.Previous = 0
	v.Result = ""
	v.PR = 0
	v.Extra = map[string]string{p.Items[0].Key: strings.Repeat("d", 40)}
	f.merged = false
	j.call("manage", request("milestone_candidate"), 200)
	v.Previous = 1
	v.Result = strings.Repeat("1", 40)
	v.PR = 51
	f.merged = true
	f.wrong = true
	j.call("manage", request("milestone_delivery"), 422)
	partial := j.read()
	if len(partial.DeliveryGaps) != 1 || partial.DeliveryGaps[0] != "team/tool:merge" || !proof.Matches(partial.Deliveries[42]) {
		j.t.Fatal(partial.DeliveryGaps)
	}
	f.wrong = false
	pulls = f.pulls
	j.call("manage", request("milestone_delivery"), 200)
	final := j.read()
	if len(final.DeliveryGaps) != 0 || len(final.Deliveries) != 2 || f.pulls != pulls+1 || !proof.Matches(final.Deliveries[42]) {
		j.t.Fatal("partial recovery", final.DeliveryGaps)
	}
	j.t.Log("recovered second repository without a new first PR read")
}
