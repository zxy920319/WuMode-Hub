-- +goose Up
CREATE TABLE automation_managers (
 workspace_id uuid NOT NULL, project_id uuid NOT NULL, actor_id uuid NOT NULL,
 version bigint NOT NULL, rights jsonb NOT NULL, changed_by uuid NOT NULL,
 PRIMARY KEY (workspace_id,project_id,actor_id),
 FOREIGN KEY (workspace_id,project_id) REFERENCES projects(workspace_id,id),
 FOREIGN KEY (workspace_id,actor_id) REFERENCES actors(workspace_id,id),
 FOREIGN KEY (workspace_id,changed_by) REFERENCES actors(workspace_id,id)
);
CREATE INDEX automation_ticket_effect ON automation_events(workspace_id,project_id,(detail->>'ticket_id')) WHERE effect_id IS NOT NULL;
CREATE INDEX automation_history_page ON automation_runs(workspace_id,project_id,created_at DESC,id);
-- +goose Down
DROP INDEX automation_history_page;
DROP INDEX automation_ticket_effect;
DROP TABLE automation_managers;
