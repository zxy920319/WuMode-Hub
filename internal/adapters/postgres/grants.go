package postgres

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
)

// DeviceKeys is backed by secretfiles.Runtime in the server.
type DeviceKeys interface {
	Digest(string) ([32]byte, error)
}

type Grants struct {
	Owners
	Keys    DeviceKeys
	consume func(pgx.Tx) error
}

type GrantRequest struct {
	CodexDevice bool              `json:"codex_device,omitempty"`
	Project     uuid.UUID         `json:"project_id"`
	Session     uuid.UUID         `json:"session_id"`
	Scopes      []authority.Scope `json:"scopes"`
	Expires     time.Time         `json:"expires_at"`
}

var ErrGrant = errors.New("invalid grant")

func (g Grants) ownerChange(ctx context.Context, owner uuid.UUID, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, g.Pool, func(tx pgx.Tx) error {
		var ok bool
		err := tx.QueryRow(ctx, `SELECT true FROM owner_sessions WHERE workspace_id=$1 AND id=$2
 AND revoked_at IS NULL AND expires_at>clock_timestamp() FOR SHARE`, g.Workspace, owner).Scan(&ok)
		if err != nil {
			return err
		}
		if g.consume != nil {
			if err := g.consume(tx); err != nil {
				return err
			}
		}
		return fn(tx)
	})
}

