-- +goose Up
CREATE TABLE automation_runs (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 id uuid NOT NULL,
 ticket_id uuid NOT NULL,
 definition_id uuid NOT NULL,
 revision_id uuid NOT NULL,
 actor_id uuid NOT NULL,
 session_id uuid,
 progress jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace_id, project_id, id),
 -- Historical runs stay in their original project if a ticket is transferred.
 FOREIGN KEY(workspace_id,project_id) REFERENCES projects(workspace_id,id),
 FOREIGN KEY(workspace_id,definition_id,revision_id) REFERENCES automation_revisions,
 FOREIGN KEY(workspace_id,actor_id) REFERENCES actors(workspace_id,id),
 FOREIGN KEY(workspace_id,project_id,session_id,actor_id) REFERENCES collaboration_sessions(workspace_id,project_id,id,actor_id)
);
CREATE INDEX automation_ticket_history ON automation_runs(workspace_id,project_id,ticket_id,created_at DESC);

CREATE TABLE automation_events (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 run_id uuid NOT NULL,
 seq bigint NOT NULL,
 step_id text NOT NULL,
 event text NOT NULL,
 actor_id uuid NOT NULL,
 effect_id uuid REFERENCES command_receipts(id),
 detail jsonb NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace_id,project_id,run_id,seq),
 FOREIGN KEY(workspace_id,project_id,run_id) REFERENCES automation_runs,
 FOREIGN KEY(workspace_id,actor_id) REFERENCES actors(workspace_id,id)
);
CREATE UNIQUE INDEX automation_effect_once ON automation_events(workspace_id,project_id,run_id,step_id) WHERE effect_id IS NOT NULL;
CREATE TRIGGER immutable_automation_event BEFORE UPDATE OR DELETE ON automation_events FOR EACH ROW EXECUTE FUNCTION protect_revision();

-- Small receipts contain no inputs, rendered prompts or model output.
CREATE TABLE automation_commands (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 actor_id uuid NOT NULL,
 session_id uuid,
 request_id uuid NOT NULL,
 operation text NOT NULL,
 digest bytea NOT NULL,
 run_id uuid NOT NULL,
 receipt jsonb NOT NULL,
 UNIQUE NULLS NOT DISTINCT(workspace_id,project_id,actor_id,session_id,request_id,operation),
 FOREIGN KEY(workspace_id,project_id,run_id) REFERENCES automation_runs
);
-- +goose Down
DROP TABLE automation_commands, automation_events, automation_runs;
