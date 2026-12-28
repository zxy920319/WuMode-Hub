package main

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"net/http"
)

type vaultOrder struct {
	ID, Device, Project, Task   uuid.UUID
	Agent, Action, File, Prompt string
}

func (s *ownerServer) vaultDispatch(w http.ResponseWriter, r *http.Request, owner uuid.UUID) {
	var v vaultOrder
	if !readBody(w, r, &v) || v.ID == uuid.Nil || v.Action != "read" || v.Agent != "codex" || !db.ValidVaultRead(v.File, v.Prompt) {
		w.WriteHeader(400)
		return
	}
	// A retry can only reuse the original immutable request. The device row
	// serializes dispatch with heartbeat, revocation and event ingestion.
	ctx, ws := r.Context(), s.store.Workspace
	tx, err := s.store.Pool.Begin(ctx)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer tx.Rollback(ctx)
	var ready bool
	err = tx.QueryRow(ctx, `SELECT COALESCE(codex AND project_id=$4 AND seen>now()-interval '15 seconds' AND NOT revoked,false)
 FROM vault_pairs WHERE workspace_id=$1 AND owner_id=$2 AND device=$3 FOR UPDATE`, ws, owner, v.Device, v.Project).Scan(&ready)
	if err != nil || !ready {
		w.WriteHeader(409)
		return
	}
	_, err = tx.Exec(ctx, `UPDATE vault_runs SET state='expired' WHERE workspace_id=$1 AND device=$2 AND state IN ('queued','requested') AND expires<=now()`, ws, v.Device)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	tag, err := tx.Exec(ctx, `INSERT INTO vault_runs(workspace_id,id,device,project_id,task,actor,file,prompt)
 SELECT w.workspace_id,$2,$3,w.project_id,w.id,$6,$7,$8 FROM ticket_work w JOIN projects p ON (p.workspace_id,p.id)=(w.workspace_id,w.project_id)
 WHERE w.workspace_id=$1 AND w.project_id=$4 AND w.id=$5 AND NOT p.archived AND w.state IN ('todo','in_progress')
 ON CONFLICT(workspace_id,id) DO UPDATE SET id=excluded.id WHERE
 (vault_runs.device,vault_runs.project_id,vault_runs.task,vault_runs.actor,vault_runs.file,vault_runs.prompt)=(excluded.device,excluded.project_id,excluded.task,excluded.actor,excluded.file,excluded.prompt)`, ws, v.ID, v.Device, v.Project, v.Task, owner, v.File, v.Prompt)
	if err != nil || tag.RowsAffected() != 1 {
		w.WriteHeader(409)
		return
	}
	if tx.Commit(ctx) != nil {
		w.WriteHeader(503)
		return
	}
	vaultJSON(w, map[string]any{"id": v.ID})
}
func vaultNext(ctx context.Context, tx pgx.Tx, ws, device uuid.UUID, reply map[string]any) error {
	var request map[string]any
	err := tx.QueryRow(ctx, `SELECT jsonb_build_object('id',r.id,'device',r.device,'project',r.project_id,'task',r.task,'actor',r.actor,
 'agent','codex','action','read','file',r.file,'prompt',r.prompt,'expires',floor(extract(epoch from r.expires))::bigint)
 || CASE WHEN r.agent_session IS NULL THEN '{}'::jsonb ELSE jsonb_build_object('session',r.agent_session) END
 FROM vault_runs r JOIN vault_pairs d USING(workspace_id,device,project_id)
 JOIN projects p ON p.workspace_id=r.workspace_id AND p.id=r.project_id
 JOIN ticket_work t ON (t.workspace_id,t.project_id,t.id)=(r.workspace_id,r.project_id,r.task)
 WHERE r.workspace_id=$1 AND r.device=$2 AND d.codex AND NOT p.archived AND t.state IN ('todo','in_progress')
 AND r.state='queued' AND r.control IS NULL AND r.expires>now()+interval '1 second' FOR UPDATE OF r`, ws, device).Scan(&request)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE vault_runs SET offered=true WHERE workspace_id=$1 AND id=$2`, ws, request["id"])
		reply["request"] = request
	}
	return err
}
