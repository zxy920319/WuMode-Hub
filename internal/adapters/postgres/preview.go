package postgres

import (
	f "github.com/zxy920319/WuMode-Hub/internal/core/fulfillment"
	"slices"
)

// Recompute from the project while holding the existing project lock. Clients
// may add direct commits but may not subtract an observed pending change.
func (l DeliveryLedger) checkPreview(c f.Change) error {
	p, target, previous, commits := c.Preview, c.Targets[c.Product], c.Previous, c.Commits
	if c.Action == "decision" {
		r := l.Releases[c.Release]
		p, target, previous, commits = r.Preview, r.Target, r.Previous, r.Commits
	}
	if p == nil || l.Repository == nil || l.Repository.ID != target.Repository || target.FullName != l.Repository.FullName || l.Repository.Target != target.Branch {
		return ErrInvalidCommand
	}
	var entries []f.Entry
	matched := false
	for _, row := range l.Inventory {
		if row.Target.Repository != target.Repository {
			continue
		}
		if row.Product != "" && (row.Product != c.Product || row.Target.Environment != target.Environment) {
			continue
		}
		if matched || previous != row.Running || row.Running == "" && row.VerifiedAt != nil {
			return DeliveryGap("verify running baseline first")
		}
		matched = true
		for _, m := range row.Main {
			if m.Status == "delivered" {
				continue
			}
			if c.Action == "decision" && !slices.Contains(commits, m.SHA) {
				continue
			}
			if c.Action == "decision" && (m.Status == "pending" || m.Status == "approved" || m.Status == "running") && m.beforeReview != "" {
				// The pending presentation must not change the pinned review.
				m.Status = m.beforeReview
				for _, original := range p.Changes {
					if original.SHA == m.SHA && original.Status == "confirm_target" && m.Status == "await_batch" {
						m.Status = original.Status
					}
				}
			}
			entries = append(entries, f.Entry{SHA: m.SHA, Ticket: m.Ticket, PR: m.PR, Status: m.Status})
		}
	}
	if !matched || !slices.Equal(entries, p.Changes) {
		return DeliveryGap("refresh release scope and reconcile all changes")
	}
	return nil
}
