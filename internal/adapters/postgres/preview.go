package postgres

import f "github.com/zxy920319/WuMode-Hub/internal/core/fulfillment"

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
	// A decision covers only the pinned commits. Preserve the status
	// presented for review even if the batch is now shown as pending.
	var pinned map[string]bool
	if c.Action == "decision" {
		pinned = make(map[string]bool, len(commits))
		for _, sha := range commits {
			pinned[sha] = false
		}
		for _, e := range p.Changes {
			if _, ok := pinned[e.SHA]; ok && e.Status == "confirm_target" {
				pinned[e.SHA] = true
			}
		}
	}
	const refresh = DeliveryGap("refresh release scope and reconcile all changes")
	i := 0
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
			confirm, included := pinned[m.SHA]
			if pinned != nil && !included {
				continue
			}
			if included && (m.Status == "pending" || m.Status == "approved" || m.Status == "running") && m.beforeReview != "" {
				m.Status = m.beforeReview
				if confirm && m.Status == "await_batch" {
					m.Status = "confirm_target"
				}
			}
			entry := f.Entry{SHA: m.SHA, Ticket: m.Ticket, PR: m.PR, Status: m.Status}
			if i == len(p.Changes) || p.Changes[i] != entry {
				return refresh
			}
			i++
		}
	}
	if !matched || i != len(p.Changes) {
		return refresh
	}
	return nil
}
