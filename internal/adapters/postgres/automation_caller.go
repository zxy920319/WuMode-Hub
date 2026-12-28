package postgres

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
)

// CallerPermission is an explicit bundle restricted to this interactive
// protocol, the named revision and a single registered device profile.
type CallerPermission struct {
	Session  uuid.UUID `json:"session_id"`
	Provider string    `json:"provider"`
	Enabled  *bool     `json:"enabled"`
}

func (q *Queries) SetCaller(ctx context.Context, cmd Command, in DefinitionRequest, c CallerPermission) (Reply, []Message, error) {
	if cmd.SessionID != nil || c.Enabled == nil || c.Provider == "" || in.Version < 0 {
		return Reply{}, nil, ErrInvalidCommand
	}
	var version int64
	err := q.db.QueryRow(ctx, `INSERT INTO automation_callers AS g(workspace_id,project_id,definition_id,revision_id,actor_id,provider,enabled,version,changed_by)
 SELECT s.workspace_id,s.project_id,v.definition_id,v.id,s.actor_id,$6,$7,1,$8 FROM collaboration_sessions s
 JOIN agent_instances i ON (i.workspace_id,i.device_id,i.id,i.actor_id)=(s.workspace_id,s.device_id,s.profile_id,s.actor_id)
 JOIN automation_revisions v ON v.workspace_id=s.workspace_id AND v.definition_id=$3 AND v.id=$4
 JOIN actors o ON o.workspace_id=s.workspace_id AND o.id=$8 AND o.role='owner' AND NOT o.disabled
 JOIN projects p ON p.workspace_id=s.workspace_id AND p.id=s.project_id
 WHERE s.workspace_id=$1 AND s.project_id=$2 AND s.id=$5 AND i.provider=$6
 AND (NOT $7 OR (NOT p.archived AND s.ended_at IS NULL AND (v.snapshot->'projects') ? p.id::text))
 AND ($9::bigint=0 OR EXISTS(SELECT FROM automation_callers WHERE workspace_id=$1 AND project_id=$2 AND definition_id=$3 AND revision_id=$4 AND actor_id=s.actor_id AND version=$9))
 ON CONFLICT(workspace_id,project_id,definition_id,revision_id,actor_id) DO UPDATE SET
 enabled=excluded.enabled,provider=excluded.provider,version=g.version+1,changed_by=excluded.changed_by WHERE g.version=$9 RETURNING version`,
		cmd.WorkspaceID, cmd.ProjectID, in.ID, in.Revision, c.Session, c.Provider, *c.Enabled, cmd.ActorID, in.Version).Scan(&version)
	if err != nil {
		return Reply{}, nil, err
	}
	data, _ := json.Marshal(map[string]any{"version": version, "enabled": *c.Enabled, "revision_id": in.Revision, "session_id": c.Session, "provider": c.Provider})
	return Reply{Body: data, Status: 200}, nil, nil
}

const permittedCaller = ` FROM automation_callers g
 JOIN agent_instances i ON i.workspace_id=g.workspace_id AND i.actor_id=g.actor_id AND i.provider=g.provider
 JOIN collaboration_sessions s ON (s.workspace_id,s.project_id,s.device_id,s.profile_id,s.actor_id)=(g.workspace_id,g.project_id,i.device_id,i.id,i.actor_id)
 JOIN projects p ON (p.workspace_id,p.id)=(g.workspace_id,g.project_id)
 JOIN automation_definitions d ON d.workspace_id=g.workspace_id AND d.id=g.definition_id
 JOIN automation_revisions v ON (v.workspace_id,v.definition_id,v.id)=(g.workspace_id,g.definition_id,g.revision_id)
 WHERE g.workspace_id=$1 AND g.project_id=$2 AND s.id=$3 AND s.ended_at IS NULL AND g.enabled AND NOT p.archived`

// AutomationAccess is supplied by the authenticated Hub adapter. Each command
// rechecks the grant inside the same transaction before using these IDs.
type AutomationAccess struct{ Device, Grant uuid.UUID }

