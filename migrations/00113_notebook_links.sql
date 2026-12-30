-- +goose Up
-- The pair is the reference. Never copy a title, body or permission here.
CREATE TABLE notebook_links (
 workspace_id uuid NOT NULL REFERENCES owner_credentials(workspace_id),
 note_id uuid NOT NULL,
 kind text NOT NULL CHECK(kind IN ('idea','project')),
 target uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace_id,note_id,kind,target)
);
CREATE INDEX notebook_reverse ON notebook_links(workspace_id,kind,target,note_id);
-- +goose Down
ALTER TABLE notebook_links ADD CONSTRAINT preserve_notebook_links CHECK(false);
DROP TABLE notebook_links;
