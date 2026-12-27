package postgres

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// AcceptDevelopmentTransfer runs inside the existing authenticated start
// transaction. Any failure, including inserting the new execution, leaves
// the original paused dispatch and assignment untouched.
func (q *Queries) AcceptDevelopmentTransfer(ctx context.Context, t RemoteContextParams, sid, run uuid.UUID, in remote.Request, req Requirements) error {
	var report struct {
		Dispatch uuid.UUID `json:"dispatch"`
		Source   uuid.UUID `json:"transfer_from"`
		Base     string    `json:"base_commit"`
	}
	if in.Kind != "continue_active" || in.Execution == uuid.Nil || strings.TrimSpace(in.Summary) == "" || len(in.Summary) > 2048 ||
		json.Unmarshal(in.Workspace, &report) != nil || report.Dispatch == uuid.Nil || report.Source == uuid.Nil || in.Key == uuid.Nil {
		return ErrInvalidCommand
	}
	w, p, id := t.WorkspaceID, t.ProjectID, t.ID
	var source, device, lease, owner uuid.UUID
	err := q.db.QueryRow(ctx, `SELECT a.request_id,d.device_id,d.lease_id,o.id
 FROM assistant_dispatches a
 JOIN assistant_devices d ON (d.workspace_id,d.project_id,d.device_id)=(a.workspace_id,a.project_id,(a.transfer->>'device')::uuid)
 JOIN assistant_devices src ON (src.workspace_id,src.project_id,src.device_id)=(a.workspace_id,a.project_id,a.device_id)
 JOIN actors o ON o.workspace_id=a.workspace_id AND o.id=(a.transfer->>'owner')::uuid AND o.role='owner' AND NOT o.disabled
 JOIN ticket_work t ON (t.workspace_id,t.project_id,t.id)=(a.workspace_id,a.project_id,a.ticket_id)
 JOIN executions e ON (e.workspace_id,e.project_id,e.ticket_id,e.id,e.session_id,e.assignment_epoch)=(t.workspace_id,t.project_id,t.id,a.execution,t.session_id,t.assignment_epoch)
 JOIN collaboration_sessions dst ON (dst.workspace_id,dst.project_id,dst.id,dst.device_id)=(t.workspace_id,t.project_id,$4,d.transfer_client)
 WHERE (a.workspace_id,a.project_id,a.ticket_id,a.request_id,a.execution,a.snapshot_id)=($1,$2,$3,$5,$6,$7)
 AND t.state='in_progress' AND t.row_version=$8 AND t.session_id<>dst.id AND e.state='active' AND e.snapshot_id=$7
 AND a.state='claimed' AND a.token_budget=0 AND a.phase IN ('paused','retryable','needs_input') AND a.control='' AND a.device_id<>d.device_id
 AND a.transfer->>'version'=$8::bigint::text AND a.transfer->>'key'=$9::uuid::text AND a.transfer->>'id'=$10::uuid::text
 AND a.transfer->>'client'=dst.device_id::text AND a.transfer->>'lease'=d.lease_id::text
 AND e.workspace_report->>'base_commit'=$11 AND a.result->'checkpoint'->>'head'=$11
 AND (a.transfer->>'until')::timestamptz>clock_timestamp() AND d.expires_at>clock_timestamp() AND d.development
 AND d.revoked_at IS NULL AND src.revoked_at IS NULL AND dst.ended_at IS NULL
 AND a.agent=ANY(d.development_agents) AND (NOT a.delivery OR d.can_deliver)
 FOR UPDATE OF a,t,e FOR SHARE OF d,src,dst,o`,
		w, p, id, sid, report.Source, in.Execution, in.Snapshot, in.Version, in.Key, report.Dispatch, report.Base).Scan(&source, &device, &lease, &owner)
	if err != nil {
		return err
	}
	if err = q.handoffRun(ctx, t, sid, in, "handoff", sid, req.EffectiveTarget("")); err != nil {
		return err
	}
	if _, err = q.db.Exec(ctx, `UPDATE assistant_dispatches SET transfer=NULL,phase='transferred',state='reported',updated_at=clock_timestamp()
 WHERE request_id=$1`, source); err != nil {
		return err
	}
	tag, err := q.db.Exec(ctx, `INSERT INTO assistant_dispatches
 (workspace_id,project_id,ticket_id,request_id,device_id,lease_id,snapshot_id,ticket_version,requested_by,agent,delivery,state,phase,execution,updated_at,events)
 SELECT workspace_id,project_id,ticket_id,$2,$3,$4,snapshot_id,$5,$6,agent,delivery,'claimed','reserved',$7,clock_timestamp(),
 jsonb_build_array(jsonb_build_object('actor',$6::uuid,'action','received','text',device_id,'at',clock_timestamp()))
 FROM assistant_dispatches WHERE request_id=$1`, source, report.Dispatch, device, lease, in.Version, owner, run)
	if err == nil && tag.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	return err
}
