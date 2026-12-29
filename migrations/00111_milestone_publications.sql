-- +goose Up
CREATE TABLE milestone_publications(
 workspace_id uuid NOT NULL, project_id uuid NOT NULL, milestone_id uuid NOT NULL,
 manifest text NOT NULL, repository bigint NOT NULL, revision bigint NOT NULL,
 session_id uuid NOT NULL, body jsonb NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace_id,project_id,milestone_id,manifest,repository,revision),
 FOREIGN KEY(workspace_id,project_id,milestone_id) REFERENCES ticket_work,
 FOREIGN KEY(workspace_id,project_id,session_id) REFERENCES collaboration_sessions
);
CREATE TRIGGER immutable_publication BEFORE UPDATE OR DELETE ON milestone_publications FOR EACH ROW EXECUTE FUNCTION protect_revision();
CREATE TRIGGER hub_change AFTER INSERT ON milestone_publications FOR EACH ROW EXECUTE FUNCTION hub_changed('board');

-- +goose Down
ALTER TABLE milestone_publications ADD CONSTRAINT empty_before_downgrade CHECK(false);
DROP TABLE milestone_publications;
