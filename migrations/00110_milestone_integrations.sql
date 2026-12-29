-- +goose Up
CREATE TABLE milestone_integrations(
 workspace_id uuid NOT NULL, project_id uuid NOT NULL, result_id uuid NOT NULL,
 revision bigint NOT NULL, session_id uuid NOT NULL, body jsonb NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace_id,project_id,result_id,revision),
 FOREIGN KEY(workspace_id,project_id,result_id) REFERENCES milestone_results,
 FOREIGN KEY(workspace_id,project_id,session_id) REFERENCES collaboration_sessions
);
CREATE TRIGGER immutable_integration BEFORE UPDATE OR DELETE ON milestone_integrations FOR EACH ROW EXECUTE FUNCTION protect_revision();
CREATE TRIGGER hub_change AFTER INSERT ON milestone_integrations FOR EACH ROW EXECUTE FUNCTION hub_changed('board');

-- +goose Down
ALTER TABLE milestone_integrations ADD CONSTRAINT empty_before_downgrade CHECK(false);
DROP TABLE milestone_integrations;
