-- +goose Up
ALTER TABLE assistant_devices ADD COLUMN summary_read boolean NOT NULL DEFAULT false,
    ADD COLUMN summary_version bigint NOT NULL DEFAULT 0;
CREATE TABLE project_collaboration_policies(
    workspace_id uuid NOT NULL, project_id uuid NOT NULL, revision bigint NOT NULL,
    request_id uuid NOT NULL, actor_id uuid NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
    ticket text NOT NULL CHECK(ticket IN ('optional','recommended','required')),
    delivery text NOT NULL CHECK(delivery IN ('inherit','pull_request')),
    PRIMARY KEY(workspace_id,project_id,revision),
    UNIQUE(workspace_id,project_id,request_id),
    FOREIGN KEY(workspace_id,project_id) REFERENCES projects(workspace_id,id),
    CHECK(ticket <> 'required' OR delivery='pull_request')
);
-- +goose Down
DROP TABLE project_collaboration_policies;
ALTER TABLE assistant_devices DROP COLUMN summary_read, DROP COLUMN summary_version;
