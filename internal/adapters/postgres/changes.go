package postgres

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
	"strings"
)

// StageChanges is local-only. Replaying a partially persisted poll is safe.
func (q *Queries) StageChanges(ctx context.Context, w, p uuid.UUID, b repository.Binding, changes []repository.Change) error {
	current, err := q.CurrentBinding(ctx, w, p)
	if err != nil {
		return err
	}
	if current != b {
		return repository.ErrChanged
	}
	for _, c := range changes {
		if _, err = q.db.Exec(ctx, `INSERT INTO canonical_changes(workspace_id,project_id,revision,sha,pr,rewritten)
 VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, w, p, b.Revision, c.SHA, c.PR, c.Rewrite); err != nil {
			return err
		}
	}
	return nil
}

type Triage struct {
	Revision                          uint64
	SHA                               string
	PR                                int
	Rewrite                           bool
	Status, TicketID, Reason, ActorID string
}

func (q *Queries) Changes(ctx context.Context, w, p uuid.UUID) ([]Triage, error) {
	return QueryRows(ctx, q.db, pgx.RowToStructByPos[Triage], `SELECT c.revision,c.sha,c.pr,c.rewritten,
 CASE WHEN d.ticket_id IS NOT NULL THEN 'linked' WHEN d.actor_id IS NOT NULL THEN 'dismissed'
 WHEN known.ticket_id IS NOT NULL THEN 'known' ELSE 'pending' END,
 coalesce(d.ticket_id::text,CASE WHEN d.actor_id IS NULL THEN known.ticket_id::text END,''),coalesce(d.reason,''),coalesce(d.actor_id::text,'')
 FROM canonical_changes c
 JOIN repository_bindings b USING(workspace_id,project_id,revision)
 LEFT JOIN change_decisions d USING(workspace_id,project_id,revision,sha)
 LEFT JOIN LATERAL (
 SELECT e.ticket_id FROM evidence_ledger e
 WHERE e.workspace_id=c.workspace_id AND e.project_id=c.project_id AND NOT c.rewritten
 AND e.source_kind='provider_verified' AND e.source_identity='github' AND e.dimension='integration' AND e.outcome='pass'
 AND e.payload#>>'{Observation,IntegratedSHA}'=c.sha
 AND e.payload#>>'{Observation,Subject,ConfigurationRevision}'=c.revision::text
 AND e.payload#>>'{Observation,Subject,Ref}'='refs/heads/'||b.canonical_branch
 AND (c.pr=0 OR split_part(e.external_id,'#',1)='https://github.com/'||b.full_name||'/pull/'||c.pr::text)
 ORDER BY e.recorded_at LIMIT 1) known ON true
 WHERE c.workspace_id=$1 AND c.project_id=$2 ORDER BY c.detected_at DESC,c.sha`, w, p)
}

// A nil ticket is an explicit dismissal. Both decisions need a reason.
func (s Owners) Triage(ctx context.Context, token string, p uuid.UUID, revision uint64, sha string, ticket *uuid.UUID, reason string) error {
	actor, err := s.Resolve(ctx, token)
	if err != nil {
		return err
	}
	if strings.TrimSpace(reason) == "" {
		return repository.ErrConfig
	}
	_, err = s.Pool.Exec(ctx, `INSERT INTO change_decisions(workspace_id,project_id,revision,sha,actor_id,ticket_id,reason)
 VALUES ($1,$2,$3,$4,$5,$6,$7)`, s.Workspace, p, revision, sha, actor.ActorID, ticket, reason)
	return err
}
