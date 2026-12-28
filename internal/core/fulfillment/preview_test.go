package fulfillment

import (
	"strings"
	"testing"
	"time"
)

func TestPinnedPreview(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	target := Target{Kind: "service", Environment: "test", Repository: 42, FullName: "org/app", Branch: "main"}
	p := &Preview{CI: "green", Migration: "none", Backup: "checked", Rollback: "old image", Downtime: "20s", Changes: []Entry{{Ticket: "one", SHA: a, Status: "defer"}, {SHA: b}}}
	c := Change{Action: "request", Environment: "test", Product: "App", Version: a, Release: "r", Tickets: []string{"one"}, Targets: map[string]Target{"App": target}, Scope: "full", Artifacts: []string{"image"}, Preview: p, Commits: []string{a, b}}
	var book Book
	now := time.Now()
	if book.Apply(c, true, now) == nil {
		t.Fatal("hidden conflict")
	}
	p.Carry = "include both"
	if book.Apply(c, false, now) == nil || book.Apply(c, true, now) != nil {
		t.Fatal("owner request")
	}
	decision := Change{Action: "decision", Product: "App", Environment: "test", Release: "r", Version: b, Scope: "full", Stage: "approved"}
	if book.Apply(decision, true, now) == nil {
		t.Fatal("changed sha")
	}
	decision.Version = a
	if book.Apply(decision, false, now) == nil || book.Apply(decision, true, now) != nil || book.Apply(decision, true, now) == nil {
		t.Fatal("one explicit approval only")
	}
	if book.Releases["r"].Version != a || book.Releases["r"].Decision != "approved" {
		t.Fatal("version")
	}
}
