package postgres

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
)

type AccessChange struct {
	Device, Project, Grant, Anchor uuid.UUID
	Scopes                         []authority.Scope
	Memory, Remove, Cancel         bool
	Expires                        time.Time
}
type AccessEdit struct {
	RevokeProjects uuid.UUID `json:",omitzero"`
	Business       *bool     `json:",omitempty"`
	Session        uuid.UUID `json:",omitempty"`
	Device         uuid.UUID
	Revision       int64
	Label          string
	Merge          []uuid.UUID
	Changes        []AccessChange
	RevokeDevice   bool
}
type AccessActivity struct {
	Device uuid.UUID
	At     time.Time
	Change json.RawMessage
}

func (g Grants) accessDetails(ctx context.Context, tx pgx.Tx, out *DeviceSettings) error {
	w := g.Workspace
	if err := tx.QueryRow(ctx, "SELECT coalesce(max(id),0) FROM agent_access_events WHERE workspace_id=$1", w).Scan(&out.Revision); err != nil {
		return err
	}
	var err error
	out.Pending, err = QueryRows(ctx, tx, pgx.RowTo[AccessChange], `SELECT selection FROM agent_access_pending WHERE workspace_id=$1 AND expires>now()`, w)
	if err != nil {
		return err
	}
	out.Activity, err = QueryRows(ctx, tx, pgx.RowToStructByPos[AccessActivity], `(SELECT device,changed_at,change FROM agent_access_events WHERE workspace_id=$1 ORDER BY id DESC LIMIT 100)
 UNION ALL (SELECT coalesce(a.device_id,s.device_id),a.observed_at,jsonb_build_object('Action',a.action,'Project',g.project_id,'Scope',a.scope,'Decision',a.decision,'Session',a.resolved_session_id)
 FROM agent_grant_audit a LEFT JOIN agent_grants g ON (g.workspace_id,g.id)=(a.workspace_id,a.grant_id)
 LEFT JOIN collaboration_sessions s ON (s.workspace_id,s.project_id,s.id)=(g.workspace_id,g.project_id,g.session_id)
 WHERE a.workspace_id=$1 AND (a.device_id IS NOT NULL OR g.id IS NOT NULL) ORDER BY a.id DESC LIMIT 80)
 ORDER BY 2 DESC`, w)
	return err
}

func (g Grants) accessEvent(ctx context.Context, tx pgx.Tx, owner, d uuid.UUID, change any) error {
	_, err := tx.Exec(ctx, `INSERT INTO agent_access_events(workspace_id,owner_session,device,change) VALUES($1,$2,$3,$4)`, g.Workspace, owner, d, change)
	return err
}

