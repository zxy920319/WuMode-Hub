package postgres

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/core/fulfillment"
)

// CheckTarget is optional. Runtime checks refer to an existing Delivery unit.
type CheckTarget struct {
	Method      string `json:"method"`
	Environment string `json:"environment"`
	Version     string `json:"version"`
	Product     string `json:"product,omitempty"`
}

func needsOwner(method string) bool { return method == "human" || method == "mixed" }

func (c CheckTarget) valid() bool {
	if strings.TrimSpace(c.Environment) == "" || strings.TrimSpace(c.Version) == "" {
		return false
	}
	switch c.Method {
	case "runtime", "mixed":
		return strings.TrimSpace(c.Product) != ""
	case "automated":
		return c.Product == ""
	}
	return false
}

type checkReceipt struct {
	Method, Environment, Version, Result, Evidence string
	Session                                        uuid.UUID `json:"session_id"`
	Snapshot                                       uuid.UUID `json:"snapshot_id"`
}

func (c CheckTarget) gap(raw string, sid, snapshot uuid.UUID, unit fulfillment.Unit) string {
	var proof checkReceipt
	if !c.valid() || json.Unmarshal([]byte(raw), &proof) != nil {
		return "provide structured evidence for the planned check"
	}
	if proof.Session != sid || proof.Snapshot != snapshot {
		return "use the current session and snapshot"
	}
	if proof.Method != c.Method || proof.Environment != c.Environment || proof.Version != c.Version {
		return "check method, target environment and artifact version"
	}
	if strings.TrimSpace(proof.Evidence) == "" {
		return "missing observation"
	}
	if c.Product == "" {
		if proof.Result != "passed" {
			return "check has not passed"
		}
		return ""
	}
	if unit.Target.Environment != c.Environment || unit.Version != c.Version {
		return "delivery target or version mismatch"
	}
	if unit.Exception == "waive" && proof.Result == "waived" && unit.Stage == "exempt" {
		return ""
	}
	if proof.Result != "passed" || unit.Stage != "delivered" || unit.Exception != "" || unit.Evidence != proof.Evidence {
		return "require matching delivered evidence or an explicit exemption"
	}
	return ""
}

// CheckOutcome runs inside the completion transaction for leaf and group work.
// Identity comes from the authenticated session. Reports cannot grant approval.
func (q *Queries) CheckOutcome(ctx context.Context, a RemoteContextParams, r Requirements, sid, snapshot uuid.UUID, evidence map[string]string) error {
	if gaps := r.goalGaps(evidence); len(gaps) > 0 {
		return DeliveryGap("check " + strings.Join(gaps, ", "))
	}
	var units map[string]fulfillment.Unit
	for _, ac := range r.Ticket.Definition.Acceptance {
		raw, supplied := evidence[ac.ID]
		if !ac.Required && !supplied {
			continue
		}
		if needsOwner(ac.Verification) || ac.Check != nil && needsOwner(ac.Check.Method) {
			return DeliveryGap(ac.ID + ": owner confirmation required")
		}
		if ac.Check == nil {
			continue
		}
		if ac.Check.Product != "" && units == nil {
			ledger, err := q.Fulfillment(ctx, a.WorkspaceID, a.ProjectID)
			if err != nil {
				return err
			}
			units = ledger.Plans[a.ID.String()].Units
		}
		if reason := ac.Check.gap(raw, sid, snapshot, units[ac.Check.Product]); reason != "" {
			return DeliveryGap(ac.ID + ": " + reason)
		}
	}
	return nil
}
