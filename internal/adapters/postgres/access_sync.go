package postgres

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"slices"

	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
)

// SyncAccess redeems only deltas explicitly addressed to this live grant.
// No device alias participates in authentication.
func (g Grants) SyncAccess(ctx context.Context, token string, d, p uuid.UUID) (DeviceBundle, error) {
	return g.syncAccess(ctx, token, d, p, uuid.Nil, uuid.Nil)
}

// PickupBusinessAccess binds both recovery and acknowledgment to a live
// conversation on the exact business registration. Legacy clients keep P13.
func (g Grants) PickupBusinessAccess(ctx context.Context, token string, d, p, native, ack uuid.UUID) (DeviceBundle, error) {
	if native == uuid.Nil {
		return DeviceBundle{}, ErrGrant
	}
	return g.syncAccess(ctx, token, d, p, native, ack)
}

func (g Grants) syncAccess(ctx context.Context, token string, d, p, native, ack uuid.UUID) (DeviceBundle, error) {
	w := g.Workspace
	out := DeviceBundle{Device: d, Hub: map[uuid.UUID]string{}, Memory: map[uuid.UUID]string{}}
	if g.Keys == nil || d == uuid.Nil || p == uuid.Nil {
		return DeviceBundle{}, ErrGrant
	}
	err := pgx.BeginFunc(ctx, g.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT id FROM workspaces WHERE id=$1 FOR NO KEY UPDATE", w); err != nil {
			return err
		}
		identity, anchor, err := g.lookup(ctx, tx, token)
		if err != nil || identity.Revoked || identity.Disabled || identity.BoundProjectID != p.String() {
			return ErrGrant
		}
		var actor, profile uuid.UUID
		var path, branch string
		if err := tx.QueryRow(ctx, `SELECT s.actor_id,s.profile_id,b.local_path,b.branch`+consentJoins+" JOIN workspace_bindings b ON (b.workspace_id,b.project_id,b.device_id,b.id)=(s.workspace_id,s.project_id,s.device_id,s.binding_id) "+liveFilter+
			" AND g.id=$4 AND g.codex_device FOR SHARE", w, d, p, anchor).Scan(&actor, &profile, &path, &branch); err != nil {
			return err
		}
		if native != uuid.Nil {
			sid, shared, err := g.resolveThread(ctx, tx, anchor, native.String())
			if err != nil {
				return err
			}
			if !shared {
				return ErrGrant
			}
			var owner uuid.UUID
			if err := tx.QueryRow(ctx, "SELECT owner_session FROM business_access WHERE workspace_id=$1 AND device=$2 AND actor=$3 AND profile=$4 AND revoked_at IS NULL FOR SHARE", w, d, actor, profile).Scan(&owner); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO agent_grant_audit(workspace_id,grant_id,action,scope,decision,resolved_session_id)
 VALUES($1,$2,'authorize',$3,$4,$5)`, w, anchor, authority.Read, authority.Allowed, sid); err != nil {
				return err
			}
			if ack != uuid.Nil {
				_, err := tx.Exec(ctx, "DELETE FROM business_pickup WHERE workspace_id=$1 AND device=$2 AND anchor=$3 AND receipt=$4", w, d, anchor, ack)
				return err
			}
			if found, err := g.recoverPickup(ctx, tx, token, anchor, &out); found || err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `SELECT selection,owner_session FROM agent_access_pending WHERE workspace_id=$1 AND device=$2 AND anchor=$3 AND expires>clock_timestamp() FOR UPDATE`, w, d, anchor)
		if err != nil {
			return err
		}
		items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[pendingAccess])
		if err != nil {
			return err
		}
		deltas, err := businessDeltas(ctx, tx, w, d, p, actor, anchor)
		if err != nil {
			return err
		}
		legacyCount := len(items)
		items = append(items, deltas...)
		q := New(tx)
		for i, it := range items {
			c, owner := it.Selection, it.Owner
			project, gid := c.Project, c.Grant
			if c.Device != d || c.Anchor != anchor || !c.Expires.After(time.Now()) {
				return ErrGrant
			}
			var locked uuid.UUID
			if err := tx.QueryRow(ctx, "SELECT id FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived FOR SHARE", w, project).Scan(&locked); err != nil {
				return err
			}
			if gid == uuid.Nil {
				binding, sid := uuid.New(), uuid.New()
				gid = uuid.New()
				if _, err := q.BindWorkspace(ctx, BindWorkspaceParams{WorkspaceID: w, ProjectID: project, DeviceID: d, ID: binding, LocalPath: path, Branch: branch}); err != nil {
					return err
				}
				if _, err := q.RegisterSession(ctx, RegisterSessionParams{WorkspaceID: w, ProjectID: project, DeviceID: d, ProfileID: profile, BindingID: binding, ID: sid, ActorID: actor, NativeID: uuid.NewString()}); err != nil {
					return err
				}
				var raw [32]byte
				rand.Read(raw[:])
				secret := "wu2_" + hex.EncodeToString(raw[:])
				digest, err := g.Keys.Digest(secret)
				if err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `INSERT INTO agent_grants(workspace_id,id,project_id,session_id,verifier,scopes,issued_by,expires_at,codex_device)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,true)`, w, gid, project, sid, digest[:], c.Scopes, owner, c.Expires); err != nil {
					return err
				}
				if err := g.record(ctx, tx, gid, owner, "issue", "", authority.Allowed); err != nil {
					return err
				}
				tag, err := tx.Exec(ctx, `INSERT INTO consent_projects(workspace_id,device,project_id,grant_id) VALUES($1,$2,$3,$4)
 ON CONFLICT(workspace_id,device,project_id) DO UPDATE SET grant_id=excluded.grant_id,memory_hash=NULL
 WHERE EXISTS(SELECT FROM agent_grants old WHERE old.workspace_id=$1 AND old.id=consent_projects.grant_id AND (old.revoked_at IS NOT NULL OR old.expires_at<=clock_timestamp()))`, w, d, project, gid)
				if err != nil {
					return err
				}
				if tag.RowsAffected() != 1 {
					return ErrGrant
				}
				out.Hub[project] = secret
			} else if gid != anchor || project != p {
				return ErrGrant
			}
			if c.Memory {
				secret, hash := productSecret()
				tag, err := tx.Exec(ctx, "UPDATE consent_projects SET memory_hash=$3 WHERE workspace_id=$1 AND grant_id=$2 AND memory_hash IS NULL", w, gid, hash)
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 1 {
					out.Memory[project] = secret
				}
			}
			if slices.Contains(c.Scopes, authority.VaultManage) {
				secret, hash := productSecret()
				tag, err := tx.Exec(ctx, `INSERT INTO vault_pairs(workspace_id,owner_id,device,token_hash,expires)
 SELECT workspace_id,id,$2,$3,$4 FROM actors WHERE workspace_id=$1 AND role='owner' AND NOT disabled
 ON CONFLICT(workspace_id,device) DO UPDATE SET expires=greatest(vault_pairs.expires,excluded.expires)
 WHERE NOT vault_pairs.revoked`, w, d, hash, c.Expires)
				if err != nil {
					return err
				}
				// A disconnected local Vault stays disconnected. It does not
				// disable project pickup for a business registration.
				if tag.RowsAffected() != 1 && i < legacyCount {
					return ErrGrant
				}
				var created bool
				if err := tx.QueryRow(ctx, "SELECT coalesce(token_hash=$3,false) FROM vault_pairs WHERE workspace_id=$1 AND device=$2", w, d, hash).Scan(&created); err != nil {
					return err
				}
				if created {
					out.Vault = secret
				}
			}
			if _, err := tx.Exec(ctx, "DELETE FROM agent_access_pending WHERE workspace_id=$1 AND device=$2 AND project_id=$3", w, d, project); err != nil {
				return err
			}
			if err := g.accessEvent(ctx, tx, owner, d, map[string]any{"Action": "sync", "Project": project}); err != nil {
				return err
			}
		}
		if native != uuid.Nil && (len(out.Hub) > 0 || len(out.Memory) > 0 || out.Vault != "") {
			return g.sealPickup(ctx, tx, token, anchor, &out)
		}
		return nil
	})
	if err != nil {
		return DeviceBundle{}, err
	}
	return out, nil
}
