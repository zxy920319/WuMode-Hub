package postgres

import "slices"

// A decision is scoped to the observed changes of one target. No global
// dismissal is stored, so a later merge or probe can demand attention again.
func releaseAttention(stage string, row ReleaseTarget) []string {
	if stage != InUse {
		return nil
	}
	var result []string
	add := func(kind string) {
		if !slices.Contains(result, kind) {
			result = append(result, kind)
		}
	}
	if row.Incident {
		add("failed")
	}
	for _, m := range row.Main {
		switch m.Status {
		case "exempt", "waive", "defer", "paused", "delivered", "superseded", "approved", "running":
		case "pending", "confirm_target", "verify":
			add(m.Status)
		case "failed", "unknown", "rollback", "reverted":
			add("failed")
		default:
			add("await_batch")
		}
	}
	return result
}
