package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
)

// businessScopes is the existing project protocol's projection of an explicit
// workspace decision. Its inverse is deliberately undefined.
func businessScopes() []authority.Scope {
	return []authority.Scope{authority.Read, authority.PlanWrite, authority.Claim, authority.ExecutionStart,
		authority.ExecutionReport, authority.ExecutionComplete, authority.VaultManage, authority.CalendarRead,
		authority.CalendarWrite, authority.SpecPublish, authority.InstructionPublish, authority.ProjectManage, authority.ReviewWrite}
}
func permanent() time.Time { return time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC) }

func (g Grants) enableBusiness(ctx context.Context, tx pgx.Tx, owner, device, profile, actor uuid.UUID) error {
	tag, err := tx.Exec(ctx, `INSERT INTO business_access(workspace_id,device,profile,actor,owner_session)
 VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, g.Workspace, device, profile, actor, owner)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrGrant
	}
	return g.accessEvent(ctx, tx, owner, device, map[string]any{"Action": "business", "Actor": actor, "Enabled": true})
}

// Convert only the live consent grants of this exact device and actor.
// A revoked registration is terminal. A subsequent enrollment has fresh keys.
func (g Grants) changeBusiness(ctx context.Context, tx pgx.Tx, owner uuid.UUID, in AccessEdit) error {
	w, d := g.Workspace, in.Device
	if in.Session == uuid.Nil || len(in.Merge) > 0 || len(in.Changes) > 0 || in.Label != "" || in.RevokeDevice {
		return ErrGrant
	}
	if !*in.Business {
		// Vault sync takes the pair lock before inspecting device access.
		if _, err := tx.Exec(ctx, "SELECT device FROM vault_pairs WHERE workspace_id=$1 AND device=$2 FOR UPDATE", w, d); err != nil {
			return err
		}
	}
	var actor, profile uuid.UUID
	selection := consentForDevice
	if !*in.Business {
		// Revocation must also work if the last project was archived.
		selection = consentJoins + " WHERE c.workspace_id=$1 AND c.device=$2 AND d.revoked_at IS NULL"
	}
	err := tx.QueryRow(ctx, `SELECT s.actor_id,s.profile_id`+selection+`
 AND s.id=$3 AND g.codex_device FOR UPDATE OF d`, w, d, in.Session).Scan(&actor, &profile)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "DELETE FROM agent_access_pending WHERE workspace_id=$1 AND device=$2", w, d); err != nil {
		return err
	}
	if !*in.Business {
		if _, err = tx.Exec(ctx, "DELETE FROM business_pickup WHERE workspace_id=$1 AND device=$2", w, d); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE business_access SET revoked_at=clock_timestamp()
 WHERE workspace_id=$1 AND device=$2 AND actor=$3 AND revoked_at IS NULL`, w, d, actor)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrGrant
		}
		if _, err = tx.Exec(ctx, `UPDATE agent_grants g SET revoked_at=clock_timestamp()
 FROM collaboration_sessions s WHERE (s.workspace_id,s.project_id,s.id)=(g.workspace_id,g.project_id,g.session_id)
 AND s.workspace_id=$1 AND s.device_id=$2 AND s.actor_id=$3 AND g.revoked_at IS NULL`, w, d, actor); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE consent_projects SET memory_hash=NULL WHERE workspace_id=$1 AND device=$2`, w, d); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE vault_pairs SET revoked=true,code_hash=NULL WHERE workspace_id=$1 AND device=$2`, w, d); err != nil {
			return err
		}
		return g.accessEvent(ctx, tx, owner, d, map[string]any{"Action": "business", "Actor": actor, "Enabled": false})
	}
	if err = g.enableBusiness(ctx, tx, owner, d, profile, actor); err != nil {
		return err
	}
	// Invalidate all non-consent legacy paths. Never upgrade a transient session.
	if _, err = tx.Exec(ctx, `UPDATE agent_grants g SET revoked_at=clock_timestamp()
 FROM collaboration_sessions s WHERE (s.workspace_id,s.project_id,s.id)=(g.workspace_id,g.project_id,g.session_id)
 AND s.workspace_id=$1 AND s.device_id=$2 AND s.actor_id=$3 AND g.revoked_at IS NULL
 AND NOT EXISTS(SELECT FROM consent_projects c WHERE c.workspace_id=g.workspace_id AND c.grant_id=g.id AND c.device=$2 AND g.codex_device)`, w, d, actor); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT g.id`+consentJoins+` WHERE c.workspace_id=$1 AND c.device=$2 AND s.actor_id=$3
 AND g.codex_device AND g.revoked_at IS NULL AND g.expires_at>clock_timestamp() FOR UPDATE OF g`, w, d, actor)
	if err != nil {
		return err
	}
	grants, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	if len(grants) == 0 {
		return ErrGrant
	}
	scopes := append(businessScopes(), authority.ProjectCreate)
	for _, grant := range grants {
		if err = g.accessEvent(ctx, tx, owner, d, AccessChange{Device: d, Grant: grant, Scopes: scopes, Expires: permanent(), Memory: true}); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE agent_grants SET scopes=$3,expires_at=$4 WHERE workspace_id=$1 AND id=$2`, w, grant, scopes, permanent()); err != nil {
			return err
		}
	}
	return nil
}

