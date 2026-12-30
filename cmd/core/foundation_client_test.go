package main

import (
	"bytes"
	"encoding/json"
	"github.com/google/uuid"
	"testing"
)

func testFoundationClient(t *testing.T, run func(uuid.UUID, bool, string, ...string) []byte, p, a, b uuid.UUID) {
	t.Helper()
	read := func(session uuid.UUID, input any, args ...string) []byte {
		var raw []byte
		if input != nil {
			raw, _ = json.Marshal(input)
		}
		return run(session, true, string(raw), append([]string{"--project", p.String()}, args...)...)
	}
	overview := read(a, nil, "brief", "--intent", "overview")
	if !bytes.Contains(overview, []byte("guidance")) || !bytes.Contains(overview, []byte(p.String())) {
		t.Fatal("missing project guidance", string(overview))
	}
	// Follow a handoff in a second session with the same project and revision.
	if !bytes.Contains(overview, []byte("Fewer failed reviews")) {
		t.Fatal("missing outcome", string(overview))
	}
	var board struct{ Tickets []struct{ Key string } }
	if json.Unmarshal(read(b, nil, "next"), &board) != nil || len(board.Tickets) != 1 {
		t.Fatal("expected a single ticket")
	}
	key := board.Tickets[0].Key
	ticket := read(b, nil, "brief", "--ticket", key, "--intent", "implement")
	if !bytes.Contains(ticket, []byte("Check the audit trail")) || !bytes.Contains(ticket, []byte("Fewer failed reviews")) {
		t.Fatal("handoff lacks guidance", string(ticket))
	}
	var before, after map[string]any
	for _, v := range []struct {
		target *map[string]any
		data   []byte
	}{{&before, overview}, {&after, ticket}} {
		var r struct {
			Verified struct{ Guidance map[string]any }
		}
		if json.Unmarshal(v.data, &r) != nil {
			t.Fatal("invalid brief")
		}
		*v.target = r.Verified.Guidance
	}
	first, _ := json.Marshal(before["sources"])
	second, _ := json.Marshal(after["sources"])
	if len(first) < 5 || !bytes.Equal(first, second) {
		t.Fatal("changed published revision")
	}
	suggestions := read(b, nil, "next", "--suggest")
	if !bytes.Contains(suggestions, []byte(key)) {
		t.Fatal("same ticket missing from comparison")
	}
	t.Log("M5 project and implementation briefs use the same published sources and goal in distinct sessions")
	var refs []correctionRef
	for _, once := range []bool{false, true, false} {
		n := correctionNote{Key: "check-binding", Scope: "checkout", Kind: "deterministic", Context: "PRIVATE", Evidence: "case", Expected: "fewer errors", Counterexample: "override", Once: once}
		body, _ := json.Marshal(n)
		ref := correctionRef{uuid.New(), 1}
		item := map[string]any{"ID": ref.ID, "Title": "Example", "Body": "wumode-correction/v1\n" + string(body)}
		request := map[string]any{"request_id": uuid.New(), "input": item}
		for range 2 {
			read(a, request, "business", "workspace.retro")
		}
		refs = append(refs, ref)
	}
	result := read(b, map[string]any{"input": map[string]any{"Corrections": refs}}, "review", "corrections")
	if !bytes.Contains(result, []byte("review_merge")) || !bytes.Contains(result, []byte("one_case_only")) || bytes.Contains(result, []byte("PRIVATE")) {
		t.Fatal("unexpected comparison", string(result))
	}
	t.Log("M5 CLI verified the published revision and compared three selected reports in another session without raw content")
}
