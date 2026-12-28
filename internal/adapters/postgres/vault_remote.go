package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// VaultRunStatusSQL is a read projection only. A deadline limits delivery,
// it cannot establish that a local process exited.
const VaultRunStatusSQL = `CASE WHEN r.state IN ('queued','requested') AND r.expires<=now() THEN 'expired' ELSE r.state END AS state,
 r.state AS recorded_state,r.offered,
 coalesce((SELECT disposition='ambiguous' FROM vault_events ev WHERE ev.workspace_id=r.workspace_id AND ev.execution=r.id AND disposition IN ('ambiguous','applied') ORDER BY seq DESC LIMIT 1),false) AS order_uncertain,
 CASE
 WHEN r.state IN ('queued','expired') AND NOT r.offered AND r.expires<=now() THEN 'expired_unsent'
 WHEN r.offered AND (r.state='queued' OR (r.state='expired' AND NOT EXISTS(SELECT 1 FROM vault_events ev WHERE ev.workspace_id=r.workspace_id AND ev.execution=r.id))) THEN 'unconfirmed'
 WHEN r.state='requested' AND r.expires<=now() THEN 'approval_expired'
 WHEN r.state NOT IN ('queued','finished','stopped','denied','failed','expired')
 AND (d.revoked OR d.seen IS NULL OR d.seen<=now()-interval '15 seconds') THEN 'observation_lost'
 ELSE NULL END AS observation`

// Take the pair lock before grant locks, matching device sync and revocation.
// This is called after authentication, before the in-transaction grant check.
func (q *Queries) LockVaultDispatch(ctx context.Context, workspace uuid.UUID, task json.RawMessage) error {
	var target struct{ Device uuid.UUID }
	if json.Unmarshal(task, &target) != nil || target.Device == uuid.Nil {
		return ErrInvalidCommand
	}
	_, err := q.db.Exec(ctx, "SELECT device FROM vault_pairs WHERE workspace_id=$1 AND device=$2 FOR UPDATE", workspace, target.Device)
	return err
}

// No tokens, pairing codes, prompts or file contents in agent results.
func (q *Queries) VaultStatus(ctx context.Context, w, p, s, grant, device, ticket, execution uuid.UUID, business bool) (json.RawMessage, error) {
	var result json.RawMessage
	err := q.db.QueryRow(ctx, `SELECT json_build_object(
'project_id',$2::uuid,'business_access',$4::boolean,
'devices',(SELECT json_agg(json_build_object('device',device,'online',coalesce(NOT revoked AND seen>now()-interval '15 seconds',false),'revoked',revoked,'codex',codex,
'availability',CASE WHEN revoked THEN 'disconnected' WHEN seen IS NULL THEN 'not_connected' WHEN seen<=now()-interval '15 seconds' THEN 'device_offline' WHEN project_id IS DISTINCT FROM $2 OR NOT codex THEN 'resource_unavailable' ELSE 'ready' END))
 FROM vault_pairs WHERE workspace_id=$1 AND ((NOT $4 AND project_id=$2) OR ($4 AND device=$5)) AND owner_id=a.id AND token_hash IS NOT NULL),
'requests',(SELECT json_agg(json_build_object('id',id,'device',device,'state',CASE WHEN state='pending' AND expires<=now() THEN 'expired' ELSE state END)) FROM vault_proposals WHERE workspace_id=$1 AND project_id=$2 AND session_id=$3),
'runs',(SELECT json_agg(log) FROM (SELECT r.id,r.device,r.task,r.project_id,r.created,d.revoked,coalesce(NOT d.revoked AND d.seen>now()-interval '15 seconds',false) AS online,`+VaultRunStatusSQL+`,r.control,r.expires,
(SELECT json_agg(json_build_object('state',state,'at',at,'sequence',device_sequence,'disposition',disposition) ORDER BY seq) FROM vault_events WHERE workspace_id=$1 AND execution=r.id) AS events
FROM vault_runs r JOIN vault_pairs d USING(workspace_id,device) WHERE r.workspace_id=$1 AND r.project_id=$2 AND (r.agent_session=$3 OR ($4 AND r.source_grant=$6 AND r.device=$5))
 AND ($7::uuid IS NULL OR r.task=$7) AND ($8::uuid IS NULL OR r.id=$8)
 ORDER BY r.created DESC LIMIT 50) log))
FROM actors a JOIN projects p ON p.workspace_id=a.workspace_id WHERE a.workspace_id=$1 AND a.role='owner' AND NOT a.disabled AND p.id=$2 AND NOT p.archived`, w, p, s, business, device, grant, nullableVaultID(ticket), nullableVaultID(execution)).Scan(&result)
	return result, err
}

func nullableVaultID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}

