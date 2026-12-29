-- +goose Up
CREATE TABLE workspace_file_storage (
    workspace_id uuid PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
    location text NOT NULL,
    binding text NOT NULL CHECK (length(binding) = 64),
    revision bigint NOT NULL CHECK (revision > 0)
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS (SELECT FROM workspace_file_storage) THEN
  RAISE EXCEPTION 'Restore matching file storage before downgrading';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE workspace_file_storage;
