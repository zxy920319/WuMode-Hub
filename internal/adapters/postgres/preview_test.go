package postgres

import (
	f "github.com/zxy920319/WuMode-Hub/internal/core/fulfillment"
	"testing"
)

func TestReviewIncludesUnlinked(t *testing.T) {
	t1 := f.Target{Kind: "service", Repository: 1, FullName: "o/r", Branch: "main", Environment: "lab"}
	row := ReleaseTarget{Product: "App", Target: t1, Main: []MainChange{{SHA: "a", PR: 1, Ticket: "t"}, {SHA: "b"}}}
	l := DeliveryLedger{Repository: &TemplateRepository{ID: 1, FullName: "o/r", Target: "main"}, Inventory: []ReleaseTarget{row}}
	c := f.Change{Action: "request", Product: "App", Targets: map[string]f.Target{"App": t1}, Preview: &f.Preview{Changes: []f.Entry{{SHA: "a", Ticket: "t", PR: 1}}}}
	if l.checkPreview(c) == nil {
		t.Fatal("unlinked change dropped")
	}
	c.Preview.Changes = append(c.Preview.Changes, f.Entry{SHA: "b"})
	if err := l.checkPreview(c); err != nil {
		t.Fatal(err)
	}
	row.Main[0].Status, row.Main[0].beforeReview = "pending", "await_batch"
	review := &f.Preview{Changes: []f.Entry{{SHA: "a", Ticket: "t", PR: 1, Status: "confirm_target"}}}
	l.Releases = map[string]f.Release{"r": {Target: t1, Commits: []string{"a"}, Preview: review}}
	decision := f.Change{Action: "decision", Product: "App", Release: "r"}
	if err := l.checkPreview(decision); err != nil {
		t.Fatal(err)
	}
	review.Changes[0].Ticket = "other"
	if l.checkPreview(decision) == nil {
		t.Fatal("changed ticket passed review")
	}
	row.Main[0].Status, row.Main[0].beforeReview = "", ""
	l.Repository.ID++
	if l.checkPreview(c) == nil {
		t.Fatal("repo changed")
	}
}
