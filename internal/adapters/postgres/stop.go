package postgres

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"strings"
)

func (q *Queries) PartialChecks(ctx context.Context, a RemoteContextParams, run, key uuid.UUID, req Requirements, checks map[string]string) error {
	for id, value := range checks {
		allowed := false
		for _, ac := range req.Ticket.Definition.Acceptance {
			if ac.ID == id && !needsOwner(ac.Verification) && ac.Check == nil {
				allowed = true
			}
		}
		if !allowed || strings.TrimSpace(value) == "" {
			return ErrInvalidCommand
		}
		if _, err := q.db.Exec(ctx, "INSERT INTO partial_checks(workspace_id,project_id,execution_id,request_id,criterion,evidence) VALUES($1,$2,$3,$4,$5,$6)", a.WorkspaceID, a.ProjectID, run, key, id, value); err != nil {
			return err
		}
	}
	return nil
}

// StopCriteria is shared by the read-only preview and the locked owner decision.
const StopCriteria = `(SELECT jsonb_agg(jsonb_build_object('id',ac->>'id','text',ac->>'text','evidence',v.evidence))
 FROM json_array_elements(nullif((coalesce(ed.ticket,r.record)->'definition'->'acceptance')::text,'null')::json) ac
 LEFT JOIN LATERAL (SELECT c.evidence FROM partial_checks c JOIN executions x ON (x.workspace_id,x.project_id,x.id)=(c.workspace_id,c.project_id,c.execution_id)
 WHERE x.ticket_id=w.id AND x.workspace_id=$1 AND x.project_id=$2 AND x.state='active' AND c.criterion=ac->>'id' ORDER BY c.at DESC LIMIT 1) v ON true
 WHERE ac->>'required'='true')`

func StopAsIs(ctx context.Context, tx pgx.Tx, w, p, id, actor uuid.UUID, version int64, note string) error {
	if len(note) > 20000 {
		return ErrInvalidCommand
	}
	var criteria []byte
	err := tx.QueryRow(ctx, BoardView+`SELECT coalesce(`+StopCriteria+`,'[]'::jsonb)
 FROM ticket_work w JOIN projects pr ON w.workspace_id=pr.workspace_id AND w.project_id=pr.id
 LEFT JOIN edits ed ON ed.ticket_id=w.id
 LEFT JOIN workspace_evidence r ON r.workspace_id=$1 AND r.collection='tickets' AND r.source_id=w.id::text
 WHERE w.workspace_id=$1 AND w.project_id=$2 AND w.id=$3 AND w.row_version=$4 AND w.state NOT IN ('done','cancelled') AND NOT pr.archived
 AND coalesce(ed.ticket->>'type',r.record->>'type',(SELECT task_type FROM owner_captures WHERE workspace_id=w.workspace_id AND project_id=w.project_id AND id=w.id),'general')='general'
 AND NOT EXISTS(SELECT FROM board_links WHERE parent_ticket_id=w.id) FOR UPDATE OF w`, w, p, id, version).Scan(&criteria)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "INSERT INTO owner_stops(workspace_id,project_id,ticket_id,version,actor_id,note,criteria) VALUES($1,$2,$3,$4,$5,$6,$7)", w, p, id, version+1, actor, note, criteria); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "UPDATE executions SET state='stopped',ended_at=clock_timestamp() WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3 AND state='active'", w, p, id); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE ticket_work SET state='cancelled',row_version=row_version+1,session_id=NULL WHERE workspace_id=$1 AND project_id=$2 AND id=$3", w, p, id)
	return err
}
