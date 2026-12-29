package postgres

import (
	"github.com/google/uuid"
	cp "github.com/zxy920319/WuMode-Hub/internal/core/contextpack"
	"testing"
)

func TestFactsExplicitRequirement(t *testing.T) {
	a, b, k := uuid.New(), uuid.New(), uuid.New()
	e := requirementDecision{ID: k, Original: a, OriginalVersion: 2, Successor: b, SuccessorVersion: 1, Relation: "supersedes", Coverage: "full"}
	g := requirementGraph{events: []requirementDecision{e}, tickets: map[uuid.UUID]requirementTicket{a: {Version: 2}, b: {Version: 1}}, active: map[uuid.UUID]requirementDecision{k: e}}
	var f cp.Facts
	appendLinks(&f, g, a)
	if len(f.Records) != 1 || f.Records[0].Outcome != "superseded_by" || f.Records[0].RelatedTicket != b.String() || f.Records[0].Supersedes != "" {
		t.Fatal(f)
	}
	g.tickets[a] = requirementTicket{Version: 3}
	appendLinks(&f, g, b)
	if f.Records[1].Outcome != "review_supersedes" {
		t.Fatal(f)
	}
	delete(g.active, k)
	appendLinks(&f, g, a)
	if len(f.Records) != 2 {
		t.Fatal("withdrawn link still active")
	}
}
