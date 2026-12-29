package postgres

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type Enrollment struct {
	Project  uuid.UUID `json:"project_id"`
	Label    string    `json:"label"`
	Profile  string    `json:"profile"`
	Native   string    `json:"native_id"`
	Path     string    `json:"local_path"`
	Branch   string    `json:"branch"`
	Worktree bool      `json:"worktree"`
}

// EnrollCodex creates an independent principal without issuing credentials.
// The server stores the checkout verbatim and never accesses it.
func (g Grants) EnrollCodex(ctx context.Context, owner uuid.UUID, in Enrollment) (uuid.UUID, error) {
	id, err := uuid.Parse(in.Native)
	if in.Project == uuid.Nil || err != nil || id == uuid.Nil || id.String() != in.Native {
		return uuid.Nil, ErrGrant
	}
	for _, v := range []string{in.Label, in.Profile, in.Path, in.Branch} {
		if strings.TrimSpace(v) == "" || strings.ContainsAny(v, "\r\n\x00") {
			return uuid.Nil, ErrGrant
		}
	}
	if len(in.Label) > 160 || len(in.Profile) > 160 || len(in.Branch) > 512 || len(in.Path) > 2048 {
		return uuid.Nil, ErrGrant
	}
	w := g.Workspace
	actor, device, profile, binding, session := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	err = g.ownerChange(ctx, owner, func(tx pgx.Tx) error {
		var project uuid.UUID
		if err := tx.QueryRow(ctx, "SELECT id FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived FOR SHARE", w, in.Project).Scan(&project); err != nil {
			return err
		}
		q := New(tx)
		if _, err := q.CreateActor(ctx, CreateActorParams{WorkspaceID: w, ID: actor, Role: "agent"}); err != nil {
			return err
		}
		if _, err := q.RegisterDevice(ctx, RegisterDeviceParams{WorkspaceID: w, ID: device, Label: in.Label, PublicID: uuid.New()}); err != nil {
			return err
		}
		if _, err := q.RegisterAgentInstance(ctx, RegisterAgentInstanceParams{WorkspaceID: w, DeviceID: device, ID: profile, ActorID: actor, Provider: "codex", ProfileLabel: in.Profile}); err != nil {
			return err
		}
		if _, err := q.BindWorkspace(ctx, BindWorkspaceParams{WorkspaceID: w, ProjectID: project, DeviceID: device, ID: binding, LocalPath: in.Path, Branch: in.Branch, Worktree: in.Worktree}); err != nil {
			return err
		}
		_, err := q.RegisterSession(ctx, RegisterSessionParams{WorkspaceID: w, ProjectID: project, DeviceID: device, ProfileID: profile, BindingID: binding, ID: session, ActorID: actor, NativeID: in.Native})
		return err
	})
	if err != nil {
		return uuid.Nil, err
	}
	return device, nil
}

type ProjectOption struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Key  string    `json:"key"`
}
type DeviceOption struct {
	Previous        string    `json:"previous_access,omitempty"`
	BusinessRevoked bool      `json:"business_revoked"`
	Business        bool      `json:"business_access"`
	Actor           uuid.UUID `json:"actor_id"`
	Manager         uuid.UUID `json:"manager"`
	Unified         bool      `json:"unified"`
	Ended           bool      `json:"ended"`
	ID              uuid.UUID `json:"id"`
	Session         uuid.UUID `json:"session_id"`
	Project         uuid.UUID `json:"project_id"`
	Label           string    `json:"label"`
	Provider        string    `json:"provider"`
	Profile         string    `json:"profile"`
	Native          string    `json:"native_id"`
	Branch          string    `json:"branch"`
	Path            string    `json:"local_path"`
}
type GrantOption struct {
	Unified bool      `json:"unified_device"`
	Memory  bool      `json:"memory_read"`
	Shared  bool      `json:"codex_device"`
	ID      uuid.UUID `json:"id"`
	Session uuid.UUID `json:"session_id"`
	Scopes  []string  `json:"scopes"`
	Expires time.Time `json:"expires_at"`
}
type DeviceSettings struct {
	Workspace         uuid.UUID        `json:"workspace_id"`
	BusinessSupported bool             `json:"business_supported"`
	Revision          int64            `json:"revision"`
	Pending           []AccessChange   `json:"pending"`
	Activity          []AccessActivity `json:"activity"`
	Projects          []ProjectOption  `json:"projects"`
	Devices           []DeviceOption   `json:"devices"`
	Grants            []GrantOption    `json:"grants"`
	CanIssue          bool             `json:"can_issue"`
}

