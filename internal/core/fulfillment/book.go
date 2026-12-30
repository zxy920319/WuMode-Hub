// Package fulfillment tracks current delivery independently of ticket completion.
package fulfillment

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

type Target struct {
	PublicPR          string `json:",omitempty"`
	DeckRelease       bool   `json:",omitempty"`
	ReleaseVersion    string `json:",omitempty"`
	Repository        int64
	FullName, Branch  string
	Kind, Environment string
	Steps             []string
}
type Unit struct {
	Required                                                            bool   `json:",omitempty"`
	AfterCompletion                                                     bool   `json:",omitempty"`
	Successor                                                           string `json:",omitempty"`
	Exceptions                                                          map[int]string
	Target                                                              Target
	Version, Stage, Reason, Next, Handler, Exception, Release, Evidence string
	Step                                                                int
	Since                                                               time.Time
}
type Plan struct {
	MergeVersion, Exclusion            string  `json:",omitempty"`
	ReleaseStatus                      string  `json:",omitempty"`
	RequiredPRs                        []int64 `json:",omitempty"`
	Commits, PRs                       []string
	Verified                           bool
	Units                              map[string]Unit
	Reason, Git, Branch, Next, Handler string
	Since                              time.Time
	Abandoned                          bool
}
type Release struct {
	Phase, Digest, Receipt, Recovery            string   `json:",omitempty"`
	Preview                                     *Preview `json:",omitempty"`
	Commits, Artifacts, PRs, PreviousCommits    []string
	Product, Previous, Version, Scope, Decision string
	Target                                      Target
	Tickets                                     []string
	Included                                    []string
}
type Book struct {
	Revision  int64
	Templates map[string]Target
	Plans     map[string]Plan
	Releases  map[string]Release
	Baseline  map[string]time.Time
}
type Change struct {
	CompletedMerges                                                                                    map[string]string `json:",omitempty"`
	Preview                                                                                            *Preview          `json:",omitempty"`
	ValidUntil                                                                                         *time.Time        `json:",omitempty"`
	RequiredPRs                                                                                        []int64           `json:",omitempty"`
	Successor                                                                                          string            `json:",omitempty"`
	Environment                                                                                        string
	Reverted, PreviousCommits                                                                          []string
	Versions                                                                                           map[string]string
	Steps                                                                                              []int
	Commits, Artifacts, PRs                                                                            []string
	Action, Product, Version, Previous, Release, Scope, Reason, Stage, Next, Handler, Evidence, Branch string
	Tickets                                                                                            []string
	Targets                                                                                            map[string]Target
	Included                                                                                           []string
}

var ErrInvalid = errors.New("invalid or unauthorized delivery transition")
var steps = map[string][]string{
	"none": {}, "git": {}, "service": {"deploy", "verify"}, "install": {"install", "verify"},
	"desktop": {"build", "verify"}, "package": {"build", "publish", "verify"}, "site": {"publish", "verify"},
}

