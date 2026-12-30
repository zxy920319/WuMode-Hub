-- +goose Up
-- Owner intent survives a lost creation response. Membership is still
-- authoritative only in the active Memory index.
CREATE TABLE project_space_setup (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 space_id text NOT NULL CHECK (space_id ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
 review_draft boolean NOT NULL,
 PRIMARY KEY(workspace_id,project_id),
 FOREIGN KEY(workspace_id,project_id) REFERENCES projects(workspace_id,id) ON DELETE CASCADE
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS (SELECT FROM project_space_setup) THEN
  RAISE EXCEPTION 'Export project setup receipts before downgrade';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE project_space_setup;
