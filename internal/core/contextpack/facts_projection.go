package contextpack

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// ApplyFacts projects exactly the same ticket-scoped facts for CLI and owner.
// The reader has already authenticated the envelope and pinned the project.
func ApplyFacts(in *Input, f Facts) error {
	b := &in.Basis
	if f.Schema != FactsSchema || f.Revision == "" || f.TicketID != b.TicketID || f.SnapshotID != b.SnapshotID || f.RowVersion != b.RowVersion || f.State != b.State {
		return Fail("source_changed")
	}
	if f.Execution == "" || f.Next == "" || f.Availability == nil || f.Acceptance == nil || f.Records == nil {
		return Fail("required_unavailable")
	}
	b.FactsRevision = f.Revision
	in.Missing = slices.DeleteFunc(in.Missing, func(g Gap) bool { return g.Kind == "facts" && g.Reason == "not_loaded" })
	if f.Stop == "owner_stop" || f.Stop == "cancelled" {
		in.Stopped = true
	}
	var unknown []string
	for _, k := range []string{"merge", "delivery", "deployment", "acceptance", "checks", "runtime"} {
		if f.Availability[k] != "recorded" {
			unknown = append(unknown, k)
		}
	}
	text := fmt.Sprintf("execution=%s base=%s stop=%s next=%s", f.Execution, f.Base, f.Stop, f.Next)
	if len(unknown) > 0 {
		text += " unknown=" + strings.Join(unknown, ",")
	}
	in.Blocks = append(in.Blocks, Block{ID: "facts/state", Kind: "execution", Authority: "verified", Required: true, Text: text, Refs: []SourceRef{{Source: "hub", ObjectID: f.TicketID, Version: f.Revision, Locator: "facts/state"}}})
	if f.State == "blocked" && (f.Block == nil || f.Block.Historical || f.Block.Omitted) {
		in.Missing = append(in.Missing, Gap{"block", "required_unavailable"})
	}
	records := slices.Clone(f.Records)
	for _, r := range []*Fact{f.Block, f.Progress} {
		if r != nil {
			records = append(records, *r)
		}
	}
	criteria := slices.Sorted(maps.Keys(f.Acceptance))
	for _, r := range records {
		if r.ID == "" || r.Version == "" || r.Kind == "" || r.Source == "" || r.Outcome == "" {
			return Fail("required_unavailable")
		}
		authority := "reported"
		if r.Source == "provider_verified" || r.Source == "owner_confirmation" || r.Source == "runtime_observation" {
			authority = "verified"
		}
		id := "facts/" + r.Kind + "/" + r.ID
		if r.Kind == "progress" || r.Kind == "block" {
			id = "facts/" + r.Kind
		}
		if r.Criterion != "" {
			id += "/" + r.Criterion
		}
		message := r.Kind + " " + r.Source + " " + r.Outcome
		if r.PR > 0 {
			message += fmt.Sprintf(" PR #%d", r.PR)
		}
		if r.Kind == "merge" {
			message += " " + r.Version
		}
		for _, ac := range criteria {
			if f.Acceptance[ac] == r.ID && (r.Criterion == "" || r.Criterion == ac) {
				message += " " + ac
			}
		}
		if r.Supersedes != "" {
			message += " supersedes=" + r.Supersedes
		}
		if r.Omitted {
			message += " [omitted]"
		} else if r.Summary != "" {
			message += " " + r.Summary
		}
		required := r.Kind == "block" || r.Outcome == "fail" || r.Outcome == "failed"
		if r.Kind == "requirement_link" {
			required = true
			authority = "verified"
			message += " related_ticket=" + r.RelatedTicket
		}
		state := "current"
		if r.Historical {
			authority = "background"
			state = "historical"
			required = false
			message = "historical " + message
		}
		in.Blocks = append(in.Blocks, Block{ID: id, Kind: r.Kind, Authority: authority, Required: required, Text: message, State: state, Refs: []SourceRef{{Source: "hub", ObjectID: r.ID, Version: r.Version, Locator: id}}})
	}
	return nil
}
