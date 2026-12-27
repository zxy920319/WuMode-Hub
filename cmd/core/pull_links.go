package main

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/githubapp"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

type pullBinding struct {
	WS, Project      uuid.UUID
	Remote           repository.Remote
	Target           string
	Revision, Policy int64
	Required         bool
}

func currentPullBinding(ctx context.Context, q db.DBTX, w, p uuid.UUID) (pullBinding, error) {
	b := pullBinding{WS: w, Project: p}
	err := q.QueryRow(ctx, `SELECT b.github_id,b.full_name,b.revision,e.integration_branch,
 coalesce(cp.revision,0),coalesce(cp.ticket='required',false)
 FROM projects p JOIN effective_repositories e ON (p.workspace_id,p.id)=(e.workspace_id,e.project_id)
 JOIN repository_bindings b ON (b.workspace_id,b.project_id,b.revision)=(e.workspace_id,e.project_id,e.binding_revision)
 LEFT JOIN LATERAL (SELECT revision,ticket FROM project_collaboration_policies WHERE workspace_id=$1 AND project_id=$2 ORDER BY revision DESC LIMIT 1) cp ON true
 WHERE p.workspace_id=$1 AND p.id=$2 AND NOT p.archived AND b.canonical_branch=e.integration_branch`, w, p).Scan(&b.Remote.ID, &b.Remote.FullName, &b.Revision, &b.Target, &b.Policy, &b.Required)
	return b, err
}

// Resolve the live board record. A ticket number in GitHub text is never evidence.
func (b pullBinding) eligible(ctx context.Context, q db.DBTX, ticket uuid.UUID, backfill bool) error {
	var ok bool
	err := q.QueryRow(ctx, `SELECT coalesce(
 t.state IN ('todo','in_progress','blocked','done') AND (t.state IN ('in_progress','blocked') OR $5)
 AND (doc->'ticket'->>'prepared')::boolean AND doc->'ticket'->>'type'='code'
 AND NOT coalesce((doc->'ticket'->>'board_archive')::boolean,false)
 AND coalesce(nullif(doc->'ticket'->>'target_branch',''),nullif(doc->>'inherited_target',''),$4)=$4
 AND ($5 OR EXISTS(SELECT FROM executions x WHERE (x.workspace_id,x.project_id,x.ticket_id)=(t.workspace_id,t.project_id,t.id) AND x.state='active')),false)
 FROM ticket_work t CROSS JOIN LATERAL (SELECT canonical_json::json doc FROM context_snapshots
 WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3 ORDER BY created_at DESC,id DESC LIMIT 1) s
 WHERE t.workspace_id=$1 AND t.project_id=$2 AND t.id=$3 FOR SHARE OF t`, b.WS, b.Project, ticket, b.Target, backfill).Scan(&ok)
	if err == nil && !ok {
		return pgx.ErrNoRows
	}
	return err
}

func (s *ownerServer) linkPull(ctx context.Context, pool businessStore, actor uuid.UUID, c panelCommand) error {
	reason := strings.TrimSpace(c.Note)
	if c.ID == uuid.Nil || c.TicketID == uuid.Nil || actor == uuid.Nil || len(reason) > 1024 {
		return db.ErrInvalidCommand
	}
	b, err := currentPullBinding(ctx, pool, s.store.Workspace, c.Project)
	if err != nil {
		return err
	}
	src, err := githubapp.ParsePR(strings.TrimSpace(c.Body), b.Remote.ID)
	if err != nil || !strings.EqualFold(src.Remote.FullName, b.Remote.FullName) {
		return db.ErrInvalidCommand
	}
	src.Remote = b.Remote
	pr, err := s.github.ReadPull(ctx, src)
	if err != nil {
		return err
	}
	if !pr.TicketCandidate(src, b.Target) {
		return db.ErrInvalidCommand
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT id FROM projects WHERE workspace_id=$1 AND id=$2 FOR UPDATE", b.WS, c.Project); err != nil {
			return err
		}
		current, err := currentPullBinding(ctx, tx, b.WS, b.Project)
		if err != nil {
			return err
		}
		if current != b {
			return pgx.ErrNoRows
		}
		if err = b.eligible(ctx, tx, c.TicketID, reason != ""); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO pull_ticket_links(workspace_id,project_id,request_id,github_id,binding_revision,policy_revision,target,pr,pull_id,head,ticket_id,actor_id,reason)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
 ON CONFLICT(workspace_id,project_id,binding_revision,policy_revision,pull_id,ticket_id,head)
 DO UPDATE SET request_id=pull_ticket_links.request_id
 WHERE (pull_ticket_links.actor_id,pull_ticket_links.reason)=(excluded.actor_id,excluded.reason)`,
			b.WS, b.Project, c.ID, b.Remote.ID, b.Revision, b.Policy, b.Target, pr.Number, pr.ID, pr.Head.SHA, c.TicketID, actor, reason)
		if err == nil && tag.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		return err
	})
}

func pullLinks(ctx context.Context, q db.DBTX, ws, p uuid.UUID) (json.RawMessage, error) {
	var raw json.RawMessage
	err := q.QueryRow(ctx, `SELECT json_build_object('links',coalesce((SELECT json_agg(l ORDER BY linked_at DESC) FROM pull_ticket_links l
 WHERE workspace_id=$1 AND project_id=$2),'[]'),'checks',coalesce((SELECT json_agg(x ORDER BY checked_at DESC)
 FROM pull_ticket_checks x WHERE workspace_id=$1 AND project_id=$2),'[]'),
 'enforced',false) FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived`, ws, p).Scan(&raw)
	return raw, err
}
