-- +goose Up
-- Editing and selecting a revision never changes an existing published document.
CREATE TABLE automation_definitions (
 workspace_id uuid NOT NULL REFERENCES workspaces,
 id uuid NOT NULL,
 version bigint NOT NULL CHECK (version > 0),
 draft jsonb NOT NULL,
 active uuid,
 PRIMARY KEY (workspace_id,id)
);
CREATE TABLE automation_revisions (
 workspace_id uuid NOT NULL,
 definition_id uuid NOT NULL,
 id uuid NOT NULL,
 snapshot jsonb NOT NULL,
 published_by uuid NOT NULL,
 published_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (workspace_id,definition_id,id),
 FOREIGN KEY (workspace_id,definition_id) REFERENCES automation_definitions,
 FOREIGN KEY (workspace_id,published_by) REFERENCES actors(workspace_id,id)
);
ALTER TABLE automation_definitions ADD FOREIGN KEY (workspace_id,id,active)
 REFERENCES automation_revisions(workspace_id,definition_id,id);

-- +goose Down
ALTER TABLE automation_definitions DROP COLUMN active;
DROP TABLE automation_revisions, automation_definitions;
