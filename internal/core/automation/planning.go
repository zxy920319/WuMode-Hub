package automation

import (
	"encoding/json"
	"github.com/google/uuid"
	"strings"
)

type Candidate struct {
	ID    uuid.UUID `json:"id"`
	Title string    `json:"title"`
	State string    `json:"state"`
}
type Planning struct {
	TaskVersion         int64       `json:"task_version"`
	InstructionRevision int64       `json:"instruction_revision"`
	Parent              *uuid.UUID  `json:"parent_id,omitempty"`
	Children            []Candidate `json:"children"`
	Candidates          []Candidate `json:"candidates,omitempty"`
	Analysis            *Analysis   `json:"analysis,omitempty"`
	Plan                *Plan       `json:"plan,omitempty"`
}

type Plan struct {
	Items []PlanItem `json:"items"`
}
type PlanItem struct {
	Title           string     `json:"title"`
	Acceptance      []string   `json:"acceptance"`
	DuplicateReason string     `json:"duplicate_reason"`
	DuplicateOf     *uuid.UUID `json:"duplicate_of,omitempty"`
}

func (r Recipe) Planning() bool {
	return (len(r.Steps) == 4 || len(r.Steps) == 6 || len(r.Steps) == 8) && r.Steps[3].Kind == "plan"
}
func (r Recipe) Creates() bool { return r.Planning() && len(r.Steps) >= 6 }

type Batch struct {
	Mode     string       `json:"mode"`
	Approved bool         `json:"approved"`
	Items    []ItemResult `json:"items"`
	Label    string       `json:"label_result,omitempty"`
}
type ItemResult struct {
	Key     uuid.UUID  `json:"item_key"`
	Ticket  uuid.UUID  `json:"ticket_id"`
	Status  string     `json:"status"`
	Receipt *uuid.UUID `json:"receipt,omitempty"`
}

func normalize(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
func validText(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && len(s) <= limit && !strings.ContainsRune(s, 0)
}
func ParsePlan(data []byte, known []Candidate) (Plan, string) {
	var plan Plan
	if len(data) > MaxOutput || Strict(data, &plan) != nil {
		return Plan{}, "output"
	}
	if len(plan.Items) == 0 || len(plan.Items) > 12 {
		return Plan{}, "items"
	}
	seen := map[string]bool{}
	for i := range plan.Items {
		item := &plan.Items[i]
		item.Title = strings.TrimSpace(item.Title)
		key := normalize(item.Title)
		if !validText(item.Title, 800) || len([]rune(item.Title)) > 200 || strings.ContainsAny(item.Title, "\r\n") || seen[key] {
			return Plan{}, "title"
		}
		seen[key] = true
		if len(item.Acceptance) == 0 || len(item.Acceptance) > 10 {
			return Plan{}, "acceptance"
		}
		for _, v := range item.Acceptance {
			if !validText(v, 1024) {
				return Plan{}, "acceptance"
			}
		}
		if !validText(item.DuplicateReason, 1024) {
			return Plan{}, "duplicate_reason"
		}
		valid, matched := false, false
		exact := false
		for _, c := range known {
			if normalize(c.Title) == key {
				exact = true
			}
			if item.DuplicateOf != nil && c.ID == *item.DuplicateOf {
				valid = true
				matched = normalize(c.Title) == key
			}
		}
		if item.DuplicateOf != nil && !valid || exact && !matched {
			return Plan{}, "duplicate_of"
		}
	}
	return plan, ""
}

var PlanSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["items"],"properties":{"items":{"type":"array","minItems":1,"maxItems":12,"items":{"type":"object","additionalProperties":false,"required":["title","acceptance","duplicate_reason"],"properties":{"title":{"type":"string","maxLength":200},"acceptance":{"type":"array","minItems":1,"maxItems":10,"items":{"type":"string"}},"duplicate_reason":{"type":"string"},"duplicate_of":{"type":"string","format":"uuid"}}}}}}`)
