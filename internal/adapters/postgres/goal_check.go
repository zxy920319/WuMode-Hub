package postgres

import "strings"

// Keep the assessment in the same immutable result as criterion evidence.
// The agent evaluates meaning. The server verifies presence and outcome.
func (r Requirements) goalEvidence(evidence map[string]string) (int, bool) {
	d := r.Ticket.Definition
	if len(r.goalGaps(evidence)) != 0 {
		return 0, false
	}
	if strings.TrimSpace(d.Goal) == "" && d.GoalSource == "" {
		return 0, true
	}
	n := 4
	for _, key := range []string{"goal.changes", "goal.decisions", "goal.references"} {
		if value, ok := evidence[key]; ok {
			if strings.TrimSpace(value) == "" {
				return 0, false
			}
			n++
		}
	}
	return n, true
}