func (t Target) Sequence() []string {
	if t.Kind == "custom" {
		return t.Steps
	}
	return steps[t.Kind]
}
func releaseLabel(value string) bool {
	if value == "" || len(value) > 64 || strings.Contains(value, "..") {
		return false
	}
	for i, r := range value {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && strings.ContainsRune("._-", r)) {
			return false
		}
	}
	return true
}
func (t Target) valid() bool {
	if t.PublicPR != "" {
		_, _, ok := repository.ParsePullLink(t.PublicPR)
		return ok && t.Kind == "git" && t.Repository == 0 && t.FullName == "" && t.Branch == "" &&
			!t.DeckRelease && t.ReleaseVersion == "" && t.Environment == "" && len(t.Steps) == 0
	}
	if t.ReleaseVersion != "" && (!t.DeckRelease || !releaseLabel(t.ReleaseVersion)) {
		return false
	}
	if t.DeckRelease && (!releaseLabel(t.Environment) || t.Repository != 0 || !slices.Contains([]string{"package", "service", "install", "site", "desktop"}, t.Kind)) {
		return false
	}
	if t.Kind == "custom" {
		if len(t.Steps) == 0 {
			return false
		}
		for _, s := range t.Steps {
			if strings.TrimSpace(s) == "" {
				return false
			}
		}
		return t.Environment != ""
	}
	_, ok := steps[t.Kind]
	return ok && len(t.Steps) == 0 && (len(t.Sequence()) == 0 || strings.TrimSpace(t.Environment) != "")
}
func (t Target) same(o Target) bool {
	if t.PublicPR != o.PublicPR {
		return false
	}
	return t.DeckRelease == o.DeckRelease && t.ReleaseVersion == o.ReleaseVersion && t.Repository == o.Repository && t.FullName == o.FullName && t.Branch == o.Branch && t.Kind == o.Kind && t.Environment == o.Environment && slices.Equal(t.Steps, o.Steps)
}
func (u Unit) Pending() bool {
	return u.Stage != "superseded" && u.Exception != "waive" && len(u.Target.Sequence()) > 0 && u.Stage != "delivered"
}
func (u Unit) Deferred() bool {
	for i := u.Step; i < len(u.Target.Sequence()); i++ {
		if u.Exceptions[i] == "" {
			return false
		}
	}
	return true
}
func (u *Unit) advance() {
	seq := u.Target.Sequence()
	for u.Step < len(seq) && u.Exceptions[u.Step] == "waive" {
		u.Step++
	}
	if u.Step == len(seq) {
		u.Next = ""
		u.Stage = "delivered"
		u.Exception = ""
		for _, mode := range u.Exceptions {
			if mode == "waive" {
				u.Exception = "waive"
				u.Stage = "exempt"
			}
		}
	} else {
		u.Next = seq[u.Step]
		u.Stage = "waiting"
	}
}
func (p Plan) Missing(archive bool) string {
	if p.Abandoned {
		return "cancel abandoned work"
	}
	if len(p.Units) == 0 && strings.TrimSpace(p.Reason) == "" {
		return "record affected products or a no-release reason"
	}
	for k, u := range p.Units {
		if u.Pending() && (archive || !u.AfterCompletion && !u.Deferred()) {
			return k + ": " + u.Stage + " " + u.Next
		}
	}
	return ""
}
func (p Plan) Pending() bool {
	if p.Abandoned {
		return false
	}
	if p.Git != "" && p.Git != "main" {
		return true
	}
	for _, u := range p.Units {
		if u.Pending() {
			return true
		}
	}
	return false
}

// A release may supply a complete commit inventory or an explicit, reviewed
// inclusion list (for cherry-picks and reverted changes). Never infer a ticket
// from a branch name or a successful CI run.
func (b *Book) membership(c Change, r Release) ([]string, error) {
	if c.Included != nil {
		for _, id := range c.Included {
			if !slices.Contains(r.Tickets, id) {
				return nil, ErrInvalid
			}
		}
		return slices.Clone(c.Included), nil
	}
	if c.Commits == nil {
		return nil, ErrInvalid
	}
	var included []string
	for _, id := range r.Tickets {
		p := b.Plans[id]
		if len(p.Commits) == 0 {
			continue
		}
		matched := true
		for _, sha := range p.Commits {
			if !slices.Contains(c.Commits, sha) || slices.Contains(c.Reverted, sha) {
				matched = false
				break
			}
		}
		if matched {
			included = append(included, id)
		}
	}
	return included, nil
}

// Reconcile a verified rollback inventory against the last actual releases.
// This can reopen outstanding delivery, never grant new success by ancestry.
func (b *Book) restore(c Change, now time.Time) error {
	if c.Included == nil || c.Evidence == "" || c.Version == "" || c.Next == "" || c.Reason == "" || c.Product == "" || c.Environment == "" {
		return ErrInvalid
	}
	for id, p := range b.Plans {
		u, ok := p.Units[c.Product]
		if !ok || u.Target.Environment != c.Environment || u.Stage != "delivered" || slices.Contains(c.Included, id) {
			continue
		}
		u.Stage = "rollback"
		u.Release = ""
		u.Step = 0
		u.Next = c.Next
		u.Reason = c.Reason
		u.Evidence = c.Evidence
		u.Since = now
		u.Exceptions = nil
		u.Exception = ""
		p.Units[c.Product] = u
	}
	return nil
}

