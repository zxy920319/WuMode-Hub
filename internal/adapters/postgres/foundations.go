package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
)

// Read one consistent snapshot. Never join documents.body (a mutable draft).
// Cross-project visibility is limited to the exact charter revision adopted
// by this project, as in overview. An optional spec must be local and published.
func (q *Queries) Foundations(ctx context.Context, w, p, spec uuid.UUID) (json.RawMessage, error) {
	return q.FoundationsForTicket(ctx, w, p, spec, uuid.Nil)
}

func (q *Queries) FoundationsForTicket(ctx context.Context, w, p, spec, ticket uuid.UUID) (json.RawMessage, error) {
	return q.ProjectFoundations(ctx, w, p, spec, ticket, uuid.Nil, nil)
}

func (q *Queries) ProjectFoundations(ctx context.Context, w, p, spec, ticket, source uuid.UUID, shared *knowledge.SharedReference) (json.RawMessage, error) {
	rows, err := q.db.Query(ctx, `WITH adopted AS (
 SELECT DISTINCT ON(slot) slot,version,source_project,document_id,revision
 FROM project_charters WHERE workspace_id=$1 AND project_id=$2
 ORDER BY slot,version DESC
 ), refs AS (
 SELECT kind,0::bigint AS adoption,project_id,id,published,''::text AS space
 FROM documents WHERE workspace_id=$1 AND project_id=$2 AND NOT archived AND published IS NOT NULL
 AND (kind='instruction' OR (kind='spec' AND id=$3 AND $3 <> '00000000-0000-0000-0000-000000000000'::uuid))
 UNION ALL
 SELECT 'charter.'||slot,version,source_project,document_id,revision,'' FROM adopted
 UNION ALL
 SELECT 'charter.inherited',version,source_project,document_id,revision,space_id
 FROM effective_space_charters WHERE workspace_id=$1 AND project_id=$2 AND source_id=$4
 ), sources AS (
 SELECT x.kind,x.adoption,x.project_id,x.id,x.published,r.body_sha256,r.body,a.role,x.space
 FROM refs x JOIN document_revisions r ON
 (r.workspace_id,r.project_id,r.document_id,r.revision)=($1,x.project_id,x.id,x.published)
 JOIN actors a ON (a.workspace_id,a.id)=(r.workspace_id,r.actor_id)
 )
 SELECT p.description,p.row_version,coalesce(s.kind,''),coalesce(s.adoption,0),
 coalesce(s.project_id::text,''),coalesce(s.id::text,''),coalesce(s.published,0),
 coalesce(s.body_sha256,''),coalesce(s.body,''),coalesce(s.role='owner',false),coalesce(s.space,'')
 FROM projects p LEFT JOIN sources s ON true
 WHERE p.workspace_id=$1 AND p.id=$2 AND NOT p.archived ORDER BY (s.space<>''),s.kind,s.id,s.space`, w, p, spec, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	f := knowledge.Foundations{Version: 1, Project: p.String(), Sources: []knowledge.GuideSource{}, Shared: shared}
	foundSpec := spec == uuid.Nil
	for rows.Next() {
		var s knowledge.GuideSource
		var body, space string
		if err := rows.Scan(&f.Description, &f.ProjectRevision, &s.Kind, &s.Adoption, &s.Project, &s.Document, &s.Revision, &s.Digest, &body, &s.OwnerPublished, &space); err != nil {
			return nil, err
		}
		if s.Kind == "" {
			continue
		}
		if s.Kind == "spec" {
			foundSpec = true
		}
		if space != "" {
			s.Spaces = []string{space}
		} else if s.Adoption > 0 {
			s.Fixed = true
		}
		f.Add(s, body)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if f.ProjectRevision == 0 || !foundSpec {
		return nil, pgx.ErrNoRows
	}
	f.Resolve()
	if ticket != uuid.Nil {
		goal, err := q.readTicketObjective(ctx, RemoteContextParams{WorkspaceID: w, ProjectID: p, ID: ticket})
		if err != nil {
			return nil, err
		}
		f.CompareTicket(goal)
	}
	return json.Marshal(f)
}

func (q *Queries) readTicketObjective(ctx context.Context, a RemoteContextParams) (knowledge.TicketObjective, error) {
	var out knowledge.TicketObjective
	row, err := q.resolveContext(ctx, a, false)
	// A fresh context can have no materialized snapshot. Do not create one.
	if err != nil && !(errors.Is(err, pgx.ErrNoRows) && row.CanonicalJson != "") {
		return out, err
	}
	type goal struct {
		Version    int64 `json:"task_version"`
		Definition struct{ Goal string }
	}
	var c struct {
		Ticket    goal
		Ancestors []struct {
			ID string `json:"ticket_id"`
			goal
		}
		Ref *struct {
			ID         string `json:"ticket_id"`
			Applicable bool
		} `json:"goal_reference"`
	}
	if err = json.Unmarshal([]byte(row.CanonicalJson), &c); err != nil {
		return out, err
	}
	out.Ticket = a.ID.String()
	out.Source = out.Ticket
	out.Revision, out.Goal = c.Ticket.Version, c.Ticket.Definition.Goal
	if c.Ref != nil {
		out.Source, out.Revision, out.Goal = c.Ref.ID, 0, ""
		for _, parent := range c.Ancestors {
			if c.Ref.Applicable && parent.ID == c.Ref.ID {
				out.Goal, out.Revision = parent.Definition.Goal, parent.Version
				break
			}
		}
	}
	return out, nil
}
