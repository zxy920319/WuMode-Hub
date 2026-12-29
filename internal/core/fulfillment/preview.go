package fulfillment

import (
	"slices"
	"strings"
)

type Entry struct {
	Ticket, SHA, Status string
	PR                  int64
}
type Preview struct {
	CI, Migration, Downtime, Backup, Rollback string
	Changes                                   []Entry
	Carry                                     string
}

func fullSHA(s string) bool { return len(s) == 40 && strings.Trim(s, "0123456789abcdef") == "" }

func (b *Book) reviewBatch(c Change, owner bool) error {
	// Legacy narrated approvals cannot authorize an executable batch.
	if !owner || strings.TrimSpace(c.Release) == "" {
		return ErrInvalid
	}
	r, exists := b.Releases[c.Release]
	if c.Action == "decision" {
		if !exists || r.Preview == nil || c.Preview != nil || r.Decision != "pending" || !slices.Contains([]string{"approved", "paused", "cancelled"}, c.Stage) || c.Version != r.Version || c.Environment != r.Target.Environment || c.Product != r.Product || c.Scope != r.Scope {
			return ErrInvalid
		}
		if c.Stage == "approved" {
			for _, other := range b.Releases {
				if other.Active() && other.Product == r.Product && other.Target.Environment == r.Target.Environment {
					return ErrInvalid
				}
			}
		}
		r.Decision = c.Stage
		b.Releases[c.Release] = r
		return nil
	}
	p := c.Preview
	t := c.Targets[c.Product]
	if c.Action != "request" || exists || p == nil || !fullSHA(c.Version) || c.Previous != "" && !fullSHA(c.Previous) || c.Previous == c.Version || len(c.Commits) == 0 || c.Commits[0] != c.Version || len(c.Artifacts) != 1 || len(c.Targets) != 1 || !t.valid() || t.Kind != "service" || t.Repository <= 0 || c.Environment != t.Environment || len(c.Included) > 0 {
		return ErrInvalid
	}
	for _, value := range []string{c.Product, c.Scope, c.Artifacts[0], t.FullName, t.Branch, p.CI, p.Migration, p.Downtime, p.Backup, p.Rollback} {
		if strings.TrimSpace(value) == "" {
			return ErrInvalid
		}
	}
	seen := map[string]bool{}
	for _, sha := range c.Commits {
		if !fullSHA(sha) || seen[sha] || sha == c.Previous {
			return ErrInvalid
		}
		seen[sha] = true
	}
	var ids []string
	tickets := map[string]bool{}
	for _, m := range p.Changes {
		if !seen[m.SHA] {
			return ErrInvalid
		}
		if m.Ticket != "" && !tickets[m.Ticket] {
			tickets[m.Ticket] = true
			ids = append(ids, m.Ticket)
		}
		if slices.Contains([]string{"defer", "paused", "exempt", "waive", "superseded"}, m.Status) && strings.TrimSpace(p.Carry) == "" {
			return ErrInvalid
		}
	}
	if !slices.Equal(ids, c.Tickets) {
		return ErrInvalid
	}
	for _, other := range b.Releases {
		if other.Product == c.Product && other.Target.Environment == t.Environment && (other.Active() || other.Decision == "pending") {
			return ErrInvalid
		}
	}
	b.Releases[c.Release] = Release{Preview: p, Product: c.Product, Target: t, Previous: c.Previous, Version: c.Version, Commits: c.Commits, Artifacts: c.Artifacts, Scope: c.Scope, Tickets: ids, Decision: "pending"}
	return nil
}
