-- +goose Up
CREATE TABLE pull_ticket_links (
    workspace_id uuid NOT NULL, project_id uuid NOT NULL, request_id uuid NOT NULL,
    github_id bigint NOT NULL, binding_revision bigint NOT NULL, policy_revision bigint NOT NULL,
    target text NOT NULL, pr bigint NOT NULL, pull_id bigint NOT NULL, head text NOT NULL,
    ticket_id uuid NOT NULL, actor_id uuid NOT NULL, reason text NOT NULL,
    linked_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (workspace_id,project_id,request_id),
    UNIQUE (workspace_id,project_id,binding_revision,policy_revision,pull_id,ticket_id,head),
    FOREIGN KEY (workspace_id,project_id,ticket_id) REFERENCES ticket_work,
    FOREIGN KEY (workspace_id,actor_id) REFERENCES actors(workspace_id,id)
);
CREATE TABLE pull_ticket_checks (
    workspace_id uuid NOT NULL, project_id uuid NOT NULL, github_id bigint NOT NULL,
    binding_revision bigint NOT NULL, policy_revision bigint NOT NULL, target text NOT NULL,
    head text NOT NULL, mapping jsonb NOT NULL, decision text NOT NULL,
    checked_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    published text, published_at timestamptz,
    PRIMARY KEY(workspace_id,project_id,binding_revision,policy_revision,target,head),
    FOREIGN KEY (workspace_id,project_id) REFERENCES projects(workspace_id,id)
);
CREATE TABLE pull_ticket_scans (
    workspace_id uuid NOT NULL, project_id uuid NOT NULL, binding_revision bigint NOT NULL,
    cursor_at timestamptz, retry_at timestamptz,
    PRIMARY KEY(workspace_id,project_id,binding_revision),
    FOREIGN KEY (workspace_id,project_id) REFERENCES projects(workspace_id,id)
);
-- +goose Down
DROP TABLE pull_ticket_scans, pull_ticket_checks, pull_ticket_links;
