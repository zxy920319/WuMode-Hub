package knowledge

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestObjective(t *testing.T) {
	guide := func(raw string, owner bool) Foundations {
		var f Foundations
		f.Add(GuideSource{OwnerPublished: owner, Kind: "instruction", Revision: 9}, "```wumode-foundations\n"+raw+"\n```")
		f.Resolve()
		return f
	}
	f := guide(`{"mission":"Improve import reliability"}`, true)
	if f.Status != "available" || f.Sources[0].Guide.Objective != nil {
		t.Fatal(f)
	}
	const raw = `{"objective":{"phase":"pilot","outcome":"Fewer errors","contributions":[{"subsystem":"importer","change":"preview","evidence":"import tests","measure":"invalid rows per file","baseline":0},{"subsystem":"editor","change":"detect blanks","evidence":"editor tests","measure":"incidents","target":12}]}}`
	pending := guide(raw, false)
	body, _ := json.Marshal(pending)
	if pending.Status != "incomplete" || !pending.Sources[0].PendingObjective || strings.Contains(string(body), "12") {
		t.Fatalf("proposal promoted: %s", body)
	}
	f = guide(raw, true)
	if f.Status != "available" {
		t.Fatal(f)
	}
	c := f.Sources[0].Guide.Objective.Contributions
	if c[0].Baseline == nil || *c[0].Baseline != 0 || c[1].Baseline != nil || *c[1].Target != 12 {
		t.Fatal(c)
	}
	f.CompareTicket(TicketObjective{Ticket: "one", Goal: "Ship earlier"})
	if f.Ticket.Comparison != "clarify_contribution" || f.Ticket.ProjectSource == nil || *f.Ticket.ProjectSource != 0 || f.Ticket.Goal != "Ship earlier" || f.Sources[0].Guide.Objective.Outcome != "Fewer errors" {
		t.Fatal(f.Ticket)
	}
	if guide(strings.ReplaceAll(raw, "invalid rows per file", ""), true).Status != "incomplete" {
		t.Fatal("number without measurement")
	}
	if guide(strings.ReplaceAll(raw, "import tests", ""), true).Status != "incomplete" {
		t.Fatal("missing verification")
	}
}
