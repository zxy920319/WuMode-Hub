package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

// Only an acknowledged, parked checkout can be offered. Never infer that
// the source process exited from an expired lease or a quiet terminal.
type developmentCheckpoint struct {
	Branch string `json:"branch"`
	Head   string `json:"head"`
	Local  int    `json:"local"`
}

func (c developmentCheckpoint) valid(in assistantInput) bool {
	return (in.Phase == "paused" || in.Phase == "needs_input" || in.Phase == "retryable") &&
		in.Execution != uuid.Nil && c.Local >= 0 && repository.ValidBranch(c.Branch) &&
		strings.HasPrefix(c.Branch, "codex/") && shaPattern.MatchString(c.Head) && strings.Trim(c.Head, "0") != ""
}

// The signed-in owner selects a particular parked run and destination lease.
// The source remains in place until the target starts. Resuming, stopping or
// answering on the source immediately invalidates the pending transfer.
func (s *ownerServer) transferDevelopment(w http.ResponseWriter, r *http.Request, tx pgx.Tx, in assistantInput, owner uuid.UUID, finish func(any)) {
	ctx, ws, p, t := r.Context(), s.store.Workspace, in.ProjectID, in.TicketID
	if in.TokenBudget != nil || in.PermitProjectMerge || !in.ConfirmDevelopment || in.RequestID == uuid.Nil || in.Sequence < 1 || in.Execution == uuid.Nil || in.Dispatch == uuid.Nil || len(in.Reply) > 2048 {
		w.WriteHeader(400)
		return
	}
	changed := func() {
		w.WriteHeader(409)
		_ = json.NewEncoder(w).Encode(map[string]string{"reason": "transfer"})
	}
	current, err := db.New(tx).LiveContext(ctx, db.RemoteContextParams{WorkspaceID: ws, ProjectID: p, ID: t})
	if err != nil || current.SnapshotID != in.SnapshotID || current.RowVersion != in.TicketVersion || current.State != "in_progress" || !developmentReady(current.CanonicalJson) {
		changed()
		return
	}
	var client uuid.UUID
	err = tx.QueryRow(ctx, `SELECT transfer_client FROM assistant_devices d
 WHERE d.workspace_id=$1 AND d.project_id=$2 AND d.device_id=$3 AND d.lease_id=$4
 AND d.revoked_at IS NULL AND d.expires_at>clock_timestamp() AND d.development AND d.transfer_client IS NOT NULL
 AND $5=ANY(d.development_agents) AND (NOT $6::boolean OR d.can_deliver)
 AND EXISTS(SELECT FROM actors WHERE workspace_id=$1 AND id=$7 AND role='owner' AND NOT disabled)
 FOR SHARE`, ws, p, in.DeviceID, in.LeaseID, in.Agent, in.Delivery, owner).Scan(&client)
	if err != nil {
		changed()
		return
	}
	tag, err := tx.Exec(ctx, `UPDATE assistant_dispatches a SET
 transfer=jsonb_build_object('id',$8::uuid,'owner',$9::uuid,'device',$10::uuid,'lease',$11::uuid,'client',$12::uuid,
 'version',$13::bigint,'note',$14::text,'until',clock_timestamp()+interval '2 minutes'),
 events=events||jsonb_build_array(jsonb_build_object('actor',$9::uuid,'action','transfer','text',$10::uuid,'at',clock_timestamp()))
 FROM ticket_work t JOIN executions e ON (e.workspace_id,e.project_id,e.ticket_id,e.session_id,e.assignment_epoch)=(t.workspace_id,t.project_id,t.id,t.session_id,t.assignment_epoch)
 JOIN collaboration_sessions src ON (src.workspace_id,src.project_id,src.id)=(t.workspace_id,t.project_id,t.session_id)
 WHERE (a.workspace_id,a.project_id,a.ticket_id,a.request_id,a.execution,a.snapshot_id,a.seq)=($1,$2,$3,$4,$5,$6,$7)
 AND a.state='claimed' AND a.phase IN ('paused','retryable','needs_input') AND a.control='' AND a.device_id<>$10 AND a.agent=$15 AND a.delivery=$16
 AND a.context_binding IS NULL AND a.token_budget=0
 AND (a.transfer IS NULL OR (a.transfer->>'until')::timestamptz<=clock_timestamp())
 AND NOT EXISTS(SELECT FROM assistant_dispatches WHERE request_id=$8)
 AND (t.workspace_id,t.project_id,t.id,t.row_version,t.state)=($1,$2,$3,$13,'in_progress')
 AND (e.id,e.snapshot_id,e.state)=($5,$6,'active') AND src.device_id<>$12
 AND e.workspace_report->>'dispatch'=a.request_id::text
 AND e.workspace_report->>'base_commit'=a.result->'checkpoint'->>'head'
 AND e.workspace_report->>'branch'=a.result->'checkpoint'->>'branch'
 AND EXISTS(SELECT FROM assistant_devices srcdev WHERE (srcdev.workspace_id,srcdev.project_id,srcdev.device_id)=($1,$2,a.device_id) AND srcdev.revoked_at IS NULL)`,
		ws, p, t, in.Dispatch, in.Execution, in.SnapshotID, in.Sequence, in.RequestID, owner, in.DeviceID, in.LeaseID, client, in.TicketVersion, strings.TrimSpace(in.Reply), in.Agent, in.Delivery)
	if err != nil || tag.RowsAffected() != 1 {
		changed()
		return
	}
	finish(map[string]any{"requestId": in.RequestID, "state": "transferring"})
}

// The start key is issued to the selected authenticated lease only. It is
// never exposed in history or copied to the new workspace report.
func developmentTransferOffer(ctx context.Context, tx pgx.Tx, ws uuid.UUID, in assistantInput) (json.RawMessage, error) {
	var out json.RawMessage
	err := tx.QueryRow(ctx, `WITH pending AS (
 SELECT a.request_id FROM assistant_dispatches a JOIN assistant_devices d
 ON (d.workspace_id,d.project_id,d.device_id)=(a.workspace_id,a.project_id,$3::uuid)
 WHERE a.workspace_id=$1 AND a.project_id=$2 AND a.state='claimed' AND a.transfer IS NOT NULL AND a.context_binding IS NULL AND a.token_budget=0
 AND a.transfer->>'device'=$3::uuid::text AND a.transfer->>'lease'=$4::uuid::text
 AND a.transfer->>'client'=d.transfer_client::text AND a.agent=ANY(d.development_agents) AND (NOT a.delivery OR d.can_deliver)
 AND (a.transfer->>'until')::timestamptz>clock_timestamp() AND NOT a.transfer ? 'key'
 ORDER BY a.created_at LIMIT 1 FOR UPDATE OF a)
 UPDATE assistant_dispatches a SET transfer=transfer||jsonb_build_object('key',gen_random_uuid())
 FROM pending WHERE a.request_id=pending.request_id
 RETURNING jsonb_build_object('ticket',a.ticket_id,'request',transfer->>'id','snapshot',snapshot_id,'version',transfer->'version',
 'agent',agent,'delivery',delivery,'transfer',jsonb_build_object('from',a.request_id,'execution',execution,'key',transfer->>'key',
 'base',result->'checkpoint'->>'head','local',result->'checkpoint'->'local','note',transfer->>'note'))`, ws, in.ProjectID, in.DeviceID, in.LeaseID).Scan(&out)
	return out, err
}