func (g Grants) Issue(ctx context.Context, owner uuid.UUID, in GrantRequest) (uuid.UUID, string, error) {
	seen := map[authority.Scope]bool{}
	scopes := []string{}
	for _, s := range in.Scopes {
		switch s {
		case authority.Read, authority.PlanWrite, authority.Claim, authority.ExecutionStart, authority.ExecutionReport, authority.ExecutionComplete, authority.ProjectCreate, authority.InstructionPublish, authority.SpecPublish, authority.VaultManage, authority.CalendarRead, authority.CalendarWrite, authority.ProjectManage, authority.ReviewWrite:
		default:
			return uuid.Nil, "", ErrGrant
		}
		if seen[s] {
			return uuid.Nil, "", ErrGrant
		}
		seen[s] = true
		scopes = append(scopes, string(s))
	}
	if in.CodexDevice && in.Expires.IsZero() {
		in.Expires = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
	}
	if !seen[authority.Read] || !in.Expires.After(time.Now()) || in.Session == uuid.Nil || in.Project == uuid.Nil || g.Keys == nil {
		return uuid.Nil, "", ErrGrant
	}
	var raw [32]byte
	rand.Read(raw[:])
	token := "wu2_" + hex.EncodeToString(raw[:])
	digest, err := g.Keys.Digest(token)
	if err != nil {
		return uuid.Nil, "", err
	}
	id := uuid.New()
	err = g.ownerChange(ctx, owner, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT id FROM workspaces WHERE id=$1 FOR NO KEY UPDATE", g.Workspace); err != nil {
			return err
		}
		_, err := New(tx).lockLiveSession(ctx, lockLiveSessionParams{WorkspaceID: g.Workspace, ProjectID: in.Project, ID: in.Session})
		if err != nil {
			return err
		}
		var converted bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM business_access b JOIN collaboration_sessions s
 ON (s.workspace_id,s.actor_id)=(b.workspace_id,b.actor) WHERE s.workspace_id=$1 AND s.project_id=$2 AND s.id=$3)`, g.Workspace, in.Project, in.Session).Scan(&converted); err != nil {
			return err
		}
		if converted {
			return ErrGrant
		}
		if in.CodexDevice {
			var ok bool
			if err = tx.QueryRow(ctx, `SELECT i.provider='codex' FROM collaboration_sessions s
 JOIN agent_instances i ON (i.workspace_id,i.device_id,i.id)=(s.workspace_id,s.device_id,s.profile_id)
 WHERE s.workspace_id=$1 AND s.project_id=$2 AND s.id=$3`, g.Workspace, in.Project, in.Session).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return ErrGrant
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO agent_grants(workspace_id,id,project_id,session_id,verifier,scopes,issued_by,expires_at,codex_device)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, g.Workspace, id, in.Project, in.Session, digest[:], scopes, owner, in.Expires, in.CodexDevice)
		if err != nil {
			return err
		}
		return g.record(ctx, tx, id, owner, "issue", "", authority.Allowed)
	})
	if err != nil {
		return uuid.Nil, "", err
	}
	return id, token, nil
}

func (g Grants) RevokeGrant(ctx context.Context, owner, id uuid.UUID) error {
	return g.ownerChange(ctx, owner, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT id FROM workspaces WHERE id=$1 FOR NO KEY UPDATE", g.Workspace); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "UPDATE agent_grants SET revoked_at=clock_timestamp() WHERE workspace_id=$1 AND id=$2 AND revoked_at IS NULL AND NOT EXISTS (SELECT FROM business_access b JOIN consent_projects c USING(workspace_id,device) WHERE b.workspace_id=$1 AND c.grant_id=$2)", g.Workspace, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		return g.record(ctx, tx, id, owner, "revoke", "", authority.Allowed)
	})
}

func (g Grants) record(ctx context.Context, tx pgx.Tx, id, owner uuid.UUID, action string, scope authority.Scope, decision authority.Decision) error {
	_, err := tx.Exec(ctx, `INSERT INTO agent_grant_audit(workspace_id,grant_id,owner_session,action,scope,decision)
 VALUES ($1,NULLIF($2::uuid,$7),NULLIF($3::uuid,$7),$4,$5,$6)`, g.Workspace, id, owner, action, string(scope), string(decision), uuid.Nil)
	return err
}

// Authorize checks one project-bound capability on every call, including retries.
// Operations and their target IDs come from server routing, never a requested scope.
func (g Grants) Authorize(ctx context.Context, token string, op authority.Operation) (authority.Identity, authority.Decision, error) {
	id, decision, err := g.AuthorizeNative(ctx, token, op, "")
	return id.Identity, decision, err
}

type SessionAccess struct {
	authority.Identity
	Shared bool
	Grant  uuid.UUID
}

// Resolve a native thread only after checking the project and requested scope.
// Session creation and the audit record commit together under the grant lock.
func (g Grants) AuthorizeNative(ctx context.Context, token string, op authority.Operation, native string) (SessionAccess, authority.Decision, error) {
	var identity authority.Identity
	var shared bool
	var grant uuid.UUID
	decision := authority.Unauthenticated
	err := pgx.BeginFunc(ctx, g.Pool, func(tx pgx.Tx) error {
		var err error
		identity, grant, err = g.lookup(ctx, tx, token)
		if err == nil {
			decision = authority.Decide(identity, op, time.Now())
		} else if !errors.Is(err, authority.ErrUnknownCredential) {
			return err
		}
		var resolved *uuid.UUID
		if decision == authority.Allowed && native != "" {
			var sid uuid.UUID
			sid, shared, err = g.resolveThread(ctx, tx, grant, native)
			if errors.Is(err, pgx.ErrNoRows) {
				decision = authority.Forbidden
			} else if err != nil {
				return err
			} else {
				identity.SessionID = sid.String()
				resolved = &sid
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO agent_grant_audit(workspace_id,grant_id,action,scope,decision,resolved_session_id)
 VALUES($1,NULLIF($2::uuid,$3),'authorize',$4,$5,$6)`, g.Workspace, grant, uuid.Nil, string(op.Scope), string(decision), resolved)
		return err
	})
	if err != nil {
		return SessionAccess{}, authority.Unauthenticated, err
	}
	if decision != authority.Allowed {
		return SessionAccess{}, decision, nil
	}
	return SessionAccess{identity, shared, grant}, decision, nil
}

// LockTicketProject protects the active project through the ticket mutation.
// Management operations acquire their own project locks, including restore.
func (q *Queries) LockTicketProject(ctx context.Context, workspace, project uuid.UUID, groupCompletion bool) error {
	var locked uuid.UUID
	lock := "FOR SHARE"
	if groupCompletion {
		// CloseGroups serializes membership. Avoid upgrading two shared locks.
		lock = "FOR UPDATE"
	}
	return q.db.QueryRow(ctx, "SELECT id FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived "+lock, workspace, project).Scan(&locked)
}

