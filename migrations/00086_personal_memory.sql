-- +goose Up
-- A workspace has one owner. These versions have no project or Git source.
CREATE TABLE personal_memory_versions (
    workspace_id uuid NOT NULL REFERENCES owner_credentials(workspace_id),
    id uuid NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    request_id uuid NOT NULL,
    category text NOT NULL CHECK (category IN ('preference','habit','goal','note')),
    title text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    body text NOT NULL CHECK (length(body) BETWEEN 1 AND 16384),
    disabled boolean NOT NULL,
    saved_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (workspace_id, id, revision),
    UNIQUE (workspace_id, request_id)
);

-- +goose Down
ALTER TABLE personal_memory_versions ADD CONSTRAINT preserve_personal_memories CHECK (false);
DROP TABLE personal_memory_versions;
