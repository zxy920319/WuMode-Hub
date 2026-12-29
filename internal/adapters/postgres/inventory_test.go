package postgres

import (
	"github.com/google/uuid"
	f "github.com/zxy920319/WuMode-Hub/internal/core/fulfillment"
	"testing"
	"time"
)

func TestReleaseInventory(t *testing.T) {
	now := time.Now()
	sid := uuid.New()
	var l DeliveryLedger
	apply := func(owner bool, c f.Change) {
		e := DeliveryEvent{Change: c, At: now}
		if !owner {
			e.Session = &sid
		}
		if err := l.Apply(c, owner, now); err != nil {
			t.Fatalf("%s %v", c.Action, err)
		}
		l.History = append(l.History, e)
	}
	target := f.Target{Kind: "desktop", Environment: "test", Repository: 1, FullName: "org/a", Branch: "main"}
	second := target
	second.Environment = "live"
	apply(true, f.Change{Action: "template", Targets: map[string]f.Target{"a": target, "b": second}})
	ids := []string{"one"}
	apply(false, f.Change{Action: "plan", Tickets: ids, Version: "v1", Targets: map[string]f.Target{"a": target}})
	apply(false, f.Change{Action: "verified", Tickets: ids, Evidence: `{"Repository":1,"Target":"main","Result":"a","Merges":[{"pr":3}]}`})
	apply(false, f.Change{Action: "verified", Tickets: []string{"empty"}, Evidence: `{"Repository":1,"Target":"main","Result":"b","Merges":[{"pr":4}]}`})
	imports := []MainChange{{Repository: 1, SHA: "a"}, {Repository: 1, SHA: "c"}, {Repository: 1, SHA: "c"}, {Repository: 2, SHA: "d"}}
	apply(false, f.Change{Action: "request", Tickets: ids, Version: "v1", Release: "r", Product: "a", Scope: "ship"})
	apply(true, f.Change{Action: "decision", Release: "r", Stage: "approved"})
	apply(false, f.Change{Action: "result", Release: "r", Scope: "build", Stage: "passed", Artifacts: []string{"image"}, Evidence: "build", Included: ids})
	v := l.projectInventory(imports, now)
	if len(v) != 3 || v[0].Pending != 1 || v[1].Pending != 3 || v[1].Running != "" || v[1].Build != "v1" {
		t.Fatal(v)
	}
	end := now.Add(time.Hour)
	apply(false, f.Change{Action: "result", Release: "r", Scope: "verify", Stage: "passed", Evidence: "probe", Included: ids, Commits: []string{"a", "c"}, ValidUntil: &end})
	v = l.projectInventory(imports, now)
	if v[1].Pending != 1 || v[1].Running != "v1" || v[2].Pending != 3 || v[2].Running != "" {
		t.Fatal(v)
	}
	if v = l.projectInventory(imports, end); v[1].Pending != 3 || v[1].Unknown == "" {
		t.Fatal(v)
	}
	apply(false, f.Change{Action: "restore", Product: "a", Environment: "test", Included: []string{}, Version: "old", Evidence: "restore", Next: "check", Reason: "bad"})
	if v = l.projectInventory(imports, now); v[1].Pending != 3 || v[1].Running != "" {
		t.Fatal(v)
	}
}
