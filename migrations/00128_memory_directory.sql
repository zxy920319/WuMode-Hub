-- +goose Up
ALTER TABLE memory_sources
 ALTER COLUMN repository_id DROP NOT NULL, ALTER COLUMN branch DROP NOT NULL,
 ADD COLUMN source_kind text NOT NULL DEFAULT 'git',
 ADD COLUMN directory_id uuid,
 ADD CONSTRAINT memory_source_identity CHECK (
 (source_kind='git' AND repository_id IS NOT NULL AND branch IS NOT NULL AND directory_id IS NULL)
 OR (source_kind='directory' AND repository_id IS NULL AND branch IS NULL AND directory_id IS NOT NULL AND directory_id=id));
ALTER TABLE memory_snapshots DROP CONSTRAINT memory_snapshots_commit_sha_check,
 ADD CONSTRAINT memory_snapshot_version CHECK(commit_sha ~ '^([0-9a-f]{40}([0-9a-f]{24})?|dir:[0-9a-f]{64})$'),
 ADD COLUMN archive_commit text CHECK(archive_commit ~ '^[0-9a-f]{40}([0-9a-f]{24})?$');
ALTER TABLE memory_source_state DROP CONSTRAINT memory_source_state_target_commit_check,
 ADD CONSTRAINT memory_target_version CHECK(target_commit ~ '^([0-9a-f]{40}([0-9a-f]{24})?|dir:[0-9a-f]{64})$');
-- +goose Down
-- Refuse rollback with live directory sources or archive mappings.
ALTER TABLE memory_sources ALTER COLUMN repository_id SET NOT NULL, ALTER COLUMN branch SET NOT NULL;
ALTER TABLE memory_snapshots ADD CHECK(archive_commit IS NULL);
ALTER TABLE memory_snapshots DROP CONSTRAINT memory_snapshot_version,
 ADD CONSTRAINT memory_snapshots_commit_sha_check CHECK(commit_sha ~ '^[0-9a-f]{40}([0-9a-f]{24})?$'), DROP COLUMN archive_commit;
ALTER TABLE memory_source_state DROP CONSTRAINT memory_target_version,
 ADD CONSTRAINT memory_source_state_target_commit_check CHECK(target_commit ~ '^[0-9a-f]{40}([0-9a-f]{24})?$');
ALTER TABLE memory_sources DROP COLUMN source_kind, DROP COLUMN directory_id;
