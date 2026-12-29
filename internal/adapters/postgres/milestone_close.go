package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"strings"
)

// All writes are in the complete command's transaction, after validating
// the full immutable result set. A later group failure rolls back the leaves.
func (q *Queries) finalizeScope(ctx context.Context, c Command, p MilestoneProgress, v GoalReview, outer map[int64]Publication) error {
	a := RemoteContextParams{WorkspaceID: c.WorkspaceID, ProjectID: c.ProjectID, ID: p.ID}
	if !p.Ready || len(p.DeliveryGaps) > 0 || p.Manifest != v.Manifest {
		return pgx.ErrNoRows
	}
	if err := q.checkRuntime(ctx, a, v); err != nil {
		return err
	}
	for _, x := range p.Items {
		if x.State == "done" {
			continue
		}
		child := a
		child.ID = x.Ticket
		if x.Type == "milestone" {
			inner, err := q.MilestoneProgress(ctx, child)
			if err != nil {
				return err
			}
			if inner.Review == nil || inner.Review.Status != "validated" || x.InnerManifest != inner.Manifest {
				return DeliveryGap("inner milestone changed: " + x.Key)
			}
			review := *inner.Review
			review.Status = "achieved"
			if err = q.finalizeScope(ctx, c, inner, review, outer); err != nil {
				return err
			}
			continue
		}
		r := x.Result
		if r == nil || r.Milestone != p.ID || r.Version != x.Version || r.Ticket != x.Ticket {
			return pgx.ErrNoRows
		}
		if err := q.CheckDelivery(ctx, a.WorkspaceID, a.ProjectID, x.Ticket, x.Type == "code", false); err != nil {
			return err
		}
		payload := map[string]any{"summary": r.Summary, "evidence": r.Evidence, "snapshot_id": r.Snapshot, "milestone_id": p.ID, "manifest": p.Manifest, "implementation_id": r.ID}
		if x.Type == "code" {
			local := p.Deliveries[r.Repository]
			final := outer[r.Repository]
			if x.Integration == nil || local.Contributions[x.Key] != x.Integration.After || final.Result == "" || final.PR <= 0 || final.Repo.TargetBranch != "main" {
				return DeliveryGap("missing main proof: " + x.Key)
			}
			raw, _ := json.Marshal([]remote.Merge{{PR: final.PR, Head: final.Head, Result: final.Result, Contribution: r.Summary}})
			binding, err := q.CurrentBinding(ctx, a.WorkspaceID, a.ProjectID)
			if err != nil {
				return err
			}
			proof := &VerifiedDelivery{Repository: r.Repository, BindingRevision: binding.Revision, Branch: final.Repo.Branch, Target: "main", Merges: raw, Snapshot: r.Snapshot.String(), Result: final.Result}
			payload["git"], payload["result_commit"] = proof, final.Result
			if err = q.RecordMain(ctx, c, x.Ticket, proof); err != nil {
				return err
			}
		}
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		var result uuid.UUID
		err = q.db.QueryRow(ctx, `WITH closed AS (
   UPDATE ticket_work t SET state='done',row_version=row_version+1
   WHERE (workspace_id,project_id,id,row_version)=($1,$2,$3,$4) AND state='in_progress' AND session_id IS NULL
   AND EXISTS(SELECT FROM executions e WHERE (e.workspace_id,e.project_id,e.ticket_id,e.id,e.assignment_epoch)=(t.workspace_id,t.project_id,t.id,$5,t.assignment_epoch) AND e.state='completed')
   RETURNING id)
   INSERT INTO execution_results(workspace_id,project_id,id,execution_id,payload)
   SELECT $1,$2,gen_random_uuid(),$5,$6 FROM closed RETURNING id`, a.WorkspaceID, a.ProjectID, x.Ticket, r.Version, r.Execution, data).Scan(&result)
		if err != nil {
			return err
		}
	}
	for _, id := range append(p.Groups, p.ID) {
		group := a
		group.ID = id
		current, err := q.LiveContext(ctx, group)
		if err != nil {
			return err
		}
		if current.State == "done" && id != p.ID {
			continue
		}
		var req Requirements
		if json.Unmarshal([]byte(current.CanonicalJson), &req) != nil {
			return ErrInvalidCommand
		}
		evidence := v.Evidence
		if id != p.ID {
			evidence = v.Groups[id.String()]
			if req.Ready == nil || !*req.Ready || req.Ticket.Type != "general" {
				return DeliveryGap("independent group requires separate acceptance: " + id.String())
			}
			if err = q.CheckOutcome(ctx, group, req, *c.SessionID, current.SnapshotID, evidence); err != nil {
				return err
			}
			if err = q.CheckDelivery(ctx, a.WorkspaceID, a.ProjectID, id, false, false); err != nil {
				return err
			}
		} else if req.Ticket.Gate == "merged" && len(outer) == 0 {
			return DeliveryGap("converted code milestone requires main proof")
		}
		if strings.TrimSpace(v.Summary) == "" {
			return ErrInvalidCommand
		}
		if err = q.closeGroup(ctx, group, current, *c.SessionID, v.Summary, evidence, nil, false, id == p.ID); err != nil {
			return err
		}
	}
	return q.saveReview(ctx, c, p, v, true)
}
