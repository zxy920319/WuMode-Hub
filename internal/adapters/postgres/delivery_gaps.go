package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5/pgtype"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/core/fulfillment"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// A preview is advisory. Only a completion receipt can prove the entire
// branch chain, and it cannot attest that a version is running.
type deliveryReview struct {
	Receipt  bool              `json:"matching_completion_receipt"`
	Ticket   uuid.UUID         `json:"ticket_id"`
	State    string            `json:"state"`
	Git      string            `json:"git"`
	Pending  bool              `json:"pending_delivery"`
	Missing  []string          `json:"missing"`
	Next     string            `json:"next"`
	Plan     fulfillment.Plan  `json:"plan"`
	Proof    *VerifiedDelivery `json:"verified,omitempty"`
	Observed map[int64]string  `json:"merged_to_target"`
}

func (r Requirements) goalGaps(e map[string]string) []string {
	d := r.Ticket.Definition
	if d.GoalSource == "" && strings.TrimSpace(d.Goal) == "" {
		return nil
	}
	var gaps []string
	if d.GoalSource != "" && (r.GoalReference == nil || !r.GoalReference.Applicable) {
		gaps = append(gaps, "goal_source")
	}
	if e["goal.status"] != "achieved" {
		gaps = append(gaps, "goal.status")
	}
	for _, k := range []string{"goal.result", "goal.evidence", "goal.gaps"} {
		if strings.TrimSpace(e[k]) == "" {
			gaps = append(gaps, k)
		}
	}
	return gaps
}

