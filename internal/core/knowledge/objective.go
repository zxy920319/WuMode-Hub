package knowledge

import (
	"strings"
)

// An objective belongs to an immutable instruction revision. Symbolic
// identifiers locate a contribution, not a permission or an approval.
type Objective struct {
	Outcome       string         `json:"outcome"`
	Phase         string         `json:"phase,omitempty"`
	Period        string         `json:"period,omitempty"`
	Contributions []Contribution `json:"contributions,omitempty"`
}
type Contribution struct {
	Subsystem string   `json:"subsystem"`
	Change    string   `json:"change"`
	Evidence  string   `json:"evidence"`
	Measure   string   `json:"measure,omitempty"`
	Baseline  *float64 `json:"baseline"`
	Target    *float64 `json:"target"`
}

func (o *Objective) valid() bool {
	if strings.TrimSpace(o.Outcome) == "" || len(o.Contributions) > 12 {
		return false
	}
	for _, c := range o.Contributions {
		if strings.TrimSpace(c.Subsystem) == "" || strings.TrimSpace(c.Change) == "" || strings.TrimSpace(c.Evidence) == "" {
			return false
		}
		if (c.Baseline != nil || c.Target != nil) && strings.TrimSpace(c.Measure) == "" {
			return false
		}
	}
	return true
}

type TicketObjective struct {
	Ticket        string `json:"ticket_id"`
	Source        string `json:"source_ticket_id"`
	Revision      int64  `json:"task_version,omitempty"`
	Goal          string `json:"goal,omitempty"`
	Comparison    string `json:"comparison"`
	ProjectSource *int   `json:"project_source,omitempty"`
}

// Different wording can be a refinement. Surface both references without
// pretending a text comparison establishes a semantic contradiction.
func (f *Foundations) CompareTicket(t TicketObjective) {
	t.Comparison = "unknown"
	project := f.Description
	for i, s := range f.Sources {
		if s.Kind != "instruction" || s.Guide == nil {
			continue
		}
		if s.Guide.Objective != nil {
			project = s.Guide.Objective.Outcome
			t.ProjectSource = &i
		} else if s.Guide.Mission != "" {
			project = s.Guide.Mission
			t.ProjectSource = &i
		}
	}
	if strings.TrimSpace(t.Goal) != "" && strings.TrimSpace(project) != "" {
		if strings.TrimSpace(t.Goal) == strings.TrimSpace(project) {
			t.Comparison = "same_text"
		} else {
			t.Comparison = "clarify_contribution"
		}
	}
	f.Ticket = &t
}
