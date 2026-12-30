-- +goose Up
CREATE TABLE notebook_sources(
 workspace_id uuid NOT NULL REFERENCES owner_credentials(workspace_id),
 note_id uuid NOT NULL,
 kind text NOT NULL CHECK(kind IN ('idea','review')),
 target uuid NOT NULL,
 revision bigint NOT NULL CHECK(revision>0),
 project_id uuid,
 CHECK((kind='review')=(project_id IS NOT NULL)),
 PRIMARY KEY(workspace_id,note_id)
);
-- +goose Down
ALTER TABLE notebook_sources ADD CONSTRAINT preserve_notebook_sources CHECK(false);
DROP TABLE notebook_sources;
