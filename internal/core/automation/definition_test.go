package automation

import (
	"github.com/google/uuid"
	"testing"
)

func TestRecipe(t *testing.T) {
	p := uuid.New()
	input := Operation{Kind: "load", ID: "data"}
	prompt := Operation{Kind: "analyze", ID: "judge", Input: "data", Prompt: uuid.New()}
	label := Operation{Kind: "label", ID: "mark", Input: "data", When: "judge"}
	r := Recipe{Title: "triage", Protocol: Protocol, Trigger: "invoke", DefaultLabel: "default", Projects: map[string]Mapping{p.String(): {Label: "project", InvokeLabel: "trigger", Choices: []string{"approved"}}}, Steps: []Operation{input, prompt, label}}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"": "trigger", "approved": "approved"} {
		if v, e := r.Resolve(p, k); e != nil || v.Label != want {
			t.Fatal(v, e)
		}
	}
	if _, e := r.Resolve(p, "arbitrary"); e == nil {
		t.Fatal("override")
	}
	if _, e := r.Resolve(uuid.New(), ""); e == nil {
		t.Fatal("scope")
	}
	for _, bad := range []Operation{{Kind: "analyze", ID: "judge", Input: "judge", Prompt: uuid.New()}, {Kind: "label", ID: "tag", When: "data", Input: "data"}, {Kind: "run", ID: "cmd"}, {Kind: "label", ID: "data", Input: "data"}, {Kind: "analyze", ID: "a", Input: "data"}} {
		r.Steps = []Operation{input, bad}
		if r.Validate() == nil {
			t.Fatal(bad)
		}
	}
}
