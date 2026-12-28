package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ParentDecision captures an already issued owner decision. Only the local
// operator command may submit it, never a project grant or agent session.
type ParentDecision struct {
	ID         uuid.UUID         `json:"id"`
	Ticket     uuid.UUID         `json:"ticket"`
	Version    int64             `json:"version"`
	Snapshot   uuid.UUID         `json:"snapshot"`
	Source     string            `json:"source"`
	Evidence   map[string]string `json:"evidence"`
	Exceptions map[string]string `json:"exceptions,omitempty"`
	Children   map[string]string `json:"children"`
}

var errAcceptance = errors.New("invalid or stale owner acceptance")

// Limit reconciliation to imported groups with verified direct results. Lock the parents
// and their children against new references and concurrent lifecycle changes.
func (s Owners) ReconcileParents(ctx context.Context, project uuid.UUID, decisions []ParentDecision) error {
	if project == uuid.Nil || s.Workspace == uuid.Nil || len(decisions) == 0 || len(decisions) > 32 {
		return errAcceptance
	}
	return pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.Serializable}, func(tx pgx.Tx) error {
		seen := map[uuid.UUID]bool{}
		for _, d := range decisions {
			if seen[d.Ticket] || d.ID == uuid.Nil || d.Ticket == uuid.Nil || d.Snapshot == uuid.Nil || d.Version < 1 || len(d.Children) == 0 || strings.TrimSpace(d.Source) == "" {
				return errAcceptance
			}
			seen[d.Ticket] = true
			if err := d.apply(ctx, tx, s.Workspace, project); err != nil {
				return err
			}
		}
		return nil
	})
}

