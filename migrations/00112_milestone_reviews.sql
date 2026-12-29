-- +goose Up
CREATE TABLE milestone_reviews(
 workspace_id uuid NOT NULL, project_id uuid NOT NULL, milestone_id uuid NOT NULL,
 seq bigint GENERATED ALWAYS AS IDENTITY, manifest text NOT NULL, version bigint NOT NULL,
 session_id uuid NOT NULL, body jsonb NOT NULL, report jsonb,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace_id,project_id,milestone_id,seq),
 FOREIGN KEY(workspace_id,project_id,milestone_id) REFERENCES ticket_work,
 FOREIGN KEY(workspace_id,project_id,session_id) REFERENCES collaboration_sessions
);
CREATE TRIGGER immutable_milestone_review BEFORE UPDATE OR DELETE ON milestone_reviews FOR EACH ROW EXECUTE FUNCTION protect_revision();
CREATE TRIGGER hub_change AFTER INSERT ON milestone_reviews FOR EACH ROW EXECUTE FUNCTION hub_changed('board');
-- +goose Down
ALTER TABLE milestone_reviews ADD CONSTRAINT empty_before_downgrade CHECK(false);
DROP TABLE milestone_reviews;
