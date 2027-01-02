package knowledge

import (
	"encoding/json"
	"strings"

	"github.com/zxy920319/WuMode-Hub/internal/core/canonical"
)

// A guide annotates a publication. It cannot grant permissions or replace
// the original document. Unstructured text remains an explicit review item.
type Guide struct {
	Objective *Objective     `json:"objective,omitempty"`
	Mission   string         `json:"mission,omitempty"`
	Audience  string         `json:"audience,omitempty"`
	Rules     []GuidanceRule `json:"rules,omitempty"`
}

type GuidanceRule struct {
	Overridable    bool   `json:"overridable,omitempty"`
	OverrideReason string `json:"override_reason,omitempty"`
	Decision       string `json:"decision"`
	Value          string `json:"value"`
	Scope          string `json:"scope"`
	Exception      string `json:"exception,omitempty"`
}

type GuideSource struct {
	Body             string   `json:"body,omitempty"`
	Spaces           []string `json:"spaces,omitempty"`
	Fixed            bool     `json:"fixed,omitempty"`
	OwnerPublished   bool     `json:"-"`
	PendingObjective bool     `json:"pending_objective,omitempty"`
	Kind             string   `json:"kind"`
	Project          string   `json:"source_project"`
	Document         string   `json:"document_id"`
	Revision         int64    `json:"revision"`
	Adoption         int64    `json:"adoption,omitempty"`
	Digest           string   `json:"sha256"`
	Format           string   `json:"format"`
	Guide            *Guide   `json:"guide,omitempty"`
}

type GuideConflict struct {
	Decision string `json:"decision"`
	Scope    string `json:"scope"`
	Sources  []int  `json:"sources"`
}

// A local exception narrows a default only at the given scope. It cannot
// remove another source's conflict or change a server permission.
type RuleOverride struct {
	Decision string `json:"decision"`
	Scope    string `json:"scope"`
	Reason   string `json:"reason"`
	Default  int    `json:"default_source"`
	Local    int    `json:"local_source"`
}

type Constraint struct {
	Ticket     string   `json:"ticket_id"`
	Revision   int64    `json:"task_version"`
	Acceptance []string `json:"acceptance_ids"`
}

type Foundations struct {
	Constraints       []Constraint     `json:"constraints,omitempty"`
	Overrides         []RuleOverride   `json:"overrides,omitempty"`
	WorkspaceDefaults string           `json:"workspace_defaults,omitempty"`
	Repository        string           `json:"repository_rules,omitempty"`
	Shared            *SharedReference `json:"shared_charter,omitempty"`
	Ticket            *TicketObjective `json:"ticket,omitempty"`
	Version           int              `json:"version"`
	Project           string           `json:"project_id"`
	Description       string           `json:"description,omitempty"`
	ProjectRevision   int64            `json:"project_revision"`
	Status            string           `json:"status"`
	Sources           []GuideSource    `json:"sources"`
	Conflicts         []GuideConflict  `json:"conflicts"`
	Review            []int            `json:"review"`
}

// Memory authority is an immutable reference. It is not a Hub publication,
// a personal preference, or an instruction to copy Markdown into a project.
type SharedReference struct {
	Version  string `json:"version,omitempty"`
	Snapshot string `json:"snapshot,omitempty"`
	Status   string `json:"status"`
	Document string `json:"document_id,omitempty"`
	Commit   string `json:"commit,omitempty"`
}

func parseGuide(body string) (*Guide, string) {
	const marker = "```wumode-foundations"
	var lines []string
	var inside, found bool
	var otherFence string
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if otherFence != "" {
			if len(trimmed) >= len(otherFence) && strings.Trim(trimmed, otherFence[:1]) == "" {
				otherFence = ""
			}
			continue
		}
		switch {
		case !inside && line != marker && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")):
			otherFence = trimmed[:len(trimmed)-len(strings.TrimLeft(trimmed, trimmed[:1]))]
		case line == marker:
			if found {
				return nil, "invalid"
			}
			found, inside = true, true
		case inside && line == "```":
			inside = false
		case inside:
			lines = append(lines, line)
		}
	}
	if !found {
		return nil, "plain_text"
	}
	raw := strings.Join(lines, "\n")
	if inside || len(raw) > 8192 {
		return nil, "invalid"
	}
	// Reject duplicate keys (including case aliases) instead of silently
	// letting the last declaration win.
	doc, err := canonical.Parse([]byte(raw))
	if err != nil || !lowerKeys(doc) {
		return nil, "invalid"
	}
	var g Guide
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&g) != nil || len(g.Rules) > 24 ||
		(strings.TrimSpace(g.Mission+g.Audience) == "" && len(g.Rules) == 0 && g.Objective == nil) || (g.Objective != nil && !g.Objective.valid()) {
		return nil, "invalid"
	}
	for _, r := range g.Rules {
		if r.Decision == "mission" || r.Decision == "audience" || strings.TrimSpace(r.Value) == "" || !guideKey(r.Decision) || !guideKey(r.Scope) {
			return nil, "invalid"
		}
	}
	return &g, "structured"
}

