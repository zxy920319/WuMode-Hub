package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
)

type Management struct {
	Access AutomationAccess `json:"-"`
	DefinitionRequest
	Ticket  uuid.UUID  `json:"ticket_id,omitempty"`
	Offset  int        `json:"offset,omitempty"`
	Request *a.Request `json:"request,omitempty"`
}
type Manager struct {
	Session uuid.UUID `json:"session_id"`
	Rights  []string  `json:"rights"`
}

var managerRights = []string{"edit", "publish", "activate", "monitor", "control"}

func (q *Queries) SetManager(ctx context.Context, cmd Command, in DefinitionRequest, m Manager) (Reply, []Message, error) {
	if cmd.SessionID != nil || m.Rights == nil || len(m.Rights) > len(managerRights) {
		return Reply{}, nil, ErrInvalidCommand
	}
	for _, right := range m.Rights {
		if !slices.Contains(managerRights, right) {
			return Reply{}, nil, ErrInvalidCommand
		}
	}
	var version int64
	err := q.db.QueryRow(ctx, `INSERT INTO automation_managers AS g(workspace_id,project_id,actor_id,version,rights,changed_by)
 SELECT s.workspace_id,s.project_id,s.actor_id,1,$4,$5 FROM collaboration_sessions s
 JOIN actors o ON o.workspace_id=s.workspace_id AND o.id=$5 AND o.role='owner' AND NOT o.disabled
 WHERE s.workspace_id=$1 AND s.project_id=$2 AND s.id=$3 AND ($6::bigint=0 OR EXISTS(SELECT FROM automation_managers WHERE workspace_id=$1 AND project_id=$2 AND actor_id=s.actor_id AND version=$6))
 ON CONFLICT(workspace_id,project_id,actor_id) DO UPDATE SET version=g.version+1,rights=excluded.rights,changed_by=excluded.changed_by WHERE g.version=$6 RETURNING version`, cmd.WorkspaceID, cmd.ProjectID, m.Session, m.Rights, cmd.ActorID, in.Version).Scan(&version)
	data, _ := json.Marshal(map[string]any{"version": version, "rights": m.Rights})
	return Reply{Body: data, Status: 200}, nil, err
}

func (q *Queries) ManagementRights(ctx context.Context, w, p, actor uuid.UUID, session *uuid.UUID, access AutomationAccess) ([]string, error) {
	var rights []string
	if session == nil {
		var ok bool
		err := q.db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM actors WHERE workspace_id=$1 AND id=$2 AND role='owner' AND NOT disabled)", w, actor).Scan(&ok)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, a.Denied
		}
		return managerRights, nil
	}
	business, err := q.HasBusinessAccess(ctx, w, access.Device, actor, access.Grant)
	if err != nil {
		return nil, err
	}
	if business {
		return managerRights, nil
	}
	err = q.db.QueryRow(ctx, `SELECT g.rights FROM automation_managers g JOIN collaboration_sessions s USING(workspace_id,project_id,actor_id)
 JOIN projects p ON (p.workspace_id,p.id)=(g.workspace_id,g.project_id)
 JOIN actors ac ON ac.workspace_id=g.workspace_id AND ac.id=g.actor_id
 WHERE g.workspace_id=$1 AND g.project_id=$2 AND g.actor_id=$3 AND s.id=$4 AND s.ended_at IS NULL AND NOT ac.disabled AND NOT p.archived FOR SHARE OF g`, w, p, actor, *session).Scan(&rights)
	if errors.Is(err, pgx.ErrNoRows) {
		return []string{}, nil
	}
	return rights, err
}

func (q *Queries) CheckManagement(ctx context.Context, cmd Command, m Management) error {
	rights, err := q.ManagementRights(ctx, cmd.WorkspaceID, cmd.ProjectID, cmd.ActorID, cmd.SessionID, m.Access)
	if err != nil {
		return err
	}
	return checkManagementRights(rights, m, cmd.SessionID == nil)
}

// AllowsAgentManagement shares the execution policy with capability discovery.
func AllowsAgentManagement(rights []string, kind, action string) bool {
	m := Management{DefinitionRequest: DefinitionRequest{Kind: kind}}
	if action != "" {
		m.Request = &a.Request{Action: action}
	}
	return checkManagementRights(rights, m, false) == nil
}