func (g Grants) Settings(ctx context.Context) (DeviceSettings, error) {
	var out DeviceSettings
	out.Workspace = g.Workspace
	out.CanIssue = g.Keys != nil
	out.BusinessSupported = true
	err := pgx.BeginTxFunc(ctx, g.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		out.Projects, err = QueryRows(ctx, tx, pgx.RowToStructByPos[ProjectOption], "SELECT id,name,project_key FROM projects WHERE workspace_id=$1 AND NOT archived ORDER BY project_key", g.Workspace)
		if err != nil {
			return err
		}
		out.Devices, err = QueryRows(ctx, tx, pgx.RowToStructByPos[DeviceOption], `WITH agent_sessions AS MATERIALIZED (
 SELECT s.workspace_id,s.device_id,s.actor_id,s.id,s.project_id,s.profile_id,s.binding_id,s.ended_at,s.native_id,s.started_at,
        ba.revoked_at IS NOT NULL AS revoked,ba.device IS NOT NULL AND ba.revoked_at IS NULL AS authorized
 FROM collaboration_sessions s
 JOIN actors a ON (a.workspace_id,a.id)=(s.workspace_id,s.actor_id)
 LEFT JOIN business_access ba ON (ba.workspace_id,ba.device,ba.actor)=(s.workspace_id,s.device_id,s.actor_id)
 WHERE s.workspace_id=$1 AND NOT a.disabled AND a.role='agent'
)
SELECT coalesce(latest.state,''),s.revoked,s.authorized,s.actor_id,coalesce(d.managed_by,d.id),
 EXISTS(SELECT FROM device_consents dc WHERE dc.workspace_id=d.workspace_id AND dc.device=d.id),
 s.ended_at IS NOT NULL,d.id,s.id,s.project_id,d.label,i.provider,i.profile_label,s.native_id,b.branch,b.local_path
 FROM agent_sessions s JOIN execution_devices d ON (d.workspace_id,d.id)=(s.workspace_id,s.device_id)
 JOIN agent_instances i ON (i.workspace_id,i.device_id,i.id)=(s.workspace_id,s.device_id,s.profile_id)
 JOIN workspace_bindings b ON (b.workspace_id,b.project_id,b.device_id,b.id)=(s.workspace_id,s.project_id,s.device_id,s.binding_id)
 LEFT JOIN (
   SELECT DISTINCT ON (project_id,session_id) project_id,session_id,
     CASE WHEN revoked_at IS NOT NULL THEN 'revoked' WHEN expires_at<=now() THEN 'expired' ELSE '' END AS state
   FROM agent_grants WHERE workspace_id=$1 ORDER BY project_id,session_id,issued_at DESC
 ) latest ON (latest.project_id,latest.session_id)=(s.project_id,s.id)
 WHERE d.workspace_id=$1 AND d.revoked_at IS NULL
 AND (s.ended_at IS NULL OR (s.project_id,s.id) IN (
   SELECT project_id,session_id FROM agent_grants WHERE workspace_id=$1 AND codex_device AND revoked_at IS NULL AND expires_at>now()))
 ORDER BY d.label,d.id,s.started_at`, g.Workspace)
		if err != nil {
			return err
		}
		out.Grants, err = QueryRows(ctx, tx, pgx.RowToStructByPos[GrantOption], `SELECT EXISTS(SELECT FROM consent_projects c WHERE c.workspace_id=g.workspace_id AND c.grant_id=g.id),EXISTS(SELECT FROM consent_projects c WHERE c.workspace_id=g.workspace_id AND c.grant_id=g.id AND c.memory_hash IS NOT NULL),g.codex_device,g.id,g.session_id,g.scopes,g.expires_at FROM agent_grants g
 JOIN collaboration_sessions s ON (s.workspace_id,s.project_id,s.id)=(g.workspace_id,g.project_id,g.session_id)
 JOIN execution_devices d ON (d.workspace_id,d.id)=(s.workspace_id,s.device_id)
 JOIN actors a ON (a.workspace_id,a.id)=(s.workspace_id,s.actor_id)
 WHERE g.workspace_id=$1 AND d.revoked_at IS NULL AND NOT a.disabled AND (g.codex_device OR s.ended_at IS NULL) AND g.revoked_at IS NULL AND g.expires_at>now() ORDER BY g.issued_at DESC`, g.Workspace)
		if err != nil {
			return err
		}
		return g.accessDetails(ctx, tx, &out)
	})
	return out, err
}
