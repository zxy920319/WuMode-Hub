-- +goose Up
-- Explicit, revision-specific permission for interactive use. No device
-- registration, project grant or review permission populates this table.
CREATE TABLE automation_callers (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 definition_id uuid NOT NULL,
 revision_id uuid NOT NULL,
 actor_id uuid NOT NULL,
 provider text NOT NULL,
 enabled boolean NOT NULL,
 version bigint NOT NULL CHECK(version>0),
 changed_by uuid NOT NULL,
 PRIMARY KEY(workspace_id,project_id,definition_id,revision_id,actor_id),
 FOREIGN KEY(workspace_id,project_id) REFERENCES projects(workspace_id,id),
 FOREIGN KEY(workspace_id,definition_id,revision_id) REFERENCES automation_revisions,
 FOREIGN KEY(workspace_id,actor_id) REFERENCES agent_instances(workspace_id,actor_id),
 FOREIGN KEY(workspace_id,changed_by) REFERENCES actors(workspace_id,id)
);
-- +goose Down
DROP TABLE automation_callers;
