-- +goose Up
-- The former openOwnerSession statement used the same statement_timestamp()
-- for created_at and the automatic 12-hour cutoff. No owner input set it.
UPDATE owner_sessions s SET expires_at = '9999-12-31 00:00:00+00'
FROM owner_credentials c JOIN actors a
  ON a.workspace_id=c.workspace_id AND a.id=c.actor_id
WHERE c.workspace_id=s.workspace_id AND a.role='owner' AND NOT a.disabled
  AND s.revoked_at IS NULL AND s.expires_at > statement_timestamp()
  AND s.expires_at = s.created_at + interval '12 hours';

-- +goose Down
-- Data-only migration. Preserve current sessions and all subsequent revocations.
SELECT 1;
