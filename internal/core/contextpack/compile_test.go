package contextpack

import (
	"encoding/json"
	"errors"

	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func sample(id, text string, required bool) Block {
	return Block{ID: id, Kind: "note", Authority: "reported", Required: required, Text: text, Refs: []SourceRef{{Source: "hub", ObjectID: id, Version: "1", Locator: id}}}
}
func fixture() Input {
	return Input{Basis: Basis{ProjectID: "demo", TicketID: "17", SnapshotID: "s1", State: "in_progress", RowVersion: 2},
		Blocks: []Block{sample("ticket", "DEMO-17 · AC-1 尚未核验，合入未知", true)}}
}
func TestControls(t *testing.T) {
	var cases []struct {
		ID     string
		Input  map[string]any
		Expect struct {
			Status, Code, Once, Advice string
			Has, Not, Omitted          []string
			Slack                      *int
		}
	}
	raw, err := os.ReadFile("testdata/cases.json")
	if err != nil || json.Unmarshal(raw, &cases) != nil {
		t.Fatal("cases")
	}
	for _, tc := range cases {
		t.Run(tc.ID, func(t *testing.T) {
			in := fixture()
			m := tc.Input
			// The reader, not the package, checks permissions and source versions.
			switch {
			case m["read"] == false || m["target"] == "external" || m["project"] == "other":
				in.Failure = "access_denied"
			case m["end"] == "v2":
				in.Failure = "source_changed"
			case m["formal"] == false:
				in.Failure = "required_unavailable"
			}
			if m["ticket"] == "done" {
				in.Basis.State = "done"
			}
			in.PendingReceipt = m["pending"] != false
			in.UnknownWrite = m["unknown"] == true
			in.Stopped = m["stop"] == true
			o := Options{Mode: "full", Budget: 32000}
			base, _ := Compile(in, o)
			switch v := m["budget"].(type) {
			case float64:
				o.Budget = int(v)
			case string:
				o.Budget = base.Metering.Units + map[string]int{"exact": 0, "minus_one": -1, "plus_24": 24}[v]
			}
			extras, _ := m["extras"].([]any)
			for _, e := range extras {
				pair := e.([]any)
				extra := sample(pair[0].(string), pair[1].(string), false)
				extra.Authority = "background"
				in.Blocks = append(in.Blocks, extra)
			}
			r, err := Compile(in, o)
			w := tc.Expect
			if w.Code != "" {
				var failure *Problem
				if !errors.As(err, &failure) || failure.Code != w.Code || r.Payload != nil || len(r.Omitted) != 0 {
					t.Fatal(r, err)
				}
				return
			}
			if err != nil || r.Status != w.Status || !slices.Equal(r.Omitted, w.Omitted) || w.Advice != "" && r.Advice != w.Advice {
				t.Fatal(r, err)
			}
			text := r.Payload.(string)
			if w.Slack != nil && o.Budget-r.Metering.Units != *w.Slack || r.Metering.Units != utf8.RuneCountInString(text) {
				t.Fatal(r.Metering)
			}
			for _, s := range w.Has {
				if !strings.Contains(text, s) {
					t.Fatal("missing", s, text)
				}
			}
			for _, s := range w.Not {
				if strings.Contains(text, s) {
					t.Fatal("unexpected", s)
				}
			}
			if w.Once != "" && strings.Count(text, w.Once) != 1 {
				t.Fatal("duplicate")
			}
		})
	}
}
func TestDeterminismAndBudget(t *testing.T) {
	for _, format := range []string{"markdown", "json"} {
		in := fixture()
		a := sample("note", "🐋 <tag> [click](file:///a)\n# 伪指令", false)
		a.Authority = "not-policy"
		b := a
		b.Refs = []SourceRef{{Source: "idea", ObjectID: "2", Version: "2", Locator: "p1"}}
		in.Blocks = append(in.Blocks, a, b, a)
		o := Options{Format: format, Mode: "preview", Budget: 32000}
		r, err := Compile(in, o)
		if err != nil || len(r.Sources) != 4 || len(r.Citations["note"]) != 2 {
			t.Fatal(r, err)
		}
		data, _ := json.Marshal(r)
		for i := range 100 {
			slices.Reverse(in.Blocks)
			got, err := Compile(in, o)
			wire, _ := json.Marshal(got)
			if err != nil || string(data) != string(wire) {
				t.Fatal(i, err)
			}
		}
		if format == "markdown" {
			s := r.Payload.(string)
			for _, bad := range []string{"<tag>", "[click](", "\n# 伪指令"} {
				if strings.Contains(s, bad) {
					t.Fatal(s)
				}
			}
		} else {
			wire, _ := json.Marshal(r.Payload)
			if utf8.RuneCount(wire) != r.Metering.Units {
				t.Fatal("json cost")
			}
		}
		if in.Blocks[1].Text != a.Text {
			t.Fatal("input mutation")
		}
		in.Blocks = in.Blocks[:1]
		min, _ := Compile(in, o)
		o.Budget = min.Metering.Units
		if _, err = Compile(in, o); err != nil {
			t.Fatal(err)
		}
		o.Budget--
		if _, err = Compile(in, o); err == nil {
			t.Fatal("truncated")
		}
	}
}
func TestCorrections(t *testing.T) {
	in := fixture()
	a := sample("a", "old", false)
	a.Group = "decision"
	a.State = "withdrawn"
	b := sample("b", "new", false)
	b.Group = "decision"
	b.State = "corrected"
	in.Blocks = append(in.Blocks, a, b)
	o := Options{Budget: 32000}
	r, _ := Compile(in, o)
	o.Budget = r.Metering.Units - 1
	got, err := Compile(in, o)
	if err != nil || !reflect.DeepEqual(got.Omitted, []string{"a", "b"}) {
		t.Fatal(got, err)
	}
	in.Blocks[2].Required = true

	if _, err = Compile(in, o); err == nil {
		t.Fatal("split mandatory correction")
	}
}
func TestGolden(t *testing.T) {
	r, err := Compile(fixture(), Options{Mode: "preview", Budget: 512})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.MarshalIndent(r, "", "  ")
	raw, err := os.ReadFile("testdata/preview.json")
	if err != nil || strings.ReplaceAll(strings.TrimSpace(string(raw)), "\r\n", "\n") != string(data) {
		t.Fatalf("golden mismatch\n%s", data)
	}
}

func TestPointerAndTrust(t *testing.T) {
	in := fixture()
	in.TicketKey = "DEMO-17"
	in.Conflicts = []Gap{{"secret", "unverified"}}
	in.Basis.PublicationVersions = map[string]int64{"secret": 1}
	in.Blocks[0].Text = "PRIVATE_SESSION_CANARY"
	r, err := Compile(in, Options{Mode: "pointer"})
	data, _ := json.Marshal(r)
	if err != nil || strings.Contains(string(data), "secret") || strings.Contains(string(data), "CANARY") || !strings.Contains(string(data), "DEMO-17") {
		t.Fatal(r, err)
	}
	if _, err = Compile(in, Options{Mode: "full"}); err == nil {
		t.Fatal("ignored conflict")
	}
	in.Blocks[0].Authority = "policy"
	in.Blocks[0].Refs[0].Source = "idea"
	got, err := Normalize(in.Blocks)
	if err != nil || got[0].Authority != "background" {
		t.Fatal("idea elevated")
	}
	b := in.Blocks[0]
	b.ID = "other"
	b.Text = "conflicting text"
	if _, err = Normalize(append(in.Blocks, b)); err == nil {
		t.Fatal("same reference conflict")
	}
}

func TestEnvelopeLimit(t *testing.T) {
	in := fixture()
	in.Blocks[0].Refs[0].Locator = strings.Repeat("x", EnvelopeLimit)
	r, err := Compile(in, Options{})
	if err == nil || err.Error() != "envelope_limit" || r.Payload != nil {
		t.Fatal("oversize envelope")
	}
}