func (g Grants) EditAccess(ctx context.Context, owner uuid.UUID, in AccessEdit) error {
	w, d := g.Workspace, in.Device
	if d == uuid.Nil || len(in.Changes) > 256 || len(in.Merge) > 32 || len(in.Label) > 160 || strings.ContainsAny(in.Label, "\x00\r\n") || in.Label != "" && strings.TrimSpace(in.Label) == "" {
		return ErrGrant
	}
	return g.ownerChange(ctx, owner, func(tx pgx.Tx) error {
		// Serialize membership and policy edits, without locking ticket execution.
		var rev int64
		if _, err := tx.Exec(ctx, "SELECT id FROM workspaces WHERE id=$1 FOR NO KEY UPDATE", w); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "SELECT coalesce(max(id),0) FROM agent_access_events WHERE workspace_id=$1", w).Scan(&rev); err != nil {
			return err
		}
		if rev != in.Revision {
			return ErrGrant
		}
		if in.RevokeProjects != uuid.Nil {
			if in.Business != nil || in.Session != uuid.Nil || len(in.Merge) > 0 || in.Label != "" || len(in.Changes) > 0 || in.RevokeDevice {
				return ErrGrant
			}
			return g.revokeProjects(ctx, tx, owner, d, in.RevokeProjects)
		}
		if in.Business != nil {
			// A management alias never expands a decision to other devices.
			return g.changeBusiness(ctx, tx, owner, in)
		}
		var root uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM execution_devices WHERE workspace_id=$1 AND id=$2 AND managed_by IS NULL AND revoked_at IS NULL FOR UPDATE`, w, d).Scan(&root); err != nil {
			return err
		}
		if len(in.Merge) > 0 || in.Label != "" || in.RevokeDevice {
			if len(in.Changes) != 0 || in.RevokeDevice && len(in.Merge) > 0 {
				return ErrGrant
			}
			if len(in.Merge) > 0 {
				// An alias is never a credential or a new identity. Only group like providers.
				tag, err := tx.Exec(ctx, `UPDATE execution_devices s SET managed_by=$2 WHERE s.workspace_id=$1 AND s.id=ANY($3) AND s.id<>$2
 AND s.managed_by IS NULL AND s.revoked_at IS NULL
 AND NOT EXISTS(SELECT FROM execution_devices c WHERE c.workspace_id=$1 AND c.managed_by=s.id)
 AND EXISTS(SELECT FROM device_consents dc WHERE dc.workspace_id=$1 AND dc.device=$2)
 AND (SELECT count(DISTINCT provider) FROM agent_instances WHERE workspace_id=$1 AND device_id IN (s.id,$2))=1`, w, d, in.Merge)
				if err != nil {
					return err
				}
				if tag.RowsAffected() != int64(len(in.Merge)) {
					return ErrGrant
				}
			}
			if in.Label != "" {
				if _, err := tx.Exec(ctx, "UPDATE execution_devices SET label=$3 WHERE workspace_id=$1 AND id=$2", w, d, strings.TrimSpace(in.Label)); err != nil {
					return err
				}
			}
			if in.RevokeDevice {
				if _, err := tx.Exec(ctx, `UPDATE execution_devices SET revoked_at=clock_timestamp() WHERE workspace_id=$1 AND coalesce(managed_by,id)=$2 AND revoked_at IS NULL`, w, d); err != nil {
					return err
				}
			}
			return g.accessEvent(ctx, tx, owner, d, in)
		}
		if len(in.Changes) == 0 {
			return ErrGrant
		}
		for _, c := range in.Changes {
			var unified bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM device_consents WHERE workspace_id=$1 AND device=$2)
 FROM execution_devices WHERE workspace_id=$1 AND id=$2 AND coalesce(managed_by,id)=$3 AND revoked_at IS NULL FOR UPDATE`, w, c.Device, d).Scan(&unified); err != nil {
				return err
			}
			var converted bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM business_access WHERE workspace_id=$1 AND device=$2)", w, c.Device).Scan(&converted); err != nil {
				return err
			}
			if converted {
				return ErrGrant
			}
			if err := g.editProject(ctx, tx, owner, c, unified); err != nil {
				return err
			}
		}
		return nil
	})
}

