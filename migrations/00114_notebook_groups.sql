-- +goose Up
CREATE TABLE notebook_groups(
 workspace_id uuid NOT NULL REFERENCES owner_credentials(workspace_id),
 id uuid NOT NULL,
 name text NOT NULL CHECK(length(name) BETWEEN 1 AND 100),
 position bigint NOT NULL,
 revision bigint NOT NULL DEFAULT 1,
 PRIMARY KEY(workspace_id,id),
 UNIQUE(workspace_id,position) DEFERRABLE INITIALLY DEFERRED
);
CREATE TABLE notebook_members(
 workspace_id uuid NOT NULL,
 group_id uuid NOT NULL,
 note_id uuid NOT NULL,
 PRIMARY KEY(workspace_id,group_id,note_id),
 FOREIGN KEY(workspace_id,group_id) REFERENCES notebook_groups(workspace_id,id) ON DELETE CASCADE
);
CREATE INDEX notebook_members_by_note ON notebook_members(workspace_id,note_id);
-- +goose Down
ALTER TABLE notebook_groups ADD CONSTRAINT preserve_notebook_groups CHECK(false);
DROP TABLE notebook_members,notebook_groups;
