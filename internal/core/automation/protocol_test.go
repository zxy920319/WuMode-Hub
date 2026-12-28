package automation

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestExecutorContract(t *testing.T) {
	raw, err := os.ReadFile("../../../api/automation-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Version    int `json:"protocol_version"`
		Capability string
		Examples   []struct {
			Output json.RawMessage
			Expect string
		}
		Recovery [][]string
	}
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if !Supports(fixture.Version, []string{fixture.Capability}) || Supports(1, []string{"ticket.review"}) || Supports(2, []string{PromptCapability}) || len(fixture.Recovery) != 7 || len(fixture.Examples) < 6 {
		t.Fatal("capability or vectors")
	}
	for _, kind := range []string{"caller", "assistant"} {
		t.Run(kind, func(t *testing.T) {
			now := time.Now()
			a := Assignment{Step: Step{uuid.New(), "analyze", 1, uuid.New(), 2, 47}, Holder: Executor{kind, uuid.New()}, Expires: now.Add(time.Hour)}
			for _, test := range fixture.Examples {
				s := Submission{a.Step, test.Output}
				if got := a.Check(now, a.Holder, s); got != "" {
					t.Fatal(got)
				}
				x, got := Analyze(s.Output)
				if got == "" {
					got = "continue"
					if !*x.Ready {
						got = "needs_input"
					}
				}
				if got != test.Expect {
					t.Errorf("%s: got %q", s.Output, got)
				}
			}
			s := Submission{Step: a.Step}
			if a.Check(a.Expires, a.Holder, s) != "stale_lease" || a.Check(now, Executor{kind, uuid.New()}, s) != "forbidden" {
				t.Fatal("holder/expiry")
			}
			s.Input++
			if a.Check(now, a.Holder, s) != "context_changed" {
				t.Fatal("stale input")
			}
			s.Generation--
			if a.Check(now, a.Holder, s) != "stale_lease" {
				t.Fatal("reassigned")
			}
		})
	}
	for _, raw := range []string{`{"ready":true,"Ready":false,"missing":[],"reason":"a"}`, `{} {}`, `{"ready":true,"missing":[],"reason":"a","actions":[]}`} {
		if _, e := Analyze([]byte(raw)); e == "" {
			t.Error(raw)
		}
	}
}
