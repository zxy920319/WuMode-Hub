package contextpack

import (
	"strings"
	"testing"
)

func TestFactsProjection(t *testing.T) {
	b := Basis{TicketID: "t", SnapshotID: "s", ProjectID: "p", RowVersion: 3, State: "blocked"}
	f := Facts{Schema: FactsSchema, TicketID: "t", SnapshotID: "s", RowVersion: 3, State: "blocked", Revision: "v", Next: "check_block", Execution: "e", Availability: map[string]string{}, Acceptance: map[string]string{"AC-1": "proof"}, Records: []Fact{{Kind: "checks", Source: "provider_verified", Outcome: "fail", ID: "proof", Version: "v"}, {Kind: "deployment", Source: "agent_report", Outcome: "pass", ID: "claim", Version: "x", Historical: true}}}
	in := Input{Basis: b, Missing: []Gap{{"facts", "not_loaded"}}}
	if err := ApplyFacts(&in, f); err != nil {
		t.Fatal(err)
	}
	if len(in.Missing) != 1 || in.Missing[0].Kind != "block" || in.Basis.FactsRevision != "v" || !in.Blocks[1].Required || !strings.Contains(in.Blocks[1].Text, "AC-1") || in.Blocks[2].Authority != "background" {
		t.Fatal(in)
	}
	if _, err := Compile(in, Options{Mode: "full"}); err == nil {
		t.Fatal("missing block allowed full")
	}
	f.SnapshotID = "other"
	if err := ApplyFacts(&in, f); err == nil {
		t.Fatal("snapshot mismatch")
	}
}
