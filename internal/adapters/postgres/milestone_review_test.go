package postgres

import (
	"encoding/json"
	"testing"
)

func TestUserScenario(t *testing.T) {
	var req Requirements
	if err := json.Unmarshal([]byte(`{"ticket":{"definition":{"acceptance":[{"id":"AC-1","required":true}]}}}`), &req); err != nil {
		t.Fatal(err)
	}
	p := MilestoneProgress{Goal: "upload A and retrieve B", Ready: true}
	v := GoalReview{Goal: p.Goal, Entry: "lab", Evidence: map[string]string{"AC-1": "compared"}, Scenarios: []GoalScenario{{Criterion: "AC-1", Environment: "lab", Version: "v1", Expected: []string{"A", "B", "identical"}, Passed: true, Evidence: "observation"}}}
	for _, steps := range [][]string{{"A", "A", "identical"}, {"A", "B", "different"}, {"A", "B", "identical"}} {
		v.Scenarios[0].Observed = steps
		if (v.validate(p, req) == nil) != (steps[1] == "B" && steps[2] == "identical") {
			t.Fatal(steps)
		}
	}
	for _, issue := range []string{"ticket", "contract", "omission", "release"} {
		p.Review = &GoalReview{Issue: issue}
		if v.validate(p, req) == nil {
			t.Fatal(issue)
		}
	}
}