func checkManagementRights(rights []string, m Management, owner bool) error {
	allowed := func(k string) bool { return slices.Contains(rights, k) }
	switch m.Kind {
	case "options":
		if !owner {
			return a.Denied
		}
	case "capabilities":
		return nil
	case "history", "pending", "trace", "runs", "matches", "run":
		if !allowed("monitor") || m.Kind == "run" && (m.Request == nil || m.Request.Action != "get" && !allowed("control")) {
			return a.Denied
		}
	case "catalog", "draft", "get", "preview", "simulate", "impact", "publish", "select", "disable":
		if !allowed("edit") || m.Kind == "publish" && !allowed("publish") || (m.Kind == "select" || m.Kind == "disable") && !allowed("activate") {
			return a.Denied
		}
	default:
		return ErrInvalidCommand
	}
	return nil
}

// An agent may administer only its explicitly authorized project. Never
// disclose or modify other projects in a workspace-wide definition.
func (q *Queries) Management(ctx context.Context, cmd Command, m Management) (any, error) {
	w, p, actor := cmd.WorkspaceID, cmd.ProjectID, cmd.ActorID
	if m.Offset < 0 {
		return nil, ErrInvalidCommand
	}
	if err := q.CheckManagement(ctx, cmd, m); err != nil {
		return nil, err
	}
	var raw json.RawMessage
	var err error
	scoped := cmd.SessionID != nil
	switch m.Kind {
	case "options":
		err = q.db.QueryRow(ctx, `SELECT json_build_object(
        'projects',(SELECT coalesce(json_agg(t),'[]') FROM (SELECT id,name FROM projects WHERE workspace_id=$1 AND NOT archived ORDER BY name)t),
        'sessions',(SELECT coalesce(json_agg(t),'[]') FROM (
          SELECT DISTINCT ON(s.actor_id) s.id,s.actor_id,i.provider,coalesce(g.version,0) version,coalesce(g.rights,'[]') rights,coalesce(c.version,0) caller_version,c.enabled
          FROM collaboration_sessions s JOIN agent_instances i ON i.workspace_id=$1 AND i.actor_id=s.actor_id AND i.id=s.profile_id
          LEFT JOIN automation_managers g ON (g.workspace_id,g.project_id,g.actor_id)=(s.workspace_id,s.project_id,s.actor_id)
          LEFT JOIN automation_callers c ON (c.workspace_id,c.project_id,c.actor_id)=(s.workspace_id,s.project_id,s.actor_id) AND c.definition_id=$3 AND c.revision_id=$4
          WHERE s.workspace_id=$1 AND s.project_id=$2 AND (s.ended_at IS NULL OR g.version IS NOT NULL OR c.version IS NOT NULL) ORDER BY s.actor_id,s.ended_at DESC NULLS FIRST,s.started_at DESC)t),
        'interactive_active',EXISTS(SELECT FROM automation_definitions d JOIN automation_revisions v
          ON (v.workspace_id,v.definition_id,v.id)=(d.workspace_id,d.id,d.active)
          WHERE d.workspace_id=$1 AND d.id=$3 AND v.snapshot->'projects' ? $2::uuid::text),
        'interactive',(SELECT coalesce(json_agg(t),'[]') FROM (SELECT d.label,s.actor_id
 `+consentJoins+`JOIN business_access b ON (b.workspace_id,b.device,b.actor,b.profile)=(s.workspace_id,s.device_id,s.actor_id,s.profile_id)
 WHERE c.workspace_id=$1 AND c.project_id=$2 AND NOT a.disabled AND NOT p.archived AND d.revoked_at IS NULL
 AND g.revoked_at IS NULL AND g.expires_at>clock_timestamp() AND g.codex_device AND b.revoked_at IS NULL ORDER BY d.label,s.actor_id)t),
 'devices',(SELECT coalesce(json_agg(t),'[]') FROM (SELECT device_id,model,expires_at FROM assistant_devices WHERE workspace_id=$1 AND project_id=$2 AND revoked_at IS NULL)t),
        'grant',(SELECT json_build_object('version',version,'device_id',device_id,'enabled',enabled,'policy',policy,'until',until_at)
          FROM automation_grants WHERE workspace_id=$1 AND project_id=$2 AND definition_id=$3 AND revision_id=$4))`, w, p, m.ID, m.Revision).Scan(&raw)
		return raw, err
	case "capabilities":
		rights, err := q.ManagementRights(ctx, w, p, actor, cmd.SessionID, m.Access)
		return map[string]any{"rights": rights, "protocol_version": a.Protocol}, err
	case "impact":
		if m.ID == uuid.Nil {
			return nil, ErrInvalidCommand
		}
		return q.automationImpact(ctx, w, p, m.ID)
	case "trace", "runs":
		if m.Ticket == uuid.Nil {
			return nil, ErrInvalidCommand
		}
		return q.TicketRuns(ctx, w, p, m.Ticket, m.Offset)
	case "matches":
		return q.TicketMatches(ctx, w, p, m.Ticket, m.Offset)
	case "history", "pending":
		err = q.db.QueryRow(ctx, `SELECT coalesce(json_agg(t),'[]') FROM (SELECT r.id run_id,r.ticket_id,r.project_id,r.definition_id,r.revision_id,r.created_at,v.snapshot->>'title' title,
 r.progress->>'status' status,r.progress->>'wait_reason' wait_reason,r.progress->>'cursor' cursor,
 (SELECT count(*) FROM automation_events e WHERE e.workspace_id=$1 AND e.project_id=r.project_id AND e.run_id=r.id AND e.effect_id IS NOT NULL) effects
 FROM automation_runs r JOIN automation_revisions v ON (v.workspace_id,v.definition_id,v.id)=(r.workspace_id,r.definition_id,r.revision_id)
 JOIN projects p ON (p.workspace_id,p.id)=(r.workspace_id,r.project_id)
 WHERE r.workspace_id=$1 AND ($2::uuid='00000000-0000-0000-0000-000000000000' OR r.project_id=$2) AND NOT p.archived
 AND ($3::uuid='00000000-0000-0000-0000-000000000000' OR r.definition_id=$3)
 AND (NOT $5::boolean OR r.progress->>'status' NOT IN ('succeeded','plan_ready','failed','cancelled') OR (r.progress->>'status'='cancelled' AND r.progress#>>'{notice,state}' IN ('accepted','uncertain')))
 ORDER BY r.created_at DESC,r.id LIMIT 25 OFFSET $4)t`, w, p, m.ID, m.Offset, m.Kind == "pending").Scan(&raw)
		return raw, err
	case "catalog":
		err = q.db.QueryRow(ctx, `SELECT coalesce(json_agg(t),'[]') FROM (SELECT d.id,d.draft->>'title' title,d.active,d.version,
 (SELECT coalesce(json_agg(v.id ORDER BY v.published_at DESC),'[]') FROM automation_revisions v WHERE v.workspace_id=d.workspace_id AND v.definition_id=d.id) revisions
 FROM automation_definitions d WHERE d.workspace_id=$1 AND ($2::uuid='00000000-0000-0000-0000-000000000000' OR d.draft->'projects' ? $2::uuid::text OR EXISTS(SELECT FROM automation_revisions v WHERE v.workspace_id=$1 AND v.definition_id=d.id AND v.id=d.active AND v.snapshot->'projects' ? $2::uuid::text))
 AND (NOT $3 OR ((d.draft->'projects')-($2::uuid::text)='{}'::jsonb AND NOT EXISTS(SELECT FROM automation_revisions v WHERE v.workspace_id=$1 AND v.definition_id=d.id AND (v.snapshot->'projects')-($2::uuid::text)<>'{}'::jsonb)))
 ORDER BY d.id LIMIT 50 OFFSET $4)t`, w, p, scoped, m.Offset).Scan(&raw)
		return raw, err
	}
	if m.ID == uuid.Nil {
		return nil, ErrInvalidCommand
	}
	if scoped {
		if m.Draft != nil {
			if _, ok := m.Draft.Projects[p.String()]; !ok || len(m.Draft.Projects) != 1 {
				return nil, a.Denied
			}
		}
		var ok bool
		err = q.db.QueryRow(ctx, `SELECT (draft->'projects')-($3::uuid::text)='{}'::jsonb AND NOT EXISTS(
 SELECT FROM automation_revisions WHERE workspace_id=$1 AND definition_id=$2 AND (snapshot->'projects')-($3::uuid::text)<>'{}'::jsonb)
 FROM automation_definitions WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, w, m.ID, p).Scan(&ok)
		if errors.Is(err, pgx.ErrNoRows) && m.Kind == "draft" && m.Version == 0 {
			ok = true
			err = nil
		}
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, a.Denied
		}
	}
	if m.Kind == "preview" {
		return q.preview(ctx, w, actor, m)
	}
	return q.definition(ctx, w, actor, m.DefinitionRequest)
}

type Preview struct {
	Hits    []string
	Current *a.Recipe `json:"current,omitempty"`
	DefinitionView
	Missing, Changes, Expected, Unknown, Entries, ActiveEntries []string
	InFlight                                                    int
}

func entryPoints(r a.Recipe) []string {
	var entries []string
	for id, params := range r.Projects {
		entries = append(entries, id+" · invoke")
		if params.OnLabel != "" {
			entries = append(entries, id+" · +"+params.OnLabel)
			if params.OnCreate {
				entries = append(entries, id+" · create +"+params.OnLabel)
			}
		}
	}
	sort.Strings(entries)
	return entries
}

func (q *Queries) preview(ctx context.Context, w, actor uuid.UUID, m Management) (Preview, error) {
	var out Preview
	req := m.DefinitionRequest
	req.Kind = "get"
	view, err := q.definition(ctx, w, actor, req)
	if err != nil {
		return out, err
	}
	out.DefinitionView = view
	var r a.Recipe
	if view.Draft != nil {
		r = *view.Draft
	} else {
		r = view.Snapshot.Recipe
	}
	if err = r.Validate(); err != nil {
		out.Missing = append(out.Missing, err.Error())
		return out, nil
	}
	if view.Active != nil {
		req.Revision = *view.Active
		active, err := q.definition(ctx, w, actor, req)
		if err != nil {
			return out, err
		}
		out.Current = &active.Snapshot.Recipe
		out.ActiveEntries = entryPoints(*out.Current)
		if r.Title != active.Snapshot.Title {
			out.Changes = append(out.Changes, "title")
		}
		if !reflect.DeepEqual(r.Steps, active.Snapshot.Steps) {
			out.Changes = append(out.Changes, "steps")
		}
		if !reflect.DeepEqual(r.Projects, active.Snapshot.Projects) || r.DefaultLabel != active.Snapshot.DefaultLabel {
			out.Changes = append(out.Changes, "projects")
		}
		if r.Exclusive != active.Snapshot.Exclusive && !r.Planning() {
			out.Changes = append(out.Changes, "exclusive_group")
		}
	} else {
		out.Changes = append(out.Changes, "initial")
	}
	writable := false
	for id, params := range r.Projects {
		if m.SampleLabel == "" && !m.SampleCreate || m.SampleLabel != "" && params.OnLabel == m.SampleLabel && (!m.SampleCreate || params.OnCreate) {
			writable = writable || params.Mode != "suggest"
			out.Hits = append(out.Hits, id)
		}
	}
	out.Entries = entryPoints(r)
	sort.Strings(out.Hits)
	for _, op := range r.Steps {
		if op.Prompt != uuid.Nil || op.Combo != uuid.Nil {
			out.Unknown = append(out.Unknown, op.ID+" · "+op.Kind)
		}
		if writable && (op.Kind == "label" || op.Kind == "create" || op.Kind == "notify") {
			out.Expected = append(out.Expected, op.ID+" · "+op.Kind)
		}
	}
	err = q.db.QueryRow(ctx, `SELECT count(*) FROM automation_runs WHERE workspace_id=$1 AND definition_id=$2 AND progress->>'status' NOT IN ('succeeded','plan_ready','failed','cancelled')`, w, m.ID).Scan(&out.InFlight)
	if err != nil {
		return out, err
	}
	req = m.DefinitionRequest
	req.Kind = "simulate"
	result, err := q.definition(ctx, w, actor, req)
	var invalid InvalidDefinition
	if errors.As(err, &invalid) {
		out.Missing = append(out.Missing, invalid.Error())
		return out, nil
	}
	if err == nil {
		if view.Active != nil {
			active, e := q.definition(ctx, w, actor, DefinitionRequest{Kind: "get", ID: m.ID, Revision: *view.Active})
			if e != nil {
				return out, e
			}
			if !reflect.DeepEqual(active.Snapshot.Sources, result.Snapshot.Sources) {
				out.Changes = append(out.Changes, "sources")
			}
		}
		out.DefinitionView = result
	}
	return out, err
}
