package main

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// A sign is a value within a goal revision. Matching the entire value keeps
// the same label with a changed target from accepting an old observation.
type wishSign struct {
	Change, Baseline, Target, Window, Source, Guard string
}
type wishEvidence struct {
	Sign                                                wishSign
	Kind, Reference, Version, Observation, Sample, Gaps string
	Assessment, AIReference                             string
	Handoff                                             *wishHandoff
	Drift                                               *wishDrift
}
type wishHandoff struct {
	Purpose, Decision, Verified, Next string
	Repeats                           *int
	Repeated                          string
}
type wishDrift struct{ Change, Cost, Simpler string }

func wishFilled(fields ...string) bool {
	for _, v := range fields {
		if strings.TrimSpace(v) == "" {
			return false
		}
	}
	return true
}

func validSigns(signs []wishSign) bool {
	seen := map[string]bool{}
	for _, s := range signs {
		k := strings.TrimSpace(s.Change)
		if seen[k] || !wishFilled(s.Change, s.Target, s.Window, s.Source) {
			return false
		}
		seen[k] = true
	}
	return true
}

func checkWishOutcome(ctx context.Context, tx pgx.Tx, ws, owner uuid.UUID, c wishCommand, rev int64) error {
	if c.Action == "decide" {
		if !slices.Contains([]string{"continue", "adjust", "realized", "release"}, c.Decision) || !wishFilled(c.Reason) {
			return errWishInput
		}
		return nil
	}
	e := c.Evidence
	if e == nil || !slices.Contains([]string{"task", "delivery", "experience"}, e.Kind) || !wishFilled(e.Reference, e.Version, e.Observation, e.Sample, e.Gaps) {
		return errWishInput
	}
	if !slices.Contains([]string{"unknown", "partial", "met", "unmet"}, e.Assessment) {
		return errWishInput
	}
	// Task and delivery facts cannot establish benefit. AI assessments are
	// attributed imports. They never become owner decisions.
	if e.Kind != "experience" && (e.Assessment != "unknown" || e.Handoff != nil) {
		return errWishInput
	}
	if e.Assessment != "unknown" && !wishFilled(e.AIReference) {
		return errWishInput
	}
	if h := e.Handoff; h != nil {
		if !wishFilled(h.Purpose, h.Decision, h.Verified, h.Next) {
			return errWishInput
		}
		if h.Repeats == nil && (e.Assessment == "met" || h.Repeated != "") {
			return errWishInput
		}
		if h.Repeats != nil && (*h.Repeats < 0 || (*h.Repeats > 0 && (!wishFilled(h.Repeated) || e.Assessment == "met")) || (*h.Repeats == 0 && h.Repeated != "")) {
			return errWishInput
		}
	}
	if d := e.Drift; d != nil && !wishFilled(d.Change, d.Cost, d.Simpler) {
		return errWishInput
	}
	var signs []wishSign
	if err := tx.QueryRow(ctx, `SELECT payload->'Goal'->'Signs' FROM wish_events WHERE workspace_id=$1 AND owner_id=$2 AND wish_id=$3 AND revision=$4 AND kind IN ('create','revise')`, ws, owner, c.ID, rev).Scan(&signs); err != nil {
		return err
	}
	if !slices.Contains(signs, e.Sign) {
		return errWishInput
	}
	return nil
}
