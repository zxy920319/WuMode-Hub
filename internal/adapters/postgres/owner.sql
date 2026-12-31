-- name: ownerActor :one
SELECT id FROM actors WHERE workspace_id=$1 AND role='owner' AND NOT disabled;

-- name: createOwnerCredential :exec
INSERT INTO owner_credentials(workspace_id,actor_id,salt,password_hash)
VALUES ($1,$2,$3,$4);

-- name: ownerCredential :one
SELECT c.* FROM owner_credentials c
JOIN actors a ON a.workspace_id=c.workspace_id AND a.id=c.actor_id
WHERE c.workspace_id=$1 AND a.role='owner' AND NOT a.disabled;

-- name: openOwnerSession :one
INSERT INTO owner_sessions(workspace_id,id,verifier,expires_at)
VALUES ($1,$2,$3,'9999-12-31 00:00:00+00'::timestamptz)
RETURNING id,created_at,expires_at;

-- name: currentOwnerSession :one
SELECT s.id,c.actor_id,s.expires_at FROM owner_sessions s
JOIN owner_credentials c ON c.workspace_id=s.workspace_id
JOIN actors a ON a.workspace_id=c.workspace_id AND a.id=c.actor_id
WHERE s.workspace_id=$1 AND s.verifier=$2 AND s.revoked_at IS NULL
AND s.expires_at>statement_timestamp() AND a.role='owner' AND NOT a.disabled;

-- name: activeOwnerSessions :many
SELECT id,created_at,expires_at FROM owner_sessions
WHERE workspace_id=$1 AND revoked_at IS NULL AND expires_at>statement_timestamp()
ORDER BY created_at DESC,id;

-- name: revokeOwnerSession :one
UPDATE owner_sessions AS target SET revoked_at=clock_timestamp(),revoked_by=caller.id
FROM owner_sessions AS caller
WHERE target.workspace_id=$1 AND target.id=$2 AND target.revoked_at IS NULL
AND target.expires_at>statement_timestamp() AND caller.workspace_id=target.workspace_id
AND caller.id=sqlc.arg(caller_id) AND caller.revoked_at IS NULL AND caller.expires_at>statement_timestamp()
RETURNING target.id;
