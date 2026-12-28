package postgres

import (
	"slices"
	"testing"
)

func TestReleaseAttention(t *testing.T) {
	r := ReleaseTarget{Main: []MainChange{{Status: "paused"}, {Status: "exempt"}, {Status: "defer"}, {Status: "delivered"}}}
	if len(releaseAttention(InUse, r)) != 0 {
		t.Fatal("decided")
	}
	r.Incident = true
	if !slices.Equal(releaseAttention(InUse, r), []string{"failed"}) {
		t.Fatal("failed probe hidden")
	}
	r.Incident = false
	for _, status := range []string{"await_batch", "await_batch", "pending", "confirm_target"} {
		r.Main = append(r.Main, MainChange{Status: status})
	}
	if !slices.Equal(releaseAttention(InUse, r), []string{"await_batch", "pending", "confirm_target"}) || len(releaseAttention(Developing, r))+len(releaseAttention(Archived, r)) != 0 {
		t.Fatal("scope")
	}
	for i := range r.Main {
		r.Main[i].Status = "delivered"
	}
	if len(releaseAttention(InUse, r)) != 0 {
		t.Fatal("stale")
	}
}
