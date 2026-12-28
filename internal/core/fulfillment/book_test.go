package fulfillment

import (
	"testing"
	"time"
)

func apply(t *testing.T, b *Book, c Change, owner bool) {
	t.Helper()
	if err := b.Apply(c, owner, time.Unix(100, 0)); err != nil {
		t.Fatalf("%s: %v", c.Action, err)
	}
}

func TestMainBeforeFirstRelease(t *testing.T) {
	b := new(Book)
	apply(t, b, Change{Action: "verified", Tickets: []string{"a"}, Evidence: "merge proof"}, false)
	p := b.Plans["a"]
	if !p.Verified || p.Git != "main" || p.Pending() || p.Reason != "" || len(p.Units) != 0 {
		t.Fatal(p)
	}
}
func TestPublicPRIsTicketOnly(t *testing.T) {
	const url = "https://github.com/team/tool/pull/31"
	target := Target{Kind: "git", PublicPR: url}
	plan := Change{Action: "plan", Tickets: []string{"a"}, Version: "v1", Targets: map[string]Target{"Cli": target}}
	b := new(Book)
	apply(t, b, plan, false)
	if len(b.Templates) != 0 || b.Plans["a"].Verified || b.Plans["a"].Units["Cli"].Pending() || b.Plans["a"].Units["Cli"].Target.PublicPR != url {
		t.Fatal("ticket reference created a template, verified receipt or release")
	}
	if b.Apply(Change{Action: "template", Targets: plan.Targets}, true, time.Now()) == nil {
		t.Fatal("persisted a ticket PR as a template")
	}
	for _, bad := range []Target{
		{Kind: "git", PublicPR: "https://github.com/team/tool/pull/31?redirect"},
		{Kind: "git", PublicPR: "https://example.com/team/tool/pull/31"},
		{Kind: "git", PublicPR: url, Repository: 3, FullName: "team/tool", Branch: "main"},
		{Kind: "git", PublicPR: url, DeckRelease: true},
		{Kind: "service", PublicPR: url, Environment: "prod"},
		{PublicPR: url},
	} {
		c := plan
		c.Targets = map[string]Target{"Cli": bad}
		if new(Book).Apply(c, false, time.Now()) == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	apply(t, b, Change{Action: "template", Targets: map[string]Target{"Cli": {Kind: "service", Environment: "prod"}}}, true)
	if b.Apply(plan, false, time.Now()) == nil {
		t.Fatal("shadowed owner template")
	}
}
func TestDeckReleaseTemplate(t *testing.T) {
	target := Target{DeckRelease: true, Kind: "service", Environment: "staging", ReleaseVersion: "v1.0"}
	template := Change{Action: "template", Targets: map[string]Target{"App": target}}
	plan := Change{Action: "plan", Version: "v1.0", Tickets: []string{"a"}, Targets: template.Targets}
	for _, invalid := range []string{"-v", "../prod", "abc;", "not a tag"} {
		if releaseLabel(invalid) {
			t.Fatal(invalid)
		}
	}
	if new(Book).Apply(template, false, time.Now()) == nil || new(Book).Apply(plan, false, time.Now()) == nil {
		t.Fatal("agent enabled releases")
	}
	b := new(Book)
	apply(t, b, template, true)
	if b.Apply(Change{Action: "template", Targets: map[string]Target{"Other": target}}, true, time.Now()) == nil {
		t.Fatal("ambiguous release")
	}
	apply(t, b, plan, false)
	apply(t, b, Change{Action: "request", Release: "one", Product: "App", Version: "v1.0", Scope: "merged", Tickets: plan.Tickets}, false)
	result := Change{Action: "result", Release: "one", Stage: "running", Scope: "deploy", Included: plan.Tickets, Evidence: "reserved", Reason: "dispatch", Next: "read back"}
	if b.Apply(result, false, time.Now()) == nil {
		t.Fatal("unapproved release")
	}
	apply(t, b, Change{Action: "decision", Release: "one", Stage: "approved"}, true)
	apply(t, b, result, false)
	result.Stage = "passed"
	apply(t, b, result, false)
	if b.Plans["a"].Missing(false) == "" {
		t.Fatal("deploy without verification")
	}
	result.Scope = "verify"
	apply(t, b, result, false)
	if b.Plans["a"].Missing(false) != "" {
		t.Fatal("missing verified result")
	}
}
func TestPartialReleaseRetryRollback(t *testing.T) {
	b := new(Book)
	ids := []string{"A", "B", "C"}
	apply(t, b, Change{Action: "plan", Version: "v2", Targets: map[string]Target{"hub": {Kind: "service", Environment: "prod"}}, Tickets: ids}, false)
	apply(t, b, Change{Action: "request", Tickets: ids, Version: "v2", Product: "hub", Release: "r2", Scope: "A B C", Previous: "v1"}, false)
	decision := Change{Action: "decision", Release: "r2", Stage: "approved"}
	result := Change{Action: "result", Release: "r2", Stage: "passed", Scope: "deploy", Included: ids[:2], Evidence: "production v2"}
	if b.Apply(decision, false, time.Now()) == nil || b.Apply(result, false, time.Now()) == nil {
		t.Fatal("agent bypassed approval")
	}
	decision.Stage = "paused"
	apply(t, b, decision, true)
	if b.Apply(result, false, time.Now()) == nil || b.Plans["A"].Missing(false) == "" {
		t.Fatal("paused release passed")
	}
	decision.Stage = "approved"
	apply(t, b, decision, true)
	bad := result
	bad.Included = []string{"D"}
	if b.Apply(bad, false, time.Now()) == nil {
		t.Fatal("expanded release")
	}
	failed := result
	failed.Stage = "failed"
	failed.Reason = "timeout"
	failed.Next = "retry"
	apply(t, b, failed, false)
	if !b.Plans["A"].Pending() {
		t.Fatal("failure lost")
	}
	apply(t, b, result, false)
	if b.Plans["B"].Missing(false) == "" {
		t.Fatal("production verification missing")
	}
	result.Scope = "verify"
	result.Evidence = "runtime reports v2; smoke passed"
	apply(t, b, result, false)
	apply(t, b, result, false)
	if b.Plans["A"].Pending() || b.Plans["B"].Pending() || !b.Plans["C"].Pending() {
		t.Fatal("wrong release membership")
	}
	apply(t, b, Change{Action: "rollback", Tickets: ids[1:2], Product: "hub", Reason: "v1 restored", Evidence: "runtime v1", Next: "republish"}, false)
	if b.Plans["A"].Pending() || !b.Plans["B"].Pending() || b.Releases["r2"].Included[1] != "B" {
		t.Fatal("rollback lost history")
	}
}
func TestManifestRestore(t *testing.T) {
	b := new(Book)
	ids := []string{"A", "B", "C"}
	for _, id := range ids {
		apply(t, b, Change{Action: "plan", Version: "v2", Targets: map[string]Target{"hub": {Kind: "service", Environment: "prod"}}, Tickets: []string{id}, Commits: []string{id}}, false)
	}
	apply(t, b, Change{Action: "request", Tickets: ids, Version: "v2", Product: "hub", Release: "r2", Scope: "A B C", Previous: "v1"}, false)
	apply(t, b, Change{Action: "decision", Release: "r2", Stage: "approved"}, true)
	result := Change{Action: "result", Release: "r2", Stage: "passed", Scope: "deploy", Commits: ids, Reverted: ids[2:], Evidence: "prod v2"}
	apply(t, b, result, false)
	result.Scope = "verify"
	apply(t, b, result, false)
	if b.Plans["A"].Pending() || b.Plans["B"].Pending() || !b.Plans["C"].Pending() {
		t.Fatal("reverted commit counted")
	}
	apply(t, b, Change{Action: "restore", Environment: "prod", Product: "hub", Version: "v1", Included: ids[:1], Evidence: "prod v1", Reason: "bad release", Next: "republish"}, false)
	if b.Plans["A"].Pending() || !b.Plans["B"].Pending() || !b.Plans["C"].Pending() {
		t.Fatal("wrong rollback")
	}
}
func TestSkillDecisions(t *testing.T) {
	for _, mode := range []string{"waive", "defer"} {
		t.Run(mode, func(t *testing.T) {
			b := new(Book)
			ids := []string{"skill"}
			plan := Change{Action: "plan", Tickets: ids, Version: "1", Targets: map[string]Target{"skill": {Kind: "install", Environment: "laptop"}}}
			apply(t, b, plan, false)
			c := Change{Action: mode, Product: "skill", Tickets: ids, Reason: "owner choice"}
			if b.Apply(c, false, time.Now()) == nil {
				t.Fatal("self authorized")
			}
			apply(t, b, c, true)
			p := b.Plans["skill"]
			if p.Missing(false) != "" || p.Pending() != (mode == "defer") || (p.Missing(true) != "") != (mode == "defer") {
				t.Fatal("gate mismatch")
			}
			if mode == "defer" {
				apply(t, b, Change{Action: "request", Tickets: ids, Version: "1", Product: "skill", Release: "r", Scope: "install skill"}, false)
				apply(t, b, Change{Action: "decision", Release: "r", Stage: "approved"}, true)
				result := Change{Action: "result", Release: "r", Stage: "passed", Scope: "install", Included: ids, Evidence: "installed"}
				apply(t, b, result, false)
				if !b.Plans["skill"].Pending() {
					t.Fatal("installation alone counted")
				}
				result.Scope = "verify"
				result.Evidence = "skill invoked"
				apply(t, b, result, false)
				if b.Plans["skill"].Pending() {
					t.Fatal("reminder retained")
				}
			}
			plan.Version = "2"
			apply(t, b, plan, false)
			if b.Plans["skill"].Missing(false) == "" {
				t.Fatal("carried authorization to different version")
			}
		})
	}
}
func TestPartialWaiver(t *testing.T) {
	b := new(Book)
	ids := []string{"A"}
	apply(t, b, Change{Action: "plan", Tickets: ids, Version: "1", Targets: map[string]Target{"hub": {Kind: "service", Environment: "prod"}, "cli": {Kind: "package", Environment: "registry"}}}, false)
	c := Change{Action: "waive", Tickets: ids, Product: "cli", Reason: "owner choice", Steps: []int{1}}
	apply(t, b, c, true)
	if b.Plans["A"].Missing(false) == "" {
		t.Fatal("partial waiver bypassed remaining stages")
	}
	c.Steps = nil
	apply(t, b, c, true)
	if b.Plans["A"].Missing(false) == "" {
		t.Fatal("waiver leaked across products")
	}
	c.Product = "hub"
	apply(t, b, c, true)
	if b.Plans["A"].Pending() {
		t.Fatal("remaining reminders")
	}
}

func TestScopedReleaseApproval(t *testing.T) {
	ids := []string{"A", "B"}
	approve := Change{Action: "agent_approve", Stage: "approved", Release: "r", Product: "Vault", Environment: "local", Version: "v1", Scope: "desktop", Tickets: ids, Evidence: "explicit project authorization"}
	fresh := func() *Book {
		b := new(Book)
		apply(t, b, Change{Action: "plan", Version: "v1", Targets: map[string]Target{"Vault": {Kind: "desktop", Environment: "local"}}, Tickets: ids}, false)
		apply(t, b, Change{Action: "request", Tickets: ids, Version: "v1", Product: "Vault", Release: "r", Scope: "desktop"}, false)
		return b
	}
	for _, mutate := range []func(*Change){
		func(c *Change) { c.Environment = "production" }, func(c *Change) { c.Product = "Hub" },
		func(c *Change) { c.Stage = "paused" }, func(c *Change) { c.Scope = "publish" },
		func(c *Change) { c.Tickets = ids[:1] }, func(c *Change) { c.Version = "v2" }, func(c *Change) { c.Evidence = "" },
	} {
		c := approve
		mutate(&c)
		if fresh().Apply(c, false, time.Now()) == nil {
			t.Fatal("out of scope", c)
		}
	}
	b := fresh()
	apply(t, b, Change{Action: "decision", Release: "r", Stage: "paused"}, true)
	if b.Apply(approve, false, time.Now()) == nil {
		t.Fatal("overrode pause")
	}
	b = fresh()
	apply(t, b, approve, false)
	if b.Releases["r"].Decision != "approved" || b.Apply(approve, false, time.Now()) == nil {
		t.Fatal("bad approval or replay")
	}
	for _, stage := range []string{"build", "verify"} {
		apply(t, b, Change{Action: "result", Release: "r", Stage: "passed", Scope: stage, Included: ids, Evidence: "tested"}, false)
	}
}
