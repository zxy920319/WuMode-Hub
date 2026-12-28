-- +goose Up
CREATE TABLE workspace_preferences (
    workspace_id uuid PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
    display_name text NOT NULL CHECK (length(display_name) BETWEEN 1 AND 100),
    language text NOT NULL CHECK (language IN ('en','zh')),
    calendar_zone text NOT NULL CHECK (length(calendar_zone) BETWEEN 1 AND 100),
    version bigint NOT NULL CHECK (version > 0)
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS (SELECT FROM workspace_preferences) THEN
  RAISE EXCEPTION 'Cannot remove saved workspace preferences';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE workspace_preferences;
