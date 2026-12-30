-- +goose Up
-- Owner planning notes are never served by project history or agent context.
CREATE TABLE foundation_drafts (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 revision bigint NOT NULL CHECK (revision > 0),
 request_id uuid NOT NULL,
 draft jsonb NOT NULL CHECK (jsonb_typeof(draft)='object'),
 PRIMARY KEY(workspace_id,project_id),
 FOREIGN KEY(workspace_id,project_id) REFERENCES projects(workspace_id,id) ON DELETE CASCADE
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS (SELECT FROM foundation_drafts) THEN
  RAISE EXCEPTION 'Export owner foundation drafts before downgrade';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE foundation_drafts;