func lowerKeys(value any) bool {
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			if !guideKey(key) || !lowerKeys(child) {
				return false
			}
		}
	case []any:
		for _, child := range v {
			if !lowerKeys(child) {
				return false
			}
		}
	}
	return true
}

func guideKey(key string) bool {
	if key == "" || len(key) > 64 {
		return false
	}
	for _, r := range key {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

func (f *Foundations) Add(source GuideSource, body string) {
	// A Spec may be explicitly requested, pinned and followed simultaneously.
	// Preserve distinct revisions and their conflicts, never match by title.
	if source.Document != "" {
		for i := range f.Sources {
			old := &f.Sources[i]
			if old.Project == source.Project && old.Document == source.Document && old.Revision == source.Revision {
				old.Spaces = append(old.Spaces, source.Spaces...)
				old.Fixed = old.Fixed || source.Fixed
				return
			}
		}
	}
	source.Guide, source.Format = parseGuide(body)
	if source.Guide != nil && source.Guide.Objective != nil && (source.Kind != "instruction" || !source.OwnerPublished) {
		source.Guide.Objective = nil
		source.PendingObjective = true
	}
	f.Sources = append(f.Sources, source)
}

// Only explicit, overlapping declarations can establish a conflict.
// Keep both sides, including exceptions, for the caller to resolve.
func (f *Foundations) Resolve() {
	f.Conflicts = []GuideConflict{}
	f.Overrides = nil
	f.Review = []int{}
	f.Status = "available"
	if len(f.Sources) == 0 && strings.TrimSpace(f.Description) == "" {
		switch {
		case f.Shared == nil || f.Shared.Status == "unconfigured":
			f.Status = "unconfigured"
		case f.Shared.Status != "verified":
			f.Status = "incomplete"
		}
	}
	type origin struct {
		rule  GuidanceRule
		index int
	}
	seen := map[string][]origin{}
	for i, s := range f.Sources {
		if s.Guide == nil {
			f.Review = append(f.Review, i)
			if s.Format == "invalid" {
				f.Status = "incomplete"
			}
			continue
		}
		if s.PendingObjective {
			f.Review = append(f.Review, i)
			f.Status = "incomplete"
		}
		rules := append([]GuidanceRule(nil), s.Guide.Rules...)
		if s.Guide.Mission != "" {
			rules = append(rules, GuidanceRule{Decision: "mission", Scope: "project", Value: s.Guide.Mission})
		}
		if s.Guide.Audience != "" {
			rules = append(rules, GuidanceRule{Decision: "audience", Scope: "project", Value: s.Guide.Audience})
		}
		for _, r := range rules {
			for _, prev := range seen[r.Decision] {
				p := prev.rule
				if p.Scope != r.Scope && p.Scope != "project" && r.Scope != "project" {
					continue
				}
				if p.Value == r.Value && p.Exception == r.Exception {
					continue
				}
				scope := r.Scope
				if scope == "project" {
					scope = p.Scope
				}
				if f.allowOverride(prev.index, i, p, r) || f.allowOverride(i, prev.index, r, p) {
					continue
				}
				f.Conflicts = append(f.Conflicts, GuideConflict{r.Decision, scope, []int{prev.index, i}})
			}
			seen[r.Decision] = append(seen[r.Decision], origin{r, i})
		}
	}
	if len(f.Conflicts) > 0 {
		f.Status = "conflict"
	}
}

func (f *Foundations) allowOverride(base, local int, def, rule GuidanceRule) bool {
	b, s := f.Sources[base], f.Sources[local]
	if !def.Overridable || !b.OwnerPublished || !s.OwnerPublished || s.Project != f.Project || s.Kind != "instruction" || strings.TrimSpace(rule.OverrideReason) == "" {
		return false
	}
	// Two Space declarations are peers. A project may specialize a shared
	// default, or narrow its own project-wide rule for one component.
	shared := len(b.Spaces) > 0 || b.Kind == "charter.inherited"
	narrower := def.Scope == "project" && rule.Scope != "project"
	if !(shared && (def.Scope == rule.Scope || narrower) || b.Kind == "instruction" && narrower) {
		return false
	}
	f.Overrides = append(f.Overrides, RuleOverride{rule.Decision, rule.Scope, rule.OverrideReason, base, local})
	return true
}
