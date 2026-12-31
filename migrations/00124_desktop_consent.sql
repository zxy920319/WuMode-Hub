-- +goose Up
-- 00069 supplied the deadline from the database, never from an owner.
-- Only the original automatic duration on still-active executions is removed.
-- Explicitly different limits and historical records retain their value.
ALTER TABLE desktop_delegations ALTER COLUMN expires_at DROP DEFAULT,
                                ALTER COLUMN expires_at DROP NOT NULL;
UPDATE desktop_delegations d SET expires_at = NULL
FROM executions e
WHERE (d.workspace_id,d.project_id,d.execution_id)=(e.workspace_id,e.project_id,e.id)
 AND e.state='active' AND d.revoked_at IS NULL
 AND d.expires_at BETWEEN d.issued_at + interval '15 minutes'
                      AND d.issued_at + interval '15 minutes 1 second';

-- +goose Down
UPDATE desktop_delegations SET expires_at=issued_at+interval '15 minutes' WHERE expires_at IS NULL;
ALTER TABLE desktop_delegations ALTER COLUMN expires_at SET NOT NULL,
                                ALTER COLUMN expires_at SET DEFAULT clock_timestamp()+interval '15 minutes';