// Apply mutates a transaction-local copy. Discard it on any error.
func (b *Book) Apply(c Change, owner bool, now time.Time) error {
	if b.Plans == nil {
		b.Plans = map[string]Plan{}
		b.Releases = map[string]Release{}
		b.Templates = map[string]Target{}
		b.Baseline = map[string]time.Time{}
	}
	if c.Action == "runner" {
		return b.recordRun(c)
	}
	if c.Preview != nil || c.Release != "" && b.Releases[c.Release].Preview != nil {
		return b.reviewBatch(c, owner)
	}
	if c.Action == "main_commit" {
		t := c.Targets[c.Product]
		if !owner || len(c.Tickets) > 0 || len(c.Targets) != 1 || t.Repository <= 0 || strings.TrimSpace(t.Branch) == "" || strings.TrimSpace(c.Evidence) == "" || len(c.Version) != 40 || strings.Trim(c.Version, "0123456789abcdef") != "" {
			return ErrInvalid
		}
		return nil
	}
	if c.Action == "restore" && owner {
		return ErrInvalid
	}
	if c.Action == "restore" {
		return b.restore(c, now)
	}
	if c.Action == "template" {
		if !owner || len(c.Targets) == 0 {
			return ErrInvalid
		}
		for k, t := range c.Targets {
			if k == "" || t.PublicPR != "" || !t.valid() {
				return ErrInvalid
			}
			if t.DeckRelease {
				for name, current := range b.Templates {
					if name != k && current.DeckRelease {
						return ErrInvalid
					}
				}
			}
			b.Templates[k] = t
			if b.Baseline[k].IsZero() {
				b.Baseline[k] = now
			}
		}
		return nil
	}
	agent := c.Action == "agent_approve"
	if agent || c.Action == "decision" || c.Action == "result" {
		r, ok := b.Releases[c.Release]
		if !ok {
			return ErrInvalid
		}
		if agent || c.Action == "decision" {
			if agent {
				if owner || c.Stage != "approved" || r.Decision != "pending" || strings.TrimSpace(c.Evidence) == "" ||
					c.Product != r.Product || c.Version != r.Version || c.Environment != r.Target.Environment || c.Scope != r.Scope ||
					!slices.Equal(c.Tickets, r.Tickets) || len(r.Tickets) == 0 {
					return ErrInvalid
				}
			} else if !owner || r.Decision == "approved" || !slices.Contains([]string{"approved", "paused"}, c.Stage) {
				return ErrInvalid
			}
			r.Decision = c.Stage
			b.Releases[c.Release] = r
		} else if owner || r.Decision != "approved" || strings.TrimSpace(c.Evidence) == "" {
			return ErrInvalid
		}
		if c.Action == "result" {
			if c.Version != "" && c.Version != r.Version || c.Environment != "" && c.Environment != r.Target.Environment || c.Product != "" && c.Product != r.Product {
				return ErrInvalid
			}
			if !slices.Contains([]string{"running", "passed", "failed", "unknown"}, c.Stage) {
				return ErrInvalid
			}
			included, err := b.membership(c, r)
			if err != nil {
				return err
			}
			c.Included = included
			if c.Commits != nil {
				r.Commits = c.Commits
			}
			if c.Artifacts != nil {
				r.Artifacts = c.Artifacts
			}
			if c.PRs != nil {
				r.PRs = c.PRs
			}
		}
		for _, id := range r.Tickets {
			p := b.Plans[id]
			u, ok := p.Units[r.Product]
			if !ok || u.Release != c.Release || !u.Target.same(r.Target) || u.Version != r.Version || p.Abandoned || u.Exception == "waive" {
				return ErrInvalid
			}
			if agent || c.Action == "decision" {
				if agent && u.Stage != "pending" || u.Step >= len(u.Target.Sequence()) {
					return ErrInvalid
				}
				u.Stage = r.Decision
				u.Next = u.Target.Sequence()[u.Step]
			} else {
				if u.Stage == "delivered" {
					if !slices.Contains(c.Included, id) || c.Stage != "passed" {
						return ErrInvalid
					}
					continue
				}
				if !slices.Contains(c.Included, id) {
					u.Step = 0
					u.Stage = "excluded"
					u.Next = "check inclusion"
				} else {
					switch c.Stage {
					case "passed":
						if u.Step >= len(u.Target.Sequence()) || c.Scope != u.Target.Sequence()[u.Step] {
							return ErrInvalid
						}
						u.Step++
						u.advance()
					case "running", "failed", "unknown":
						if c.Next == "" || c.Reason == "" {
							return ErrInvalid
						}
						u.Stage = c.Stage
						u.Next = c.Next
					default:
						return ErrInvalid
					}
				}
				u.Evidence = c.Evidence
				u.Reason = c.Reason
				u.Handler = c.Handler
			}
			u.Since = now
			p.Units[r.Product] = u
		}
		if c.Action == "result" {
			r.Included = slices.Clone(c.Included)
			b.Releases[c.Release] = r
		}
		return nil
	}
	if len(c.Tickets) == 0 {
		return ErrInvalid
	}
	var release Release
	if c.Action == "request" {
		if _, exists := b.Releases[c.Release]; exists || c.Release == "" || c.Scope == "" || c.Version == "" {
			return ErrInvalid
		}
		release = Release{Commits: c.Commits, PreviousCommits: c.PreviousCommits, Artifacts: c.Artifacts, PRs: c.PRs, Product: c.Product, Previous: c.Previous, Version: c.Version, Scope: c.Scope, Tickets: c.Tickets, Decision: "pending"}
	}
	for i, id := range c.Tickets {
		p, exists := b.Plans[id]
		if c.Action == "history" {
			if !owner || exists || strings.TrimSpace(c.Evidence) == "" || c.Next == "" || !slices.Contains([]string{"merge", "parent", "main"}, c.Stage) {
				return ErrInvalid
			}
			p = Plan{Reason: c.Evidence, Git: c.Stage, Branch: c.Branch, Next: c.Next, Handler: c.Handler, Since: now}
		} else if c.Action == "verified" {
			// Internal merge proof is independent of configuring a release.
			if !exists {
				if strings.TrimSpace(c.Evidence) == "" {
					return ErrInvalid
				}
				p.Since = now
				p.Units = map[string]Unit{}
			}
			var proof struct{ Result string }
			if json.Unmarshal([]byte(c.Evidence), &proof) == nil {
				if p.MergeVersion != proof.Result {
					p.Exclusion = ""
				}
				p.MergeVersion = proof.Result
			}
			p.Verified = true
			p.Git = "main"
			p.Next = ""
			p.Branch = "main"
		} else if c.Action == "no_release" {
			if !owner || !exists || !p.Verified || c.Version == "" || p.MergeVersion != c.Version || strings.TrimSpace(c.Reason) == "" || len(c.Tickets) != 1 {
				return ErrInvalid
			}
			for _, u := range p.Units {
				if len(u.Target.Sequence()) > 0 {
					return ErrInvalid
				}
			}
			p.Exclusion = c.Version
			p.Reason = c.Reason
		} else if c.Action == "plan" {
			p.Exclusion = ""
			if len(c.RequiredPRs) > 10 {
				return ErrInvalid
			}
			seen := map[int64]bool{}
			for _, pr := range c.RequiredPRs {
				if pr <= 0 || seen[pr] {
					return ErrInvalid
				}
				seen[pr] = true
			}
			for _, pr := range p.RequiredPRs {
				if !seen[pr] && (!owner || strings.TrimSpace(c.Reason) == "") {
					return ErrInvalid
				}
			}
			p.RequiredPRs = slices.Clone(c.RequiredPRs)
			p.Verified = false
			for name := range p.Units {
				if _, kept := c.Targets[name]; !kept && strings.TrimSpace(c.Reason) == "" {
					return ErrInvalid
				}
			}
			if len(c.Targets) == 0 && strings.TrimSpace(c.Reason) == "" {
				return ErrInvalid
			}
			units := map[string]Unit{}
			public := map[string]bool{}
			for k, t := range c.Targets {
				if t.PublicPR != "" {
					// A one-off public proof cannot replace owner settings or authorize a release.
					name, _, ok := repository.ParsePullLink(t.PublicPR)
					name = strings.ToLower(name)
					_, configured := b.Templates[k]
					if !ok || configured || len(c.Tickets) != 1 || public[name] || len(public) >= 5 {
						return ErrInvalid
					}
					public[name] = true
				}
				if t.Kind == "" {
					t = b.Templates[k]
				}
				if t.DeckRelease && !t.same(b.Templates[k]) {
					return ErrInvalid
				}
				if b.Templates[k].Repository != 0 && t.Repository == 0 {
					return ErrInvalid
				}
				if t.Repository != 0 && (t.Repository != b.Templates[k].Repository || t.FullName != b.Templates[k].FullName || t.Branch == "") {
					return ErrInvalid
				}
				version := c.Version
				if c.Versions[k] != "" {
					version = c.Versions[k]
				}
				if k == "" || !t.valid() || version == "" {
					return ErrInvalid
				}
				u := Unit{Target: t, Version: version, Stage: "waiting", Since: now, Handler: c.Handler, Required: p.Units[k].Required}
				if len(t.Sequence()) > 0 {
					u.Next = t.Sequence()[0]
				} else {
					u.Stage = "none"
				}
				if old, ok := p.Units[k]; ok && old.Target.same(t) && old.Version == version && slices.Equal(p.Commits, c.Commits) {
					u = old
				}
				units[k] = u
			}
			p.Commits = c.Commits
			p.PRs = c.PRs
			p.Units = units
			p.Reason = c.Reason
			if !exists {
				p.Since = now
			}
		} else if !exists {
			return ErrInvalid
		} else if c.Action == "progress" {
			if !slices.Contains([]string{"developing", "pr", "merge", "parent", "main", "blocked", "unknown"}, c.Stage) || c.Next == "" || c.Reason == "" {
				return ErrInvalid
			}
			p.Git = c.Stage
			p.Branch = c.Branch
			p.Next = c.Next
			p.Handler = c.Handler
			p.Since = now
			p.Reason = c.Reason
		} else if c.Action == "abandon" {
			if !owner || c.Reason == "" {
				return ErrInvalid
			}
			p.Abandoned = true
			p.Reason = c.Reason
		} else {
			u, ok := p.Units[c.Product]
			if !ok {
				return ErrInvalid
			}
			switch c.Action {
			case "after_completion", "require_delivery", "supersede":
				if !owner || !u.Pending() || c.Version != u.Version || c.Environment != u.Target.Environment || strings.TrimSpace(c.Reason) == "" {
					return ErrInvalid
				}
				if c.Action == "supersede" {
					next, exists := b.Plans[c.Successor]
					successor, valid := next.Units[c.Product]
					if len(c.Tickets) != 1 || id == c.Successor || !exists || next.Abandoned || !valid || successor.Stage == "superseded" || !successor.Target.same(u.Target) || successor.Version == u.Version || strings.TrimSpace(c.Evidence) == "" {
						return ErrInvalid
					}
					u.Successor, u.Stage, u.Release, u.Next, u.Evidence = c.Successor, "superseded", "", "", c.Evidence
				} else {
					u.AfterCompletion = c.Action == "after_completion"
					u.Required = c.Action == "require_delivery"
				}
				u.Reason = c.Reason
			case "waive", "defer":
				if !owner || strings.TrimSpace(c.Reason) == "" || !u.Pending() {
					return ErrInvalid
				}
				if u.Exceptions == nil {
					u.Exceptions = map[int]string{}
				}
				selected := c.Steps
				if len(selected) == 0 {
					for j := u.Step; j < len(u.Target.Sequence()); j++ {
						selected = append(selected, j)
					}
				}
				for _, j := range selected {
					if j < u.Step || j >= len(u.Target.Sequence()) {
						return ErrInvalid
					}
					u.Exceptions[j] = c.Action
				}
				if c.Action == "waive" {
					u.Release = ""
					u.advance()
				} else if u.Deferred() {
					u.Exception = "defer"
				}
				u.Reason = c.Reason
			case "request":
				if !u.Pending() || p.Abandoned || c.Version != u.Version || u.Stage == "running" || ((u.Stage == "pending" || u.Stage == "approved") && strings.TrimSpace(c.Reason) == "") {
					return ErrInvalid
				}
				if i == 0 {
					release.Target = u.Target
				} else if !release.Target.same(u.Target) {
					return ErrInvalid
				}
				if u.Release != "" && u.Release != c.Release {
					u.Step = 0
					u.advance()
					if !u.Pending() {
						return ErrInvalid
					}
				}
				u.Release = c.Release
				u.Stage = "pending"
				u.Next = "authorize"
			case "rollback", "reverted", "unknown":
				if u.Stage == "superseded" {
					return ErrInvalid
				}
				if c.Evidence == "" || c.Reason == "" || c.Next == "" || len(u.Target.Sequence()) == 0 {
					return ErrInvalid
				}
				if c.Release != "" && c.Release != u.Release {
					return ErrInvalid
				}
				u.Stage = c.Action
				u.Step = 0
				u.Exceptions = nil
				u.Exception = ""
				u.Next = c.Next
				u.Reason = c.Reason
				u.Evidence = c.Evidence
				u.Release = ""
			default:
				return ErrInvalid
			}
			u.Since = now
			p.Units[c.Product] = u
		}
		b.Plans[id] = p
	}
	if c.Action == "request" {
		b.Releases[c.Release] = release
	}
	return nil
}
