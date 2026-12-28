// Package automation defines the wire-independent rules shared by automation adapters.
package automation

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	Protocol         = 1
	PromptCapability = "automation.prompt"
	MaxOutput        = 32 << 10
)

type Executor struct {
	Kind string    `json:"kind"` // caller or assistant
	ID   uuid.UUID `json:"id"`   // authenticated session or paired device
}

type Step struct {
	Run        uuid.UUID `json:"run_id"`
	ID         string    `json:"step_id"`
	Attempt    int       `json:"attempt"`
	Lease      uuid.UUID `json:"lease_id"`
	Generation int64     `json:"generation"`
	Input      int64     `json:"input_revision"`
}
type Assignment struct {
	Step
	Holder  Executor  `json:"holder"`
	Expires time.Time `json:"expires_at"`
}
type Submission struct {
	Step
	Output json.RawMessage `json:"output"`
}

// Check is called after authentication, permission checks and request replay lookup.
// The holder is resolved by the adapter, never accepted from the submission.
func (a Assignment) Check(now time.Time, who Executor, s Submission) string {
	if who.ID == uuid.Nil || (who.Kind != "caller" && who.Kind != "assistant") || a.Holder != who {
		return "forbidden"
	}
	if a.Lease == uuid.Nil || !now.Before(a.Expires) || a.Run != s.Run || a.ID != s.ID || a.Lease != s.Lease || a.Attempt != s.Attempt || a.Generation != s.Generation {
		return "stale_lease"
	}
	if a.Input != s.Input {
		return "context_changed"
	}
	return ""
}

func Supports(version int, capabilities []string) bool {
	for _, name := range capabilities {
		if version == Protocol && name == PromptCapability {
			return true
		}
	}
	return false
}

// Strict rejects trailing values, unknown fields and duplicate object keys.
func Strict(data []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	if err := unique(d, 0); err != nil {
		return err
	}
	d = json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("trailing data")
	}
	return nil
}

func unique(d *json.Decoder, depth int) error {
	if depth > 32 {
		return errors.New("nesting limit")
	}
	t, err := d.Token()
	if err != nil {
		return err
	}
	if t != json.Delim('{') && t != json.Delim('[') {
		return nil
	}
	seen := map[string]bool{}
	for d.More() {
		if t == json.Delim('{') {
			k, err := d.Token()
			if err != nil {
				return err
			}
			key := strings.ToLower(k.(string))
			if seen[key] {
				return errors.New("duplicate key")
			}
			seen[key] = true
		}
		if err := unique(d, depth+1); err != nil {
			return err
		}
	}
	_, err = d.Token()
	return err
}

type Analysis struct {
	Ready   *bool    `json:"ready"`
	Missing []string `json:"missing"`
	Reason  string   `json:"reason"`
}

func Analyze(raw []byte) (Analysis, string) {
	var a Analysis
	if len(raw) > MaxOutput || Strict(raw, &a) != nil {
		return Analysis{}, "output"
	}
	if a.Ready == nil {
		return Analysis{}, "ready"
	}
	if a.Missing == nil || len(a.Missing) > 32 || !*a.Ready && len(a.Missing) == 0 {
		return Analysis{}, "missing"
	}
	for _, m := range a.Missing {
		if strings.TrimSpace(m) == "" || len(m) > 1024 {
			return Analysis{}, "missing"
		}
	}
	if strings.TrimSpace(a.Reason) == "" || len(a.Reason) > 2048 {
		return Analysis{}, "reason"
	}
	return a, ""
}