func (d ParentDecision) apply(ctx context.Context, tx pgx.Tx, w, p uuid.UUID) error {
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	var state string
	var version int64
	var replay bool
	err = tx.QueryRow(ctx, `SELECT t.state,t.row_version,EXISTS(
 SELECT FROM imported_parent_acceptances a WHERE a.workspace_id=$1 AND a.project_id=$2 AND a.ticket_id=$3 AND a.id=$4 AND a.decision=$5::jsonb)
 FROM ticket_work t WHERE t.workspace_id=$1 AND t.project_id=$2 AND t.id=$3 AND t.session_id IS NULL
 AND NOT EXISTS(SELECT FROM executions e WHERE e.workspace_id=$1 AND e.project_id=$2 AND e.ticket_id=$3 AND e.state='active')
 FOR UPDATE`, w, p, d.Ticket, d.ID, raw).Scan(&state, &version, &replay)
	if err != nil {
		return err
	}
	if replay && state == "done" && version == d.Version+1 {
		return nil
	}
	if state != "in_progress" || version != d.Version {
		return errAcceptance
	}
	current, err := New(tx).LiveContext(ctx, RemoteContextParams{WorkspaceID: w, ProjectID: p, ID: d.Ticket})
	if err != nil {
		return err
	}
	var req Requirements
	if current.SnapshotID != d.Snapshot || json.Unmarshal([]byte(current.CanonicalJson), &req) != nil || req.Ready == nil || !*req.Ready || req.Leaf || req.Ticket.Type != "general" || req.Ticket.Gate != "work_completed" || len(req.Ticket.Definition.Acceptance) == 0 || len(req.Ticket.Definition.Acceptance) != len(d.Evidence) {
		return errAcceptance
	}
	for _, a := range req.Ticket.Definition.Acceptance {
		if a.ID == "" || strings.TrimSpace(d.Evidence[a.ID]) == "" {
			return errAcceptance
		}
	}
	rows, err := tx.Query(ctx, parentResults, w, p, d.Ticket)
	if err != nil {
		return err
	}
	remaining := maps.Clone(d.Children)
	exceptions := 0
	var id, result string
	_, err = pgx.ForEachRow(rows, []any{&id, &result}, func() error {
		if result == "" || remaining[id] != result {
			return errAcceptance
		}
		delete(remaining, id)
		if result == "cancelled" || strings.HasPrefix(result, "context_changed:") {
			if strings.TrimSpace(d.Exceptions[id]) == "" {
				return errAcceptance
			}
			exceptions++
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(remaining) != 0 || exceptions != len(d.Exceptions) {
		return errAcceptance
	}
	_, err = tx.Exec(ctx, `INSERT INTO imported_parent_acceptances(workspace_id,project_id,id,ticket_id,snapshot_id,previous_version,decision) VALUES($1,$2,$3,$4,$5,$6,$7)`, w, p, d.ID, d.Ticket, d.Snapshot, d.Version, raw)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE ticket_work SET state='done',row_version=row_version+1 WHERE workspace_id=$1 AND project_id=$2 AND id=$3 AND row_version=$4 AND state='in_progress'`, w, p, d.Ticket, d.Version)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errAcceptance
	}
	return nil
}

// Keep every link in the comparison. A missing, active or unresolved
// child invalidates the batch even if the request omitted it.
var parentResults = BoardView + parentResultRows + " FOR UPDATE OF t"

var childResultVersion = strings.ReplaceAll(BoardResultVersion, "w.", "t.")

var parentResultRows = `SELECT t.id::text AS child_id,CASE
 WHEN EXISTS(SELECT FROM outstanding_defects d WHERE d.workspace_id=$1 AND d.project_id=$2 AND d.ticket_id=t.id) THEN ''
 WHEN EXISTS(SELECT FROM executions e WHERE e.workspace_id=$1 AND e.project_id=$2 AND e.ticket_id=t.id AND e.state='active') THEN ''
 WHEN t.state='cancelled' AND EXISTS(SELECT FROM owner_stops os WHERE (os.workspace_id,os.project_id,os.ticket_id,os.version)=(t.workspace_id,t.project_id,t.id,coalesce((SELECT (ev.ticket->>'board_state_version')::bigint FROM edits ev WHERE ev.ticket_id=t.id AND (ev.ticket->>'board_row_version')::bigint=t.row_version),t.row_version))) THEN 'closed_as_is'
 WHEN t.state='cancelled' AND (r.record->>'state'='cancelled' OR EXISTS(SELECT FROM edits WHERE ticket_id=t.id AND ticket->>'board_state'='cancelled')) THEN 'cancelled'
 WHEN t.state<>'done' THEN ''
 WHEN g.id IS NOT NULL THEN g.id::text
 WHEN a.id IS NOT NULL THEN a.id::text
 WHEN b.source_id IS NOT NULL AND r.record->>'row_version'=` + childResultVersion + `::text THEN b.source_id
 WHEN EXISTS(SELECT FROM board_links n WHERE n.workspace_id=$1 AND n.project_id=$2 AND n.parent_ticket_id=t.id)
 THEN coalesce(b.source_id,'')
 WHEN f.id IS NOT NULL THEN f.id::text
 WHEN c.source_id IS NOT NULL AND r.record->'attention'->>'kind'='context_changed' THEN 'context_changed:'||c.source_id
 WHEN r.record->'attention'->>'kind'='none' THEN coalesce(c.source_id,'')
 ELSE '' END AS outcome
 FROM board_links l JOIN ticket_work t ON (t.workspace_id,t.project_id,t.id)=(l.workspace_id,l.project_id,l.ticket_id)
 LEFT JOIN legacy_records r ON r.workspace_id=$1 AND r.collection='tickets' AND r.source_id=t.id::text AND r.record->>'project_id'=$2::uuid::text
 LEFT JOIN legacy_records c ON c.workspace_id=$1 AND c.collection='completions' AND c.source_id=r.record->>'current_completion_id'
 AND c.record->>'ticket_id'=t.id::text AND c.record->>'task_version'=r.record->>'task_version'
 LEFT JOIN group_decisions g ON g.workspace_id=$1 AND g.project_id=$2 AND g.ticket_id=t.id AND g.version=` + childResultVersion + `
 LEFT JOIN imported_parent_acceptances a ON a.workspace_id=$1 AND a.project_id=$2 AND a.ticket_id=t.id AND a.previous_version=` + childResultVersion + `-1
 LEFT JOIN legacy_records b ON b.workspace_id=$1 AND b.collection='closures' AND b.source_id=r.record->>'current_closure_id'
 AND b.record->>'ticket_id'=t.id::text AND b.record->>'valid'='true' AND r.record->>'closure_valid'='true'
 LEFT JOIN LATERAL (SELECT res.id FROM executions e JOIN execution_results res
 ON (res.workspace_id,res.project_id,res.execution_id)=(e.workspace_id,e.project_id,e.id)
 WHERE e.workspace_id=$1 AND e.project_id=$2 AND e.ticket_id=t.id AND e.state='completed' AND e.assignment_epoch=t.assignment_epoch
 ORDER BY res.recorded_at DESC,res.id LIMIT 1) f ON true
 WHERE l.workspace_id=$1 AND l.project_id=$2 AND l.parent_ticket_id=$3 ORDER BY t.id`