func (g Grants) editProject(ctx context.Context, tx pgx.Tx, owner uuid.UUID, c AccessChange, unified bool) error {
	w, d, p := g.Workspace, c.Device, c.Project
	if p == uuid.Nil {
		return ErrGrant
	}
	if err := g.accessEvent(ctx, tx, owner, d, c); err != nil {
		return err
	}
	if c.Cancel {
		tag, err := tx.Exec(ctx, "DELETE FROM agent_access_pending WHERE workspace_id=$1 AND device=$2 AND project_id=$3", w, d, p)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrGrant
		}
		return nil
	}
	if !c.Remove {
		scopes := slices.DeleteFunc(slices.Clone(c.Scopes), func(s authority.Scope) bool { return s == authority.ProjectCreate })
		if !validSelection(scopes) || len(c.Scopes)-len(scopes) > 1 || !c.Expires.After(time.Now()) || c.Memory && !unified {
			return ErrGrant
		}
		var project uuid.UUID
		if err := tx.QueryRow(ctx, "SELECT id FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived FOR SHARE", w, p).Scan(&project); err != nil {
			return err
		}
	}
	needSync := false
	if c.Grant != uuid.Nil {
		var memory, shared bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM consent_projects WHERE workspace_id=$1 AND grant_id=$2 AND memory_hash IS NOT NULL),g.codex_device
 FROM agent_grants g JOIN collaboration_sessions s ON (s.workspace_id,s.project_id,s.id)=(g.workspace_id,g.project_id,g.session_id)
 WHERE g.workspace_id=$1 AND g.id=$2 AND g.project_id=$3 AND s.device_id=$4 AND g.revoked_at IS NULL AND g.expires_at>clock_timestamp() FOR UPDATE OF g`, w, c.Grant, p, d).Scan(&memory, &shared); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM agent_access_pending WHERE workspace_id=$1 AND (($5 AND anchor=$2) OR (device=$3 AND project_id=$4))", w, c.Grant, d, p, c.Remove); err != nil {
			return err
		}
		if c.Remove {
			if _, err := tx.Exec(ctx, "UPDATE agent_grants SET revoked_at=clock_timestamp() WHERE workspace_id=$1 AND id=$2", w, c.Grant); err != nil {
				return err
			}
			return g.record(ctx, tx, c.Grant, owner, "revoke", "", authority.Allowed)
		}
		if _, err := tx.Exec(ctx, "UPDATE agent_grants SET scopes=$3,expires_at=$4 WHERE workspace_id=$1 AND id=$2", w, c.Grant, c.Scopes, c.Expires); err != nil {
			return err
		}
		if !c.Memory && memory {
			if _, err := tx.Exec(ctx, "UPDATE consent_projects SET memory_hash=NULL WHERE workspace_id=$1 AND grant_id=$2", w, c.Grant); err != nil {
				return err
			}
		}
		needSync = c.Memory && !memory
		if unified && slices.Contains(c.Scopes, authority.VaultManage) {
			var paired bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM vault_pairs WHERE workspace_id=$1 AND device=$2 AND NOT revoked AND expires>clock_timestamp())", w, d).Scan(&paired); err != nil {
				return err
			}
			needSync = needSync || !paired
		}
		if !needSync {
			return nil
		}
		if !shared {
			return ErrGrant
		}
		c.Anchor = c.Grant
	} else if c.Remove || !unified {
		return ErrGrant
	}
	// Owner explicitly designates the live device credential allowed to pick up this delta.
	tag, err := tx.Exec(ctx, `INSERT INTO agent_access_pending(workspace_id,device,project_id,anchor,owner_session,selection,expires)
 SELECT $1,$2,$3,$4,$5,$6,$8 FROM consent_projects cp JOIN agent_grants g ON (g.workspace_id,g.id)=(cp.workspace_id,cp.grant_id)
 WHERE cp.workspace_id=$1 AND cp.device=$2 AND cp.grant_id=$4 AND g.codex_device AND g.revoked_at IS NULL AND g.expires_at>clock_timestamp()
 AND NOT EXISTS(SELECT FROM consent_projects other JOIN agent_grants a ON (a.workspace_id,a.id)=(other.workspace_id,other.grant_id)
 WHERE other.workspace_id=$1 AND other.device=$2 AND other.project_id=$3 AND a.revoked_at IS NULL AND a.expires_at>clock_timestamp() AND a.id<>$7)
 ON CONFLICT(workspace_id,device,project_id) DO UPDATE SET anchor=excluded.anchor,owner_session=excluded.owner_session,selection=excluded.selection,expires=excluded.expires`, w, d, p, c.Anchor, owner, c, c.Grant, c.Expires)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrGrant
	}
	return nil
}

// Revoke the exact registration shown on the card. The UI never enumerates
// grants or splits one decision across HTTP requests.
func (g Grants) revokeProjects(ctx context.Context, tx pgx.Tx, owner, device, actor uuid.UUID) error {
	w := g.Workspace
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM business_access WHERE workspace_id=$1 AND device=$2 AND actor=$3)
        FROM execution_devices WHERE workspace_id=$1 AND id=$2 AND revoked_at IS NULL FOR UPDATE`, w, device, actor).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrGrant
	}
	tag, err := tx.Exec(ctx, `WITH revoked AS (
        UPDATE agent_grants g SET revoked_at=clock_timestamp()
        FROM collaboration_sessions s
        WHERE (s.workspace_id,s.project_id,s.id)=(g.workspace_id,g.project_id,g.session_id)
          AND s.workspace_id=$1 AND s.device_id=$2 AND s.actor_id=$3
          AND g.revoked_at IS NULL AND g.expires_at>now() RETURNING g.id
    ), cancelled AS (
        DELETE FROM agent_access_pending WHERE workspace_id=$1 AND device=$2 AND anchor IN (SELECT id FROM revoked)
    )
    INSERT INTO agent_grant_audit(workspace_id,grant_id,owner_session,action,scope,decision)
    SELECT $1,id,$4,'revoke','',$5 FROM revoked`, w, device, actor, owner, string(authority.Allowed))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrGrant
	}
	return g.accessEvent(ctx, tx, owner, device, map[string]any{"Action": "revoke_projects", "Actor": actor, "Count": tag.RowsAffected()})
}
