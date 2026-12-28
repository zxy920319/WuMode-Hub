-- +goose Up
CREATE TABLE business_decisions (
 workspace_id uuid NOT NULL, project_id uuid NOT NULL, id uuid NOT NULL,
 device uuid NOT NULL, actor uuid NOT NULL, session_id uuid NOT NULL, request_key uuid NOT NULL,
 operation text NOT NULL, input jsonb NOT NULL, target jsonb NOT NULL, input_digest bytea NOT NULL,
 expires timestamptz NOT NULL DEFAULT clock_timestamp()+interval '10 minutes',
 approved boolean, decided_by uuid, decided_at timestamptz, used_at timestamptz,
 PRIMARY KEY (workspace_id,id),
 UNIQUE(workspace_id,project_id,actor,session_id,request_key),
 FOREIGN KEY(workspace_id,device) REFERENCES execution_devices(workspace_id,id),
 FOREIGN KEY(workspace_id,project_id,session_id) REFERENCES collaboration_sessions(workspace_id,project_id,id),
 FOREIGN KEY(workspace_id,decided_by) REFERENCES owner_sessions(workspace_id,id),
 CHECK ((approved IS NULL)=(decided_by IS NULL) AND (approved IS NULL)=(decided_at IS NULL)),
 CHECK (used_at IS NULL OR approved IS TRUE)
);
-- +goose Down
ALTER TABLE business_decisions ADD CONSTRAINT preserve_confirmations CHECK(false);
DROP TABLE business_decisions;