func (q *Queries) PermitCaller(ctx context.Context, w, p, s, actor uuid.UUID, access AutomationAccess, r a.Run) error {
	if r.Session == nil || *r.Session != s || r.Actor != actor {
		return a.Denied
	}
	business, err := q.HasBusinessAccess(ctx, w, access.Device, actor, access.Grant)
	// New runs resolve the active snapshot and its project mapping in start.
	// Existing runs stay pinned to their original snapshot and caller.
	if err != nil || business {
		return err
	}
	var ok bool
	err = q.db.QueryRow(ctx, "SELECT EXISTS(SELECT 1 "+permittedCaller+" AND g.definition_id=$4 AND g.revision_id=$5 AND g.actor_id=$6 FOR SHARE OF g,i)", w, p, s, r.Definition, r.Revision, r.Actor).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return a.Denied
	}
	return nil
}

// Only the selected project's mapping is visible. An Assistant grant does not
// authorize an interactive call, and a business grant never schedules work.
func callerSource(business bool) string {
	if !business {
		return permittedCaller + " AND d.active=g.revision_id"
	}
	return ` FROM collaboration_sessions s
 JOIN projects p ON (p.workspace_id,p.id)=(s.workspace_id,s.project_id)
 JOIN automation_definitions d ON d.workspace_id=s.workspace_id
 JOIN automation_revisions v ON (v.workspace_id,v.definition_id,v.id)=(d.workspace_id,d.id,d.active)
 WHERE s.workspace_id=$1 AND s.project_id=$2 AND s.id=$3 AND s.ended_at IS NULL AND NOT p.archived
 AND v.snapshot->'projects' ? p.id::text`
}

func (q *Queries) HasCallableAutomation(ctx context.Context, w, p, s uuid.UUID, business bool) (bool, error) {
	var ok bool
	err := q.db.QueryRow(ctx, "SELECT EXISTS(SELECT 1 "+callerSource(business)+")", w, p, s).Scan(&ok)
	return ok, err
}

func (q *Queries) CallerCatalog(ctx context.Context, w, p, s uuid.UUID, business bool) (json.RawMessage, error) {
	var raw json.RawMessage
	err := q.db.QueryRow(ctx, `SELECT coalesce(json_agg(t),'[]') FROM (SELECT d.id definition_id,v.id revision_id,v.snapshot->>'title' title,
 v.snapshot->'steps' steps,v.snapshot->'projects'->(p.id::text)->'choices' label_choices`+callerSource(business)+
		" ORDER BY d.id LIMIT 100) t", w, p, s).Scan(&raw)
	return raw, err
}

func (q *Queries) TicketRuns(ctx context.Context, w, p, t uuid.UUID, offset int) (json.RawMessage, error) {
	var raw json.RawMessage
	err := q.db.QueryRow(ctx, `SELECT coalesce(json_agg(t),'[]') FROM (
 SELECT r.id run_id,r.ticket_id,r.created_at,r.progress->>'status' status,v.snapshot->>'title' title,
 (SELECT json_agg(json_build_object('step_id',e.step_id,'receipt',e.effect_id,'seq',e.seq) ORDER BY e.seq)
 FROM automation_events e WHERE (e.workspace_id,e.project_id,e.run_id)=(r.workspace_id,r.project_id,r.id)
 AND e.effect_id IS NOT NULL AND e.detail->>'ticket_id'=$3::uuid::text) effects
 FROM automation_runs r JOIN automation_revisions v ON (v.workspace_id,v.definition_id,v.id)=(r.workspace_id,r.definition_id,r.revision_id)
 JOIN projects p ON (p.workspace_id,p.id)=(r.workspace_id,r.project_id)
 WHERE r.workspace_id=$1 AND r.project_id=$2 AND (r.ticket_id=$3 OR EXISTS (SELECT FROM automation_events e
 WHERE e.workspace_id=$1 AND e.project_id=$2 AND e.run_id=r.id AND e.effect_id IS NOT NULL AND e.detail->>'ticket_id'=$3::uuid::text)) AND NOT p.archived ORDER BY r.created_at DESC,r.id LIMIT 25 OFFSET $4) t`, w, p, t, offset).Scan(&raw)
	return raw, err
}
