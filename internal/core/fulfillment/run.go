package fulfillment

import (
	"slices"
	"strings"
)

func (r Release) Active() bool {
	return r.Decision == "approved" && !slices.Contains([]string{"failed", "delivered", "rollback"}, r.Phase)
}
func Digest(s string) bool {
	return len(s) == 71 && strings.HasPrefix(s, "sha256:") && strings.Trim(s[7:], "0123456789abcdef") == ""
}

// Only the internal runner writes these events. A fresh delivery must follow
// every step. Recovery may reconcile an interrupted step but never repeat it.
func (b *Book) recordRun(c Change) error {
	r := b.Releases[c.Release]
	if r.Preview == nil || !r.Active() || r.Version != c.Version || r.Target.Environment != c.Environment || c.Product != r.Product || c.Evidence == "" {
		return ErrInvalid
	}
	next := map[string]string{"": "build", "build": "test", "test": "backup", "backup": "transfer", "transfer": "activate", "activate": "verify", "verify": "delivered"}
	if c.Stage == "" || next[r.Phase] != c.Stage {
		switch c.Stage {
		case "unknown", "failed", "rollback":
			if r.Phase == "" {
				return ErrInvalid
			}
		case "delivered":
			if r.Phase != "activate" && r.Phase != "unknown" {
				return ErrInvalid
			}
		default:
			return ErrInvalid
		}
	}
	if c.Stage == "test" {
		if len(c.Artifacts) != 1 || !Digest(c.Artifacts[0]) {
			return ErrInvalid
		}
		r.Digest = c.Artifacts[0]
	}
	if c.Stage == "delivered" {
		if !Digest(r.Digest) || !slices.Equal(c.Commits, r.Commits) {
			return ErrInvalid
		}
		r.Included = slices.Clone(r.Tickets)
		for _, id := range r.Included {
			p := b.Plans[id]
			u, ok := p.Units[r.Product]
			if !ok || u.Target.Environment != r.Target.Environment || u.Target.Repository != 0 && u.Target.Repository != r.Target.Repository || u.Target.Kind != "service" || !slices.Contains(r.Commits, p.MergeVersion) {
				continue
			}
			u.Stage, u.Release, u.Evidence, u.Next, u.Step = "delivered", c.Release, c.Evidence, "", len(u.Target.Sequence())
			u.Exception = ""
			u.Exceptions = nil
			p.Units[r.Product] = u
		}
	}
	r.Phase, r.Receipt, r.Recovery = c.Stage, c.Evidence, c.Next
	b.Releases[c.Release] = r
	return nil
}