// RecheckRemoteWrite runs after any wait for a request receipt. Keep the
// grant, device and actor locked through the mutation. Check the resolved
// session as well: a shared credential can outlive individual conversations.
func (g Grants) RecheckRemoteWrite(ctx context.Context, q *Queries, token string, op authority.Operation, expected, project, session uuid.UUID, extra ...authority.Scope) error {
	identity, grant, err := g.lookup(ctx, q.db, token)
	if err != nil {
		return err
	}
	if grant != expected || identity.BoundProjectID != project.String() || authority.Decide(identity, op, time.Now()) != authority.Allowed {
		return pgx.ErrNoRows
	}
	if _, err := q.lockLiveSession(ctx, lockLiveSessionParams{WorkspaceID: g.Workspace, ProjectID: project, ID: session}); err != nil {
		return err
	}
	// The rows are locked, but time can advance while waiting on the session.
	if !time.Now().Before(identity.ExpiresAt) {
		return pgx.ErrNoRows
	}
	for _, scope := range extra {
		op.Scope = scope
		if authority.Decide(identity, op, time.Now()) != authority.Allowed {
			return pgx.ErrNoRows
		}
	}
	return nil
}

func (g Grants) lookup(ctx context.Context, tx DBTX, token string) (authority.Identity, uuid.UUID, error) {
	var identity authority.Identity
	var grant uuid.UUID
	if g.Keys == nil {
		return identity, grant, authority.ErrUnknownCredential
	}
	digest, err := g.Keys.Digest(token)
	if err != nil {
		return identity, grant, err
	}
	var actor, project, session uuid.UUID
	var scopes []string
	err = tx.QueryRow(ctx, `SELECT g.id,s.actor_id,g.project_id,g.session_id,g.scopes,g.expires_at,
 g.revoked_at IS NOT NULL OR d.revoked_at IS NOT NULL OR (NOT g.codex_device AND s.ended_at IS NOT NULL) OR g.expires_at<=clock_timestamp(), a.disabled
 FROM agent_grants g JOIN collaboration_sessions s ON (s.workspace_id,s.project_id,s.id)=(g.workspace_id,g.project_id,g.session_id)
 JOIN execution_devices d ON (d.workspace_id,d.id)=(s.workspace_id,s.device_id)
 JOIN actors a ON (a.workspace_id,a.id)=(s.workspace_id,s.actor_id)
 WHERE g.workspace_id=$1 AND g.verifier=$2 AND s.binding_id IS NOT NULL AND a.role='agent' FOR SHARE`, g.Workspace, digest[:]).Scan(&grant, &actor, &project, &session, &scopes, &identity.ExpiresAt, &identity.Revoked, &identity.Disabled)

	if errors.Is(err, pgx.ErrNoRows) {
		return identity, grant, authority.ErrUnknownCredential
	}
	if err != nil {
		return identity, grant, err
	}
	identity.ActorID = actor.String()
	identity.Role = authority.Agent
	identity.WorkspaceID = g.Workspace.String()
	identity.SessionID = session.String()
	identity.BoundProjectID = project.String()
	identity.WorkspaceScopes = map[authority.Scope]bool{}
	permissions := map[authority.Scope]bool{}
	for _, s := range scopes {
		if authority.Scope(s) == authority.ProjectCreate {
			identity.WorkspaceScopes[authority.ProjectCreate] = true
		} else {
			permissions[authority.Scope(s)] = true
		}
	}
	identity.ProjectScopes = map[string]map[authority.Scope]bool{project.String(): permissions}

	return identity, grant, nil
}

func (g Grants) RevokeDevice(ctx context.Context, owner, id uuid.UUID) error {
	return g.ownerChange(ctx, owner, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE execution_devices SET revoked_at=clock_timestamp() WHERE workspace_id=$1 AND id=$2 AND revoked_at IS NULL", g.Workspace, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		_, err = tx.Exec(ctx, `INSERT INTO agent_grant_audit(workspace_id,device_id,owner_session,action,scope,decision)
 VALUES ($1,$2,$3,'revoke_device','','ALLOWED')`, g.Workspace, id, owner)
		return err
	})
}
