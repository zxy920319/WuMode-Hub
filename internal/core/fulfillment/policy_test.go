package fulfillment

import (
	"testing"
	"time"
)

func TestDevelopmentBeforeRelease(t *testing.T) {
	b := new(Book)
	ids := []string{"render"}
	plan := Change{Action: "plan", Version: "v1", Tickets: ids, Targets: map[string]Target{"Personal website": {Kind: "site", Environment: "public"}}}
	apply(t, b, plan, false)
	p := b.Plans["render"]
	if p.CompletionGap() != "" || p.Missing(true) == "" {
		t.Fatal("batch should wait without blocking completion")
	}
	if pending, reason := p.ReviewRelease(true); !pending || reason != "await_batch" {
		t.Fatal("site publication hidden")
	}
	for _, edit := range []Change{
		{Action: "plan", Reason: "I declare this a non-code render"},
		{Action: "plan", Targets: map[string]Target{"Personal website": {Kind: "git"}}},
	} {
		if p.ProtectTargets(edit, true) {
			t.Fatal("dropped publication target")
		}
	}
	require := Change{Action: "require_delivery", Product: "Personal website", Version: "v1", Environment: "public", Tickets: ids, Reason: "verify rendered site"}
	apply(t, b, require, true)
	if b.Plans["render"].CompletionGap() == "" {
		t.Fatal("explicit requirement lost")
	}
	require.Action = "after_completion"
	if b.Apply(require, false, time.Now()) == nil {
		t.Fatal("unauthorized separation")
	}
	apply(t, b, require, true)
	require.Action = "defer"
	if b.Apply(require, false, time.Now()) == nil {
		t.Fatal("agent deferred delivery")
	}
	apply(t, b, require, true)
	plan.Version = "v2"
	apply(t, b, plan, false)
	if b.Plans["render"].Units["Personal website"].Deferred() {
		t.Fatal("new version inherited a deferral")
	}
}
func TestVersionedReleaseException(t *testing.T) {
	b := new(Book)
	ids := []string{"render"}
	apply(t, b, Change{Action: "plan", Tickets: ids, Reason: "claimed no release"}, false)
	apply(t, b, Change{Action: "verified", Tickets: ids, Evidence: `{"Result":"sha1"}`}, false)
	p := b.Plans["render"]
	if pending, why := p.ReviewRelease(true); !pending || why != "confirm_target" {
		t.Fatal("empty legacy plan was a waiver")
	}
	if pending, why := p.ReviewRelease(false); pending || why != "development" {
		t.Fatal("development is not an exemption")
	}
	skip := Change{Action: "no_release", Tickets: ids, Reason: "Smart Home render stays local", Version: "sha1"}
	if b.Apply(skip, false, time.Now()) == nil {
		t.Fatal("forged decision")
	}
	apply(t, b, skip, true)
	if pending, why := b.Plans["render"].ReviewRelease(true); pending || why != "owner_no_release" {
		t.Fatal("owner decision ignored")
	}
	apply(t, b, Change{Action: "verified", Tickets: ids, Evidence: `{"Result":"sha2"}`}, false)
	if pending, _ := b.Plans["render"].ReviewRelease(true); !pending || b.Apply(skip, true, time.Now()) == nil {
		t.Fatal("stale authorization")
	}
}
