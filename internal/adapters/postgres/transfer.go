package postgres

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// TransferTickets runs inside ExecuteOnce. Neither project token is sent to
// the other project. Only a source grant can name the exact rows to export.
func (q *Queries) TransferTickets(ctx context.Context, c Command, in remote.Request, grant uuid.UUID) (Reply, []Message, error) {
	w, p, s := c.WorkspaceID, c.ProjectID, *c.SessionID
	fail := func(err error) (Reply, []Message, error) { return Reply{}, nil, err }
	if in.Object == uuid.Nil {
		return fail(ErrInvalidCommand)
	}
	var src, dst uuid.UUID
	versions := map[uuid.UUID]int64{}
	switch in.Kind {
	case "offer_tickets":
		src = p
		var err error
		dst, err = uuid.Parse(in.Source)
		if err != nil || dst == src || dst == uuid.Nil || json.Unmarshal(in.Task, &versions) != nil || len(versions) < 1 || len(versions) > 50 {
			return fail(ErrInvalidCommand)
		}
		for id, v := range versions {
			if id == uuid.Nil || v < 1 {
				return fail(ErrInvalidCommand)
			}
		}
		raw, _ := json.Marshal(versions)
		_, err = q.db.Exec(ctx, `INSERT INTO ticket_offers(workspace_id,id,source,destination,session_id,grant_id,versions) VALUES($1,$2,$3,$4,$5,$6,$7)`, w, in.Object, src, dst, s, grant, raw)
		if err != nil {
			return fail(err)
		}
	case "accept_tickets":
		dst = p
		// Recheck the originating authority, including revocation, after the handoff.
		err := q.db.QueryRow(ctx, `SELECT o.source,o.versions FROM ticket_offers o
 JOIN agent_grants g ON (g.workspace_id,g.project_id,g.id)=(o.workspace_id,o.source,o.grant_id)
 JOIN collaboration_sessions a ON (a.workspace_id,a.project_id,a.id)=(o.workspace_id,o.source,o.session_id)
 JOIN execution_devices d ON (d.workspace_id,d.id)=(a.workspace_id,a.device_id)
 JOIN actors u ON (u.workspace_id,u.id)=(a.workspace_id,a.actor_id)
 WHERE o.workspace_id=$1 AND o.id=$2 AND o.destination=$3 AND o.expires_at>clock_timestamp()
 AND g.revoked_at IS NULL AND g.expires_at>clock_timestamp() AND 'plan:write'=ANY(g.scopes)
 AND a.ended_at IS NULL AND d.revoked_at IS NULL AND NOT u.disabled FOR SHARE`, w, in.Object, dst).Scan(&src, &versions)
		if err != nil {
			return fail(err)
		}
		if err = q.moveTickets(ctx, w, src, dst, s, in.Object, versions); err != nil {
			return fail(err)
		}
	default:
		return fail(ErrInvalidCommand)
	}
	body, _ := json.Marshal(remote.Response{Session: s, State: in.Kind})
	return Reply{Status: 200, Body: body}, nil, nil
}

