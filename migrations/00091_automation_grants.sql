-- +goose Up
ALTER TABLE assistant_devices ADD COLUMN automation_provider text NOT NULL DEFAULT '';
CREATE TABLE automation_grants(
 workspace_id uuid NOT NULL, project_id uuid NOT NULL, definition_id uuid NOT NULL, revision_id uuid NOT NULL,
 version bigint NOT NULL, writer uuid NOT NULL, owner_id uuid NOT NULL, device_id uuid NOT NULL,
 policy jsonb NOT NULL, enabled boolean NOT NULL, until_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,project_id,definition_id,revision_id),
 FOREIGN KEY(workspace_id,definition_id,revision_id) REFERENCES automation_revisions,
 FOREIGN KEY(workspace_id,project_id,device_id) REFERENCES assistant_devices,
 FOREIGN KEY(workspace_id,writer) REFERENCES actors(workspace_id,id),
 FOREIGN KEY(workspace_id,owner_id) REFERENCES actors(workspace_id,id)
);
CREATE TABLE automation_device_receipts(
 workspace_id uuid NOT NULL, project_id uuid NOT NULL, device_id uuid NOT NULL, request_id uuid NOT NULL,
 run_id uuid NOT NULL, digest bytea NOT NULL, op text NOT NULL, generation bigint NOT NULL, grant_version bigint NOT NULL,
 PRIMARY KEY(workspace_id,project_id,device_id,request_id),
 FOREIGN KEY(workspace_id,project_id,run_id) REFERENCES automation_runs
);
CREATE INDEX automation_ready ON automation_runs(workspace_id,project_id,(progress->>'status'),created_at) WHERE session_id IS NULL;
-- +goose Down
-- Older versions cannot interpret unattended board writers. Restore a verified
-- pre-rollout backup instead of hiding committed board effects.
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM automation_grants g JOIN command_receipts r ON r.actor_id=g.writer) THEN
 RAISE EXCEPTION 'retain unattended receipts and restore compatible code';
 END IF;
END $$;
-- +goose StatementEnd
DROP INDEX automation_ready;
DROP TABLE automation_device_receipts,automation_grants;
ALTER TABLE assistant_devices DROP COLUMN automation_provider;
