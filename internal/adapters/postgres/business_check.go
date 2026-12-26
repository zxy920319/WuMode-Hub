package postgres

import (
	"context"
	"github.com/google/uuid"
)

// HasBusinessAccess matches the current consent grant and registration only.
// Transactions that perform an action also recheck the caller and lock the grant.
func (q *Queries) HasBusinessAccess(ctx context.Context, w, d, actor, grant uuid.UUID) (bool, error) {
	var ok bool
	err := q.db.QueryRow(ctx, "SELECT EXISTS(SELECT 1 "+consentJoins+
		`JOIN business_access b ON (b.workspace_id,b.device,b.actor,b.profile)=(s.workspace_id,s.device_id,s.actor_id,s.profile_id)`+
		deviceFilter+` AND b.actor=$3 AND g.id=$4 AND g.codex_device AND b.revoked_at IS NULL)`, w, d, actor, grant).Scan(&ok)
	return ok, err
}