func (q *Queries) moveTickets(ctx context.Context, w, src, dst, session, offer uuid.UUID, versions map[uuid.UUID]int64) error {
	// Lock both boards in a stable order before inspecting dependencies.
	tag, err := q.db.Exec(ctx, `SELECT id FROM projects WHERE workspace_id=$1 AND id IN ($2,$3) AND NOT archived ORDER BY id FOR UPDATE`, w, src, dst)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 2 {
		return pgx.ErrNoRows
	}
	ids := make([]uuid.UUID, 0, len(versions))
	for id := range versions {
		ids = append(ids, id)
	}
	var incoming bool
	err = q.db.QueryRow(ctx, BoardView+`
 SELECT EXISTS(SELECT FROM ticket_work w LEFT JOIN edits e ON e.ticket_id=w.id
 LEFT JOIN workspace_evidence r ON r.workspace_id=w.workspace_id AND r.collection='tickets' AND r.source_id=w.id::text
 CROSS JOIN LATERAL json_array_elements_text(nullif((coalesce(e.ticket,r.record)->'definition'->'depends_on_ids')::text,'null')::json) dep
 WHERE w.workspace_id=$1 AND w.project_id=$2 AND (
 (NOT w.id=ANY($3::uuid[]) AND dep.value::uuid=ANY($3))
 OR (w.id=ANY($3) AND NOT dep.value::uuid=ANY($3) AND NOT EXISTS (
 SELECT FROM ticket_work done WHERE done.workspace_id=$1 AND done.project_id=$2 AND done.id=dep.value::uuid AND done.state='done'
 AND NOT EXISTS(SELECT FROM outstanding_defects f WHERE f.workspace_id=$1 AND f.project_id=$2 AND f.ticket_id=done.id)
 )) ))`, w, src, ids).Scan(&incoming)
	if err != nil {
		return err
	}
	if incoming {
		return ErrInvalidCommand
	}
	for id, v := range versions {
		var raw []byte
		err = q.db.QueryRow(ctx, BoardView+`
 SELECT e.ticket FROM ticket_work w JOIN edits e ON e.ticket_id=w.id
 JOIN owner_captures c ON (c.workspace_id,c.project_id,c.id)=(w.workspace_id,w.project_id,w.id)
 LEFT JOIN workspace_evidence r ON r.workspace_id=w.workspace_id AND r.collection='tickets' AND r.source_id=w.id::text
 WHERE w.workspace_id=$1 AND w.project_id=$2 AND w.id=$3 AND w.row_version=$4
 AND w.assignment_epoch=0 AND r.source_id IS NULL AND NOT coalesce((e.ticket->>'board_archive')::boolean,false)
 AND NOT EXISTS(SELECT FROM board_links WHERE parent_ticket_id=w.id)
 AND `+BoardEditable+` FOR UPDATE OF w`, w, src, id, v).Scan(&raw)
		if err != nil {
			return err
		}
		next, err := destinationTicket(raw, src, dst, versions)
		if err != nil {
			return err
		}
		_, err = q.db.Exec(ctx, `DELETE FROM board_positions WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3`, w, src, id)
		if err != nil {
			return err
		}
		// Move the capture and its FK parent in one statement. Other bound history
		// (e.g. vault runs) intentionally prevents a transfer.
		tag, err = q.db.Exec(ctx, `WITH moved AS (
 UPDATE ticket_work SET project_id=$4,row_version=row_version+1
 WHERE workspace_id=$1 AND project_id=$2 AND id=$3 RETURNING id)
 UPDATE owner_captures SET project_id=$4 WHERE workspace_id=$1 AND project_id=$2 AND id IN(SELECT id FROM moved)`, w, src, id, dst)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		_, err = q.db.Exec(ctx, `INSERT INTO ticket_transfers(workspace_id,offer,ticket_id,destination,accepted_by,ticket) VALUES($1,$2,$3,$4,$5,$6)`, w, offer, id, dst, session, next)
		if err != nil {
			return err
		}
	}
	return nil
}

func destinationTicket(raw []byte, src, dst uuid.UUID, batch map[uuid.UUID]int64) ([]byte, error) {
	var ticket, def map[string]json.RawMessage
	var deps []uuid.UUID
	var v int64
	if json.Unmarshal(raw, &ticket) != nil || json.Unmarshal(ticket["definition"], &def) != nil || def == nil || json.Unmarshal(ticket["task_version"], &v) != nil {
		return nil, ErrInvalidCommand
	}
	if d := def["depends_on_ids"]; d != nil && json.Unmarshal(d, &deps) != nil {
		return nil, ErrInvalidCommand
	}
	keep, external := []uuid.UUID{}, []uuid.UUID{}
	for _, id := range deps {
		if _, ok := batch[id]; ok {
			keep = append(keep, id)
		} else {
			external = append(external, id)
		}
	}
	// Foreign requirements are references only. The destination must re-plan.
	ticket["transfer_origin"], _ = json.Marshal(map[string]any{"project_id": src, "parent": ticket["board_parent"], "spec_ids": def["spec_ids"], "dependencies": external})
	def["depends_on_ids"], _ = json.Marshal(keep)
	def["spec_ids"] = json.RawMessage("[]")
	ticket["definition"], _ = json.Marshal(def)
	ticket["project_id"], _ = json.Marshal(dst)
	ticket["task_version"], _ = json.Marshal(v + 1)
	ticket["prepared"] = json.RawMessage("false")
	for _, key := range []string{"board_parent", "board_rank", "work_branch", "target_branch"} {
		delete(ticket, key)
	}
	return json.Marshal(ticket)
}
