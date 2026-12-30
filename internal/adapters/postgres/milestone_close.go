package postgres

import (
	"context"
	"encoding/json"
	"fmt"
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
		closed := x.State == "done"
		if closed && x.Result == nil {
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
		if r == nil || r.Milestone != p.ID || (!closed && r.Version != x.Version || closed && r.Version+1 != x.Version) || r.Ticket != x.Ticket {
			return pgx.ErrNoRows
		}
		if err := q.checkChildDelivery(ctx, child, x.Integration, outer[r.Repository].PR); err != nil {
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
			if closed {
				proof.MilestoneResult = r.ID.String()
			}
			payload["git"], payload["result_commit"] = proof, final.Result
			if err = q.RecordMain(ctx, c, x.Ticket, proof); err != nil {
				return err
			}
		}
		if !closed {
			if err := q.finishChild(ctx, child, r, payload); err != nil {
				return err
			}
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

// CompleteMilestoneChild uses the immutable handoff already checked by the
// contributor. The coordinator cannot replace its tests, ACs or branch.
func (q *Queries) CompleteMilestoneChild(ctx context.Context, a RemoteContextParams, req Requirements, in remote.Request) error {
	if req.Milestone == nil || !req.Leaf || req.Ready == nil || !*req.Ready || in.Execution != uuid.Nil ||
		len(in.Task) != 0 || len(in.Merges) != 0 || len(in.Evidence) != 0 {
		return ErrInvalidCommand
	}
	view, err := q.MilestoneResults(ctx, a)
	if err != nil {
		return err
	}
	r := view.Current
	if r == nil || r.Milestone != req.Milestone.ID || r.Snapshot != in.Snapshot || r.Version != in.Version || r.Type != req.Ticket.Type {
		return pgx.ErrNoRows
	}
	if r.Type == "code" && view.Integration != nil {
		b, rev, err := q.MilestoneBaseline(ctx, a.WorkspaceID, a.ProjectID, r.Milestone)
		if err != nil {
			return err
		}
		binding, err := q.CurrentBinding(ctx, a.WorkspaceID, a.ProjectID)
		if err != nil {
			return err
		}
		if b.BindingRevision != binding.Revision || b.GitHubID != binding.Remote.ID || b.Repository != view.Integration.Repo || rev != view.Integration.Revision {
			return DeliveryGap("review integration binding and baseline")
		}
	}
	return q.completeHandoff(ctx, a, r, view.Integration)
}

func (q *Queries) completeHandoff(ctx context.Context, a RemoteContextParams, r *MilestoneResult, proof *IntegrationCheck) error {
	if err := q.checkChildDelivery(ctx, a, proof, 0); err != nil {
		return err
	}
	payload := map[string]any{"summary": r.Summary, "evidence": r.Evidence, "snapshot_id": r.Snapshot, "milestone_id": r.Milestone, "implementation_id": r.ID, "milestone_child": true}
	if r.Type == "code" {
		if proof == nil || proof.ResultID != r.ID || proof.Source != r.ResultCommit || proof.Repo.Branch != r.Target || proof.Repo.GitHubID != r.Repository {
			return DeliveryGap("verify milestone integration first")
		}
		payload["result_commit"], payload["integration"] = proof.After, proof
	}
	return q.finishChild(ctx, a, r, payload)
}

func (q *Queries) finishChild(ctx context.Context, a RemoteContextParams, r *MilestoneResult, payload map[string]any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	// Use the handoff ID for the completion so that a later main
	// receipt can be matched without mutating the local result.
	var result uuid.UUID
	return q.db.QueryRow(ctx, `WITH closed AS (
   UPDATE ticket_work t SET state='done',row_version=row_version+1
   WHERE (workspace_id,project_id,id,row_version)=($1,$2,$3,$4) AND state='in_progress' AND session_id IS NULL
   AND EXISTS(SELECT FROM executions e WHERE (e.workspace_id,e.project_id,e.ticket_id,e.id,e.assignment_epoch)=(t.workspace_id,t.project_id,t.id,$5,t.assignment_epoch) AND e.state='completed')
   RETURNING id)
   INSERT INTO execution_results(workspace_id,project_id,id,execution_id,payload)
   SELECT $1,$2,$7,$5,$6 FROM closed RETURNING id`, a.WorkspaceID, a.ProjectID, a.ID, r.Version, r.Execution, data, r.ID).Scan(&result)
}

// An explicitly named PR must have been checked either during internal
// integration or on the final path to main. An ordinary child has no list.
func (q *Queries) checkChildDelivery(ctx context.Context, a RemoteContextParams, integration *IntegrationCheck, finalPR int64) error {
	book, err := q.Fulfillment(ctx, a.WorkspaceID, a.ProjectID)
	if err != nil {
		return err
	}
	plan := book.Plans[a.ID.String()]
	if gap := plan.CompletionGap(); gap != "" {
		return DeliveryGap(gap)
	}
	for _, pr := range plan.RequiredPRs {
		if pr != finalPR && (integration == nil || integration.PR != pr) {
			return DeliveryGap(fmt.Sprintf("missing_pr:%d", pr))
		}
	}
	return nil
}
