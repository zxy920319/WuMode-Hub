-- +goose Up
CREATE TABLE milestone_baselines (
 workspace_id uuid NOT NULL, project_id uuid NOT NULL, milestone_id uuid NOT NULL,
 revision bigint NOT NULL CHECK (revision > 0),
 snapshot_id uuid NOT NULL, session_id uuid NOT NULL,
 body jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace_id, project_id, milestone_id, revision),
 FOREIGN KEY(workspace_id, project_id, milestone_id) REFERENCES ticket_work(workspace_id,project_id,id)
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM milestone_baselines) THEN
  RAISE EXCEPTION 'Preserve milestone baselines before downgrade';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE milestone_baselines;
