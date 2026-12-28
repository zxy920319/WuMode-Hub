package main

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"net/http"
	"strings"
	"time"
)

type vaultEvent struct {
	Event, Execution, Task, Project uuid.UUID
	State                           string
	At                              int64
	Sequence                        int64 `json:"sequence,omitempty"`
}

// Legacy devices report whole seconds. A pending control can distinguish
// same-second pause/resume acknowledgements from unsolicited reversals.
func vaultDisposition(state, control string, at, sequence int64, e vaultEvent) string {
	switch state {
	case "finished", "stopped", "denied", "failed", "expired":
		return "terminal"
	}
	if sequence > 0 {
		if e.Sequence < sequence {
			return "late"
		}
		if e.Sequence == sequence {
			return "ambiguous"
		}
		return "applied"
	}
	if e.Sequence > 0 {
		return "applied"
	}
	if e.At < at {
		return "late"
	}
	if e.At == at && state != e.State {
		if state == "paused" && e.State == "running" && control != "resume" || state == "running" && e.State == "paused" && control != "pause" {
			return "ambiguous"
		}
		rank := map[string]int{"requested": 1, "once": 2, "timed": 2, "starting": 3, "running": 4, "paused": 4, "residual": 5}
		if rank[e.State] > 0 && rank[e.State] < rank[state] {
			return "late"
		}
	}
	return "applied"
}

func vaultReceive(ctx context.Context, tx pgx.Tx, ws, device uuid.UUID, batch []vaultEvent, reply map[string]any) error {
	ack := []uuid.UUID{}
	for _, e := range batch {
		if e.Sequence < 0 || e.Event == uuid.Nil || e.At < 1 || e.At > time.Now().Unix()+300 || !strings.Contains("|requested|denied|once|timed|expired|revoked|starting|running|paused|control_failed|residual|finished|failed|stopped|", "|"+e.State+"|") || strings.Contains(e.State, "|") {
			return pgx.ErrNoRows
		}
		var state, control string
		var at, sequence int64
		err := tx.QueryRow(ctx, `SELECT r.state,coalesce(r.control,''),coalesce(last_event.at,0),coalesce(last_event.device_sequence,0)
 FROM vault_runs r LEFT JOIN LATERAL (
 SELECT at,device_sequence FROM vault_events WHERE workspace_id=r.workspace_id AND execution=r.id AND disposition IN ('applied','legacy')
 ORDER BY seq DESC LIMIT 1) last_event ON true
 WHERE r.workspace_id=$1 AND r.device=$2 AND r.id=$3 AND r.task=$4 AND r.project_id=$5 FOR UPDATE OF r`, ws, device, e.Execution, e.Task, e.Project).Scan(&state, &control, &at, &sequence)
		if err != nil {
			return err
		}
		disposition := vaultDisposition(state, control, at, sequence, e)
		tag, err := tx.Exec(ctx, `INSERT INTO vault_events(workspace_id,event,execution,state,at,device_sequence,disposition)
 VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, ws, e.Event, e.Execution, e.State, e.At, e.Sequence, disposition)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var found bool
			err = tx.QueryRow(ctx, `SELECT true FROM vault_events e JOIN vault_runs r ON (r.workspace_id,r.id)=(e.workspace_id,e.execution)
 WHERE e.workspace_id=$1 AND e.event=$2 AND r.device=$3 AND r.id=$4 AND r.task=$5 AND r.project_id=$6 AND e.state=$7 AND e.at=$8 AND e.device_sequence=$9`, ws, e.Event, device, e.Execution, e.Task, e.Project, e.State, e.At, e.Sequence).Scan(&found)
			if err != nil {
				return err
			}
		} else if disposition == "applied" {
			_, err = tx.Exec(ctx, `UPDATE vault_runs SET state=$3,control=CASE WHEN
 ($3='paused' AND control='pause') OR ($3='running' AND control='resume') OR $3 IN ('finished','stopped','denied','failed','expired','control_failed','residual') THEN NULL ELSE control END
 WHERE workspace_id=$1 AND id=$2 AND state NOT IN ('finished','stopped','denied','failed','expired')`, ws, e.Execution, e.State)
			if err != nil {
				return err
			}
		}
		ack = append(ack, e.Event)
	}
	reply["ack"] = ack
	var id uuid.UUID
	var action string
	err := tx.QueryRow(ctx, `SELECT id,control FROM vault_runs r JOIN vault_pairs d USING(workspace_id,device,project_id) WHERE r.workspace_id=$1 AND r.device=$2 AND control IS NOT NULL AND state NOT IN ('finished','stopped','denied','failed','expired')`, ws, device).Scan(&id, &action)
	if err == nil {
		reply[action] = id
	} else if err != pgx.ErrNoRows {
		return err
	}
	return nil
}
func (s *ownerServer) vaultHistory(w http.ResponseWriter, r *http.Request, owner uuid.UUID) {
	ws, ctx, pool := s.store.Workspace, r.Context(), s.store.Pool
	if r.Method == "POST" {
		var in struct {
			ID     uuid.UUID
			Action string
		}
		if !readBody(w, r, &in) || (in.Action != "stop" && in.Action != "pause" && in.Action != "resume") {
			w.WriteHeader(400)
			return
		}
		tag, err := pool.Exec(ctx, `UPDATE vault_runs r SET control=CASE WHEN $4='stop' AND NOT offered AND r.state='queued' THEN NULL ELSE $4 END,state=CASE WHEN $4='stop' AND NOT offered AND r.state='queued' THEN 'stopped' ELSE r.state END FROM vault_pairs d WHERE r.workspace_id=$1 AND r.id=$2 AND d.owner_id=$3 AND (r.workspace_id,r.device)=(d.workspace_id,d.device) AND NOT d.revoked
 AND (control IS NULL OR $4='stop') AND (($4='stop' AND r.state NOT IN ('finished','stopped','denied','failed','expired')) OR ($4='pause' AND r.state='running') OR ($4='resume' AND r.state='paused'))`, ws, in.ID, owner, in.Action)
		if err != nil || tag.RowsAffected() != 1 {
			w.WriteHeader(409)
			return
		}
		vaultJSON(w, true)
		return
	}
	task, err := uuid.Parse(strings.TrimPrefix(r.URL.Path, boardPath+"/vault/history/"))
	if err != nil {
		w.WriteHeader(400)
		return
	}
	var out json.RawMessage
	err = pool.QueryRow(ctx, `SELECT coalesce(jsonb_agg(row_to_json(log) ORDER BY created DESC),'[]') FROM (
 SELECT r.id,r.device,r.project_id,r.actor,r.file,r.created,r.expires,`+db.VaultRunStatusSQL+`,r.control,d.revoked,
 (d.seen>now()-interval '15 seconds' AND NOT d.revoked) AS online,
 (SELECT jsonb_agg(jsonb_build_object('state',state,'at',at,'sequence',device_sequence,'disposition',disposition) ORDER BY seq) FROM vault_events WHERE workspace_id=r.workspace_id AND execution=r.id) AS events
 FROM vault_runs r JOIN vault_pairs d USING(workspace_id,device)
 WHERE r.workspace_id=$1 AND d.owner_id=$2 AND r.task=$3 ORDER BY r.created DESC LIMIT 20) log`, ws, owner, task).Scan(&out)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	vaultJSON(w, out)
}
