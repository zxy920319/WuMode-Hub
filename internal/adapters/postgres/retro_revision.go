package postgres

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type RetroRevision struct {
	ID, Ticket        uuid.UUID
	Version           int64
	Title, Body, Kind string
}

// AppendRetro serializes binding and revision checks with the project lock.
// Omitting Ticket or Kind on an old client preserves the previous values.
func AppendRetro(ctx context.Context, tx pgx.Tx, ws, project, owner uuid.UUID, r RetroRevision) error {
	if r.ID == uuid.Nil || r.Version < 0 || strings.TrimSpace(r.Title) == "" || strings.TrimSpace(r.Body) == "" {
		return ErrInvalidCommand
	}
	switch r.Kind {
	case "", "success", "failure", "comparison":
	default:
		return ErrInvalidCommand
	}
	var lock uuid.UUID
	if err := tx.QueryRow(ctx, "SELECT id FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived FOR UPDATE", ws, project).Scan(&lock); err != nil {
		return err
	}
	var latest int64
	if err := tx.QueryRow(ctx, "SELECT coalesce(max(revision),0) FROM retrospectives WHERE workspace_id=$1 AND project_id=$2 AND id=$3", ws, project, r.ID).Scan(&latest); err != nil {
		return err
	}
	if latest != r.Version {
		return pgx.ErrNoRows
	}
	var ticket uuid.UUID
	var kind string
	if r.Version > 0 {
		if err := tx.QueryRow(ctx, `SELECT coalesce(report->>'ticket_id','00000000-0000-0000-0000-000000000000')::uuid,coalesce(report->>'kind','')
 FROM retrospectives WHERE workspace_id=$1 AND project_id=$2 AND id=$3 AND revision=$4 AND report->>'source' IN ('owner-board','agent')`, ws, project, r.ID, r.Version).Scan(&ticket, &kind); err != nil {
			return err
		}
	}
	if r.Kind == "" {
		r.Kind = kind
	}
	if r.Ticket != uuid.Nil {
		if ticket != uuid.Nil && ticket != r.Ticket {
			return pgx.ErrNoRows
		}
		ticket = r.Ticket
	}
	if ticket != uuid.Nil {
		if err := tx.QueryRow(ctx, `SELECT id FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id=$3
 AND NOT EXISTS (SELECT FROM retrospectives WHERE workspace_id=$1 AND project_id=$2 AND report->>'ticket_id'=$3::uuid::text AND id<>$4)
 FOR KEY SHARE`, ws, project, ticket, r.ID).Scan(&lock); err != nil {
			return err
		}
	}
	// Freeze the evidence available at this revision. Later runs must not
	// retroactively change the comparison shown for a previous revision.
	_, err := tx.Exec(ctx, `INSERT INTO retrospectives(workspace_id,project_id,id,revision,actor_id,report)
 SELECT $1,$2,$3,$4::bigint+1,$5,json_build_object('title',$6::text,'body',$7::text,'source',CASE WHEN EXISTS(SELECT FROM actors WHERE workspace_id=$1 AND id=$5 AND role='agent') THEN 'agent' ELSE 'owner-board' END,
 'kind',nullif($8::text,''),'ticket_id',$9::uuid,'runs',coalesce((
 SELECT json_agg(json_build_object('execution',e.id,'snapshot',e.snapshot_id,
 'checkout',e.workspace_report->>'checkout','branch',e.workspace_report->>'branch','base',e.workspace_report->>'base_commit',
 'started',e.started_at,'state',e.state,
 'result',x.id,'merges',x.payload->'git'->'Merges','evidence',x.payload->'evidence') ORDER BY e.started_at,e.id)
 FROM executions e LEFT JOIN execution_results x ON (x.workspace_id,x.project_id,x.execution_id)=(e.workspace_id,e.project_id,e.id)
 WHERE e.workspace_id=$1 AND e.project_id=$2 AND e.ticket_id=$9),'[]'))`, ws, project, r.ID, r.Version, owner, r.Title, r.Body, r.Kind, uuid.NullUUID{UUID: ticket, Valid: ticket != uuid.Nil})
	return err
}
