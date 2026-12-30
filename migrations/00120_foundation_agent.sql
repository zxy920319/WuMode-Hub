-- +goose Up
-- Existing owner fields remain private. Store provenance, never another draft.
ALTER TABLE foundation_drafts ADD COLUMN agent_keys text[] NOT NULL DEFAULT '{}';
CREATE TABLE foundation_patch_receipts (
 workspace_id uuid NOT NULL, project_id uuid NOT NULL, request_id uuid NOT NULL,
 session_id uuid NOT NULL, revision bigint NOT NULL, fingerprint bytea NOT NULL,
 changed_keys text[] NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(workspace_id,project_id,request_id),
 FOREIGN KEY(workspace_id,project_id) REFERENCES foundation_drafts ON DELETE CASCADE
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS (SELECT FROM foundation_patch_receipts) THEN
  RAISE EXCEPTION 'Preserve foundation receipts before downgrade';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE foundation_patch_receipts;
ALTER TABLE foundation_drafts DROP COLUMN agent_keys;
