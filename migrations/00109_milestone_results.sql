-- +goose Up
-- These are implementation handoffs, never execution_results / merge receipts.
CREATE TABLE milestone_results (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 id uuid NOT NULL,
 ticket_id uuid NOT NULL,
 milestone_id uuid NOT NULL,
 execution_id uuid NOT NULL,
 snapshot_id uuid NOT NULL,
 version bigint NOT NULL CHECK (version > 0),
 payload jsonb NOT NULL CHECK (jsonb_typeof(payload)='object'),
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace_id,project_id,id),
 UNIQUE(workspace_id,project_id,execution_id),
 UNIQUE(workspace_id,project_id,ticket_id,version),
 FOREIGN KEY(workspace_id,project_id,ticket_id) REFERENCES ticket_work,
 FOREIGN KEY(workspace_id,project_id,milestone_id) REFERENCES ticket_work,
 FOREIGN KEY(workspace_id,project_id,execution_id) REFERENCES executions,
 FOREIGN KEY(workspace_id,project_id,ticket_id,snapshot_id) REFERENCES context_snapshots(workspace_id,project_id,ticket_id,id)
);
CREATE TRIGGER immutable_milestone_result BEFORE UPDATE OR DELETE ON milestone_results FOR EACH ROW EXECUTE FUNCTION protect_revision();

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM milestone_results) THEN
  RAISE EXCEPTION 'Preserve milestone results before downgrade';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE milestone_results;
