package automation

import (
	"encoding/json"
	"github.com/google/uuid"
	"strings"
	"testing"
)

func TestPlanningValidation(t *testing.T) {
	id := uuid.New()
	known := []Candidate{{ID: id, Title: "Export CSV"}}
	valid := PlanItem{Title: "export CSV", Acceptance: []string{"UTF-8"}, DuplicateReason: "already covered", DuplicateOf: &id}
	verify := func(items []PlanItem, want string) {
		t.Helper()
		raw, _ := json.Marshal(Plan{Items: items})
		if _, bad := ParsePlan(raw, known); bad != want {
			t.Fatal(bad, want)
		}
	}
	verify([]PlanItem{valid}, "")
	verify([]PlanItem{valid, valid}, "title")
	verify(make([]PlanItem, 13), "items")
	other := uuid.New()
	bad := valid
	bad.DuplicateOf = &other
	verify([]PlanItem{bad}, "duplicate_of")
	known = append(known, Candidate{ID: other, Title: "Unrelated"})
	verify([]PlanItem{bad}, "duplicate_of")
	bad.DuplicateOf = nil
	verify([]PlanItem{bad}, "duplicate_of")
	bad = valid
	bad.DuplicateReason = ""
	verify([]PlanItem{bad}, "duplicate_reason")
	bad = valid
	bad.Acceptance = nil
	verify([]PlanItem{bad}, "acceptance")
	bad = valid
	bad.Title = strings.Repeat("x", 201)
	verify([]PlanItem{bad}, "title")
	for _, raw := range []string{`{"items":[],"action":"write"}`, `{"items":[{"project_id":"other"}]}`, `{"items":[],"items":[]}`} {
		if _, bad := ParsePlan([]byte(raw), known); bad != "output" {
			t.Fatal(raw, bad)
		}
	}
}