func (q *Queries) DeliveryGaps(ctx context.Context, a RemoteContextParams, sid, actor uuid.UUID, in remote.Request) (json.RawMessage, int64, error) {
	e, merges := in.Evidence, in.Merges
	row, err := q.resolveContext(ctx, a, false)
	// A read must never create a new snapshot when requirements have just changed.
	if err != nil && !(errors.Is(err, pgx.ErrNoRows) && row.CanonicalJson != "") {
		return nil, 0, err
	}
	var r Requirements
	if err = json.Unmarshal([]byte(row.CanonicalJson), &r); err != nil {
		return nil, 0, err
	}
	ledger, err := q.Fulfillment(ctx, a.WorkspaceID, a.ProjectID)
	if err != nil {
		return nil, 0, err
	}
	id := a.ID.String()
	plan, ok := ledger.Plans[id]
	pending, reason := plan.ReviewRelease(ledger.ProjectStage == InUse && r.Ticket.Type == "code")
	plan.ReleaseStatus = reason
	review := deliveryReview{Ticket: a.ID, State: row.State, Git: "not_required", Missing: []string{}, Plan: plan, Pending: pending, Observed: map[int64]string{}, Next: "check current context and evidence"}
	if in.Object != uuid.Nil && in.Execution != uuid.Nil && row.State == "done" {
		prior, lookup := q.findCommand(ctx, findCommandParams{WorkspaceID: a.WorkspaceID, ProjectID: a.ProjectID, ActorID: actor, SessionID: pgtype.UUID{Bytes: sid, Valid: true}, Operation: "POST " + remote.Prefix + "complete", RequestKey: in.Object})
		if lookup != nil && !errors.Is(lookup, pgx.ErrNoRows) {
			return nil, 0, lookup
		}
		if lookup == nil {
			in.Key, in.Object, in.Kind = in.Object, uuid.Nil, ""
			body, err := json.Marshal(in)
			if err != nil {
				return nil, 0, err
			}
			digest, err := requestDigest(body)
			if err != nil {
				return nil, 0, err
			}
			var receipt remote.Response
			review.Receipt = bytes.Equal(prior.RequestHash, digest[:]) && json.Unmarshal(prior.Response, &receipt) == nil && receipt.Execution != nil && *receipt.Execution == in.Execution && receipt.State == "done"
		}
	}
	if row.State != "done" {
		if row.SnapshotID == uuid.Nil {
			review.Missing = append(review.Missing, "refresh_context")
		}
		review.Missing = append(review.Missing, r.goalGaps(e)...)
		for _, ac := range r.Ticket.Definition.Acceptance {
			if !ac.Required {
				continue
			}
			if needsOwner(ac.Verification) || ac.Check != nil && needsOwner(ac.Check.Method) {
				review.Missing = append(review.Missing, ac.ID+":owner")
				continue
			}
			if strings.TrimSpace(e[ac.ID]) == "" {
				review.Missing = append(review.Missing, ac.ID)
				continue
			}
			if ac.Check != nil {
				if gap := ac.Check.gap(e[ac.ID], sid, row.SnapshotID, plan.Units[ac.Check.Product]); gap != "" {
					review.Missing = append(review.Missing, ac.ID+":"+gap)
				}
			}
		}
		if ok || r.Ticket.Type == "code" && ledger.ProjectStage != Developing {
			if gap := plan.CompletionGap(); gap != "" {
				review.Missing = append(review.Missing, gap)
			}
		}
	} else if review.Pending {
		review.Next = "check release inclusion and verify running version"
	} else {
		review.Next = "inspect recorded outcome"
	}
	if r.Ticket.Type == "code" {
		review.Git = "unknown"
		if plan.Verified && row.State == "done" {
			for i := len(ledger.History) - 1; i >= 0; i-- {
				event := ledger.History[i].Change
				if event.Action == "verified" && slices.Contains(event.Tickets, id) {
					var proof VerifiedDelivery
					if json.Unmarshal([]byte(event.Evidence), &proof) == nil && proof.Repository > 0 && proof.Result != "" {
						review.Proof = &proof
						review.Git = "verified_main"
					}
					break
				}
			}
		}
		if review.Proof == nil {
			target := r.Ticket.Target
			if target == "" {
				target = r.Inherited
			}
			rows, err := q.db.Query(ctx, `SELECT DISTINCT d.pr,d.sha FROM project_deliveries d
 JOIN active_repository_bindings b ON b.workspace_id=d.workspace_id AND b.project_id=d.project_id AND b.github_id=d.github_id AND b.revision=d.binding_revision
 WHERE d.workspace_id=$1 AND d.project_id=$2 AND d.status='merged' AND d.provider_updated IS NOT NULL AND d.merged_at IS NOT NULL
 AND d.data->>'Base'=$4 AND d.sha ~ '^[0-9a-f]{40}$'
 AND (SELECT count(DISTINCT b2.project_id) FROM active_repository_bindings b2 WHERE b2.workspace_id=d.workspace_id AND b2.github_id=d.github_id)=1
 AND (d.pr=ANY($5::bigint[]) OR EXISTS(SELECT FROM pull_ticket_links l WHERE (l.workspace_id,l.project_id,l.github_id,l.pr,l.target,l.binding_revision)=(d.workspace_id,d.project_id,d.github_id,d.pr,$4,d.binding_revision) AND l.ticket_id=$3))`, a.WorkspaceID, a.ProjectID, a.ID, target, plan.RequiredPRs)
			if err != nil {
				return nil, 0, err
			}
			for rows.Next() {
				var pr int64
				var sha string
				if err = rows.Scan(&pr, &sha); err != nil {
					rows.Close()
					return nil, 0, err
				}
				review.Observed[pr] = sha
			}
			if err = rows.Err(); err != nil {
				return nil, 0, err
			}
			if len(review.Observed) > 0 {
				review.Git = "observed_merge"
				review.Next = "verify every PR and contribution through main"
			}
			supplied := map[int64]bool{}
			for _, m := range merges {
				if m.Head != "" && m.Result != "" {
					supplied[m.PR] = true
				}
			}
			repo, err := q.templateRepository(ctx, a.WorkspaceID, a.ProjectID)
			if err != nil {
				return nil, 0, err
			}
			for name, u := range plan.Units {
				if u.Target.PublicPR != "" || u.Target.Repository != 0 && (repo == nil || repo.ID != u.Target.Repository) {
					if len(merges) == 0 || len(merges[len(merges)-1].Additional[name]) == 0 {
						review.Missing = append(review.Missing, "additional:"+name)
					}
				}
			}
			if len(supplied) == 0 {
				review.Missing = append(review.Missing, "merge_proof")
			}
			for _, pr := range plan.RequiredPRs {
				if !supplied[pr] {
					review.Missing = append(review.Missing, fmt.Sprintf("missing_pr:%d", pr))
				}
			}
		}
	}
	if pending && len(review.Missing) == 0 {
		review.Next = "await batch release and verify the included version"
		if reason == "confirm_target" {
			review.Next = "owner: confirm affected environment or record a version-specific exclusion"
		}
	}
	slices.Sort(review.Missing)
	data, err := json.Marshal(review)
	return data, ledger.Revision, err
}