func (q *Queries) ManageVault(ctx context.Context, c Command, in remote.Request, grant, device uuid.UUID) (Reply, []Message, error) {
	var v struct {
		Device               uuid.UUID
		File, Prompt, Action string
	}
	dec := json.NewDecoder(bytes.NewReader(in.Task))
	dec.DisallowUnknownFields()
	if in.Object == uuid.Nil || len(in.Task) > 0 && dec.Decode(&v) != nil {
		return Reply{}, nil, ErrInvalidCommand
	}
	w, p, s, id := c.WorkspaceID, c.ProjectID, *c.SessionID, in.Object
	var owner uuid.UUID
	err := q.db.QueryRow(ctx, `SELECT a.id FROM actors a JOIN projects p ON p.workspace_id=a.workspace_id WHERE a.workspace_id=$1 AND p.id=$2 AND a.role='owner' AND NOT a.disabled AND NOT p.archived FOR SHARE`, w, p).Scan(&owner)
	if err != nil {
		return Reply{}, nil, err
	}
	business, err := q.HasBusinessAccess(ctx, w, device, c.ActorID, grant)
	if err != nil {
		return Reply{}, nil, err
	}
	var result uuid.UUID
	state := "control_requested"
	switch in.Kind {
	case "vault_pair":
		if business {
			return Reply{}, nil, VaultProblem("existing_registration")
		}
		if v.Device == uuid.Nil {
			return Reply{}, nil, ErrInvalidCommand
		}
		state = "pending"
		err = q.db.QueryRow(ctx, `INSERT INTO vault_proposals(workspace_id,project_id,session_id,id,device) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING RETURNING id`, w, p, s, id, v.Device).Scan(&result)
	case "vault_dispatch":
		if v.Action != "" && v.Action != "read" || in.Source != "" && in.Source != "read" {
			return Reply{}, nil, VaultProblem("unsupported_action")
		}
		if in.Ticket == uuid.Nil || v.Device == uuid.Nil {
			return Reply{}, nil, ErrInvalidCommand
		}
		if business && v.Device != device {
			return Reply{}, nil, VaultProblem("target_mismatch")
		}
		if !ValidVaultRead(v.File, v.Prompt) {
			return Reply{}, nil, VaultProblem("resource_unavailable")
		}
		state = "queued"
		var reason string
		err = q.db.QueryRow(ctx, `SELECT CASE WHEN revoked THEN 'disconnected'
          WHEN token_hash IS NULL OR seen IS NULL THEN 'not_connected'
          WHEN seen<=now()-interval '15 seconds' THEN 'device_offline'
          WHEN project_id IS DISTINCT FROM $2 OR NOT codex THEN 'resource_unavailable' ELSE '' END
          FROM vault_pairs WHERE workspace_id=$1 AND owner_id=$3 AND device=$4 AND ($5 OR project_id=$2) FOR UPDATE`, w, p, owner, v.Device, business).Scan(&reason)
		if errors.Is(err, pgx.ErrNoRows) {
			return Reply{}, nil, VaultProblem("not_connected")
		}
		if err != nil {
			return Reply{}, nil, err
		}
		if reason != "" {
			return Reply{}, nil, VaultProblem(reason)
		}
		_, err = q.db.Exec(ctx, `UPDATE vault_runs SET state='expired' WHERE workspace_id=$1 AND device=$2 AND state IN ('queued','requested') AND expires<=now()`, w, v.Device)
		if err != nil {
			return Reply{}, nil, err
		}
		err = q.db.QueryRow(ctx, `INSERT INTO vault_runs(workspace_id,project_id,agent_session,id,device,task,actor,file,prompt,source_grant)
 SELECT workspace_id,project_id,$3,$4,$5,id,$7,$8,$9,$10 FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id=$6 AND state IN ('todo','in_progress') ON CONFLICT DO NOTHING RETURNING id`, w, p, s, id, v.Device, in.Ticket, c.ActorID, v.File, v.Prompt, grant).Scan(&result)
	case "vault_control":
		if in.Source != "stop" && in.Source != "pause" && in.Source != "resume" || len(in.Task) > 0 {
			return Reply{}, nil, VaultProblem("unsupported_action")
		}
		err = q.db.QueryRow(ctx, `UPDATE vault_runs r SET control=CASE WHEN $5='stop' AND NOT offered AND r.state='queued' THEN NULL ELSE $5 END,state=CASE WHEN $5='stop' AND NOT offered AND r.state='queued' THEN 'stopped' ELSE r.state END
 FROM vault_pairs d WHERE r.workspace_id=$1 AND r.project_id=$2 AND (r.agent_session=$3 OR ($7 AND r.source_grant=$8 AND r.device=$9 AND r.actor=$10)) AND r.id=$4 AND d.owner_id=$6 AND (r.workspace_id,r.device,r.project_id)=(d.workspace_id,d.device,d.project_id) AND NOT d.revoked
 AND (control IS NULL OR $5='stop') AND (($5='stop' AND r.state NOT IN ('finished','stopped','denied','failed','expired')) OR ($5='pause' AND r.state='running') OR ($5='resume' AND r.state='paused')) RETURNING r.id`, w, p, s, id, in.Source, owner, business, grant, device, c.ActorID).Scan(&result)
	default:
		return Reply{}, nil, ErrInvalidCommand
	}
	if err != nil {
		return Reply{}, nil, err
	}
	body, err := json.Marshal(remote.Response{Session: s, State: state, Context: json.RawMessage(`{"id":"` + id.String() + `"}`)})
	return Reply{Status: 200, Body: body}, nil, err
}