// The project creation path is intentionally irrelevant: an authorized
// installation can discover projects created by the web UI or another client.
// Never turn an individual, previously revoked grant back on.
const missingBusinessProjects = `SELECT p.id FROM projects p
 WHERE p.workspace_id=$1 AND NOT p.archived AND NOT EXISTS (
 SELECT FROM consent_projects cp JOIN agent_grants ag ON (ag.workspace_id,ag.id)=(cp.workspace_id,cp.grant_id)
 WHERE cp.workspace_id=$1 AND cp.device=$2 AND cp.project_id=p.id
 AND ag.revoked_at IS NULL AND ag.expires_at>clock_timestamp())`

// A separate product key is issued only via its own project's authenticated
// grant or together with a newly provisioned project.
type pendingAccess struct {
	Selection AccessChange
	Owner     uuid.UUID
}

func businessDeltas(ctx context.Context, tx pgx.Tx, w, d, p, actor, anchor uuid.UUID) ([]pendingAccess, error) {
	var owner uuid.UUID
	var needsProduct bool
	err := tx.QueryRow(ctx, `SELECT b.owner_session, c.memory_hash IS NULL OR NOT EXISTS(
 SELECT FROM vault_pairs vp WHERE vp.workspace_id=$1 AND vp.device=$2)
 FROM business_access b JOIN consent_projects c ON (c.workspace_id,c.device)=(b.workspace_id,b.device)
 WHERE b.workspace_id=$1 AND b.device=$2 AND b.actor=$3 AND c.grant_id=$4 AND b.revoked_at IS NULL`, w, d, actor, anchor).Scan(&owner, &needsProduct)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, missingBusinessProjects+" ORDER BY p.id", w, d)
	if err != nil {
		return nil, err
	}
	projects, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	if needsProduct {
		projects = append(projects, p)
	}
	out := make([]pendingAccess, 0, len(projects))
	for _, project := range projects {
		c := AccessChange{Project: project, Device: d, Anchor: anchor, Memory: true, Scopes: append(businessScopes(), authority.ProjectCreate), Expires: permanent()}
		if p == project {
			c.Grant = anchor
		}
		out = append(out, pendingAccess{c, owner})
	}
	return out, nil
}

// BusinessStatus is derived from the particular grant, never a provider name.
func (g Grants) BusinessStatus(ctx context.Context, d, actor, grant uuid.UUID) (enabled, pending bool, err error) {
	err = g.Pool.QueryRow(ctx, `SELECT true,EXISTS(SELECT FROM business_pickup r WHERE r.workspace_id=$1 AND r.device=$2 AND r.anchor=$4) OR c.memory_hash IS NULL OR NOT EXISTS(SELECT FROM vault_pairs v WHERE v.workspace_id=$1 AND v.device=$2) OR EXISTS (`+missingBusinessProjects+`)
 FROM business_access b JOIN consent_projects c ON (c.workspace_id,c.device)=(b.workspace_id,b.device)
 WHERE b.workspace_id=$1 AND b.device=$2 AND b.actor=$3 AND c.grant_id=$4 AND b.revoked_at IS NULL`, g.Workspace, d, actor, grant).Scan(&enabled, &pending)
	if err == pgx.ErrNoRows {
		err = nil
	}
	return
}

// HasBusinessAccess tests the exact registration and its current project
// projection. Callers authorize the operation and resolve the native session
// separately. Keep the decision locked through a protected transaction.
func (q *Queries) HasBusinessAccess(ctx context.Context, workspace, device, actor, grant uuid.UUID) (bool, error) {
	var allowed bool
	err := q.db.QueryRow(ctx, `SELECT true`+consentJoins+`
 JOIN business_access b ON (b.workspace_id,b.device,b.actor,b.profile)=(s.workspace_id,s.device_id,s.actor_id,s.profile_id)`+deviceFilter+`
 AND b.revoked_at IS NULL AND s.actor_id=$3 AND g.id=$4 AND g.codex_device FOR SHARE OF b,g,d,a,p`, workspace, device, actor, grant).Scan(&allowed)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	return allowed, err
}
