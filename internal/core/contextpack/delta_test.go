package contextpack

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestDeltaA21ToA23(t *testing.T) {
	base := fixture()
	base.Basis.FactsRevision = "f"
	base.TicketKey = "DEMO-17"
	base.Blocks = append(base.Blocks, sample("goal", "only compare authorized inputs", true), sample("facts/state", "open", true), sample("ac/AC-1", "first criterion", true), sample("ac/AC-2", "second criterion", true))
	makeBlock := func(id, body, loc string) Block {
		return Block{ID: id, Kind: "knowledge", Authority: "background", Text: body, Refs: []SourceRef{{Source: "memory", ObjectID: "guide:public", Version: "old", Locator: loc}}}
	}
	a := makeBlock("memory/a", "Line A", "a:L1-L1")
	b := makeBlock("memory/b", "Line B", "b:L2-L2")
	hidden := sample("private-key-42", "REVOKED_MATERIAL", false)
	compile := func(in Input) Result {
		r, e := Compile(in, Options{Mode: "full"})
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	with := func(extra ...Block) Input {
		v := base
		v.Blocks = append(slices.Clone(v.Blocks), extra...)
		return v
	}
	old := with(a, b, hidden)
	previous, e := Manifest(old, compile(old))
	raw, _ := json.Marshal(previous)
	if e != nil || strings.Contains(string(raw), "private-key") || strings.Contains(string(raw), "Line") {
		t.Fatal("baseline contains content")
	}
	delta := func(in Input, format string) Result {
		opts := Options{Mode: "delta", Budget: 32000, Format: format}
		res, err := Delta(in, compile(in), previous, opts)
		if err != nil {
			t.Fatal(err)
		}
		opts.Budget = res.Metering.Units - 1
		if fail, err := Delta(in, compile(in), previous, opts); err == nil || fail.Payload != nil {
			t.Fatal("partial output")
		}
		return res
	}
	for _, format := range []string{"markdown", "json"} {
		same := with(b, a, hidden)
		same.Blocks[len(same.Blocks)-2].Rank = 9
		merged := with(makeBlock("memory/c", "Line A\nLine B", "c:L1-L2"), hidden)
		for _, in := range []Input{same, merged} {
			res := delta(in, format)
			body, _ := json.Marshal(res.Payload)
			if !strings.Contains(string(body), "无变化") || res.Status != "complete" || res.ContentID != delta(in, format).ContentID {
				t.Fatal("rank or chunk drift", string(body))
			}
		}
		narrower := with(b)
		res := delta(narrower, format)
		raw, _ := json.Marshal(res)
		if res.Status != "partial" || !strings.Contains(string(raw), "无法判断") {
			t.Fatal("missing comparison gap")
		}
		for _, x := range []string{"withdrawn", "private-key", "REVOKED", "Line A", "明确撤回"} {
			if strings.Contains(string(raw), x) {
				t.Fatal("leaked previous data", x)
			}
		}
		revoked := hidden
		revoked.State = "withdrawn"
		revoked.Text = "withdrawal recorded"
		body, _ := json.Marshal(delta(with(a, b, revoked), format))
		if !strings.Contains(string(body), "withdrawn") || strings.Contains(string(body), "REVOKED") {
			t.Fatal("withdrawal handling")
		}
		edited := with(a, b, hidden, sample("ac/AC-3", "third criterion", true))
		edited.Blocks[3].Text = "new first criterion"
		edited.Basis.SnapshotID = "s2"
		for i := range edited.Blocks {
			ref := slices.Clone(edited.Blocks[i].Refs)
			if ref[0].Source == "hub" {
				ref[0].Version = "2"
			}
			edited.Blocks[i].Refs = ref
		}
		diff := delta(edited, format)
		body, _ = json.Marshal(diff)
		for _, s := range []string{"AC-1", "AC-3", "changed", "added"} {
			if !strings.Contains(string(body), s) {
				t.Fatal(s)
			}
		}
		for _, s := range []string{"AC-2", "first criterion", "REVOKED"} {
			if strings.Contains(string(body), s) {
				t.Fatal(s)
			}
		}
	}
	full := compile(old)
	delete(full.Citations, hidden.ID)
	full.Omitted = []string{hidden.ID}
	limited, err := Delta(old, full, previous, Options{Mode: "delta", Format: "json", Budget: 32000})
	if err != nil || limited.Status != "partial" || strings.Contains(string(limited.Payload.(json.RawMessage)), "private-key") {
		t.Fatal("budget exclusion")
	}
	full.Status = "partial"
	if _, err := Manifest(old, full); err == nil {
		t.Fatal("advanced from partial")
	}
}
