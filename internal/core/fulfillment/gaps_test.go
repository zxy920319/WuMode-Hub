package fulfillment

import (
	"testing"
	"time"
)

func TestNineTicketsIndependentDelivery(t *testing.T) {
	b := new(Book)
	ids := []string{"A", "B", "C", "D", "E", "F", "G", "H", "I"}
	change := Change{Action: "plan", Version: "v2", Targets: map[string]Target{"hub": {Kind: "service", Environment: "prod"}}, Tickets: ids}
	apply(t, b, change, false)
	if b.Plans["A"].Missing(false) == "" {
		t.Fatal("old plans must still require deployment")
	}
	decision := Change{Action: "after_completion", Tickets: ids[:5], Product: "hub", Version: "v2", Environment: "prod", Reason: "development acceptance only"}
	if b.Apply(decision, false, time.Now()) == nil {
		t.Fatal("agent relaxed gate")
	}
	apply(t, b, decision, true)
	if b.Plans["A"].Missing(false) != "" || b.Plans["A"].Missing(true) == "" || !b.Plans["A"].Pending() || b.Plans["F"].Missing(false) == "" {
		t.Fatal("development and delivery mixed")
	}
	apply(t, b, Change{Action: "request", Tickets: ids[:5], Product: "hub", Version: "v2", Release: "r2", Scope: "A-E"}, false)
	apply(t, b, Change{Action: "decision", Release: "r2", Stage: "approved"}, true)
	result := Change{Action: "result", Release: "r2", Included: ids[:5], Stage: "failed", Reason: "timeout", Next: "retry", Evidence: "timeout"}
	apply(t, b, result, false)
	result.Stage, result.Scope, result.Evidence = "passed", "deploy", "deployed"
	apply(t, b, result, false)
	if !b.Plans["A"].Pending() {
		t.Fatal("missing verification")
	}
	result.Scope, result.Evidence = "verify", "runtime v2"
	apply(t, b, result, false)
	apply(t, b, result, false)
	for i, id := range ids {
		if b.Plans[id].Pending() != (i >= 5) || i >= 5 && b.Plans[id].Units["hub"].Release != "" {
			t.Fatal(id)
		}
	}
	apply(t, b, Change{Action: "rollback", Tickets: ids[:1], Product: "hub", Reason: "v1", Evidence: "runtime v1", Next: "retry"}, false)
	if !b.Plans["A"].Pending() || b.Plans["B"].Pending() {
		t.Fatal("rollback scope")
	}
}

func TestRequiredPRsCannotDisappearOnRetry(t *testing.T) {
	b := new(Book)
	plan := Change{Action: "plan", Tickets: []string{"A"}, RequiredPRs: []int64{7, 8}, Reason: "code"}
	apply(t, b, plan, false)
	for _, ids := range [][]int64{nil, {7}, {7, 7, 8}, {7, 8, 0}} {
		plan.RequiredPRs = ids
		if b.Apply(plan, false, time.Now()) == nil {
			t.Fatal("lost or invalid required PR", ids)
		}
	}
}

func TestOwnerSuperseded(t *testing.T) {
	b := new(Book)
	plan := Change{Action: "plan", Version: "v1", Tickets: []string{"A"}, Targets: map[string]Target{"pi": {Kind: "custom", Environment: "lab", Steps: []string{"apply", "readback"}}}}
	apply(t, b, plan, false)
	plan.Version, plan.Tickets = "v2", []string{"B"}
	apply(t, b, plan, false)
	c := Change{Action: "supersede", Product: "pi", Version: "v1", Environment: "lab", Tickets: []string{"A"}, Reason: "config replaced", Successor: "B", Evidence: "config v2"}
	if b.Apply(c, false, time.Now()) == nil {
		t.Fatal("agent superseded")
	}
	wrong := c
	wrong.Environment = "other"
	if b.Apply(wrong, true, time.Now()) == nil {
		t.Fatal("wrong resource")
	}
	apply(t, b, c, true)
	u := b.Plans["A"].Units["pi"]
	if u.Pending() || u.Stage != "superseded" || u.Successor != "B" || u.Version != "v1" || !b.Plans["B"].Pending() {
		t.Fatal(u)
	}
}
