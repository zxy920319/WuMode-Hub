package postgres

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/milestonegit"
)

func TestNestedMilestoneCandidate(t *testing.T) {
	outer := milestonegit.Repository{GitHubID: 42, Repository: "team/result", Branch: "ms/outer", TargetBranch: "main", Protection: "direct", BaseCommit: strings.Repeat("a", 40)}
	inner := outer
	inner.Branch, inner.TargetBranch = "ms/inner", outer.Branch
	proof := Publication{Candidate: Candidate{Repository: 42}, Repo: inner, Result: strings.Repeat("c", 40), Contributions: map[string]string{"child": strings.Repeat("b", 40)}}
	p := MilestoneProgress{Manifest: "scope", Ready: true, Items: []MilestoneItem{{Key: "inner", Type: "milestone", Inner: map[int64]Publication{42: proof}}}}
	b := MilestoneBaseline{Repository: outer}
	req := PublicationRequest{Candidate: Candidate{Manifest: p.Manifest, Repository: 42, Base: outer.BaseCommit, Head: strings.Repeat("d", 40), Remaining: "none", Checks: map[string]PassingCheck{}}}
	for _, name := range []string{"integration", "e2e", "build", "regression", "goal"} {
		req.Checks[name] = PassingCheck{Passed: true, Evidence: name}
	}
	got, err := candidateProof(p, b, req)
	if err != nil || len(got.Contributions) != 1 || got.Contributions["inner"] != proof.Result || got.Repo.TargetBranch != "main" {
		t.Fatal(got, err)
	}
	proof.Repo.TargetBranch = "main"
	p.Items[0].Inner[42] = proof
	if _, err := candidateProof(p, b, req); err == nil {
		t.Fatal("accepted duplicate publication to main")
	}
}

func TestMilestoneManualCheck(t *testing.T) {
	var r Requirements
	if err := json.Unmarshal([]byte(`{"ticket":{"definition":{"acceptance":[{"id":"AC-1","required":true,"verification":"human"}]}}}`), &r); err != nil {
		t.Fatal(err)
	}
	err := (&Queries{}).CheckOutcome(t.Context(), RemoteContextParams{}, r, uuid.New(), uuid.New(), map[string]string{"AC-1": "passed"})
	if err == nil || !strings.Contains(err.Error(), "owner confirmation required") {
		t.Fatal("self-reported manual acceptance", err)
	}
}
