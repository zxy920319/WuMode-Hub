-- +goose Up
ALTER TABLE automation_runs ADD COLUMN requirement bigint, ADD COLUMN exclusive_group text;
CREATE UNIQUE INDEX automation_exclusive ON automation_runs(workspace_id,project_id,ticket_id,exclusive_group,requirement)
 WHERE exclusive_group IS NOT NULL AND progress->>'status' NOT IN ('cancelled','failed');

CREATE TABLE automation_matches (
 workspace_id uuid NOT NULL, project_id uuid NOT NULL, ticket_id uuid NOT NULL,
 receipt_id uuid NOT NULL REFERENCES command_receipts(id), actor_id uuid NOT NULL,
 version bigint NOT NULL, label text NOT NULL, origin text NOT NULL,
 definition_id uuid NOT NULL, revision_id uuid NOT NULL,
 root_id uuid NOT NULL, parent_run uuid, path uuid[] NOT NULL,
 decision text NOT NULL, run_id uuid, created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace_id,project_id,receipt_id,definition_id,ticket_id),
 UNIQUE(workspace_id,project_id,run_id),
 FOREIGN KEY(workspace_id,project_id,run_id) REFERENCES automation_runs,
 FOREIGN KEY(workspace_id,definition_id,revision_id) REFERENCES automation_revisions
);
CREATE INDEX automation_match_chain ON automation_matches(workspace_id,project_id,root_id);
CREATE INDEX automation_match_ticket ON automation_matches(workspace_id,project_id,ticket_id,created_at DESC);
CREATE INDEX automation_match_rate ON automation_matches(workspace_id,project_id,definition_id,created_at DESC);
-- +goose Down
DROP TABLE automation_matches;
ALTER TABLE automation_runs DROP COLUMN exclusive_group, DROP COLUMN requirement;
