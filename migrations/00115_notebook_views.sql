-- +goose Up
ALTER TABLE notebook_groups ADD COLUMN layout text NOT NULL DEFAULT 'list' CHECK(layout IN ('list','cards','date'));
CREATE TABLE notebook_days(
 workspace_id uuid NOT NULL REFERENCES owner_credentials(workspace_id),
 note_id uuid NOT NULL,
 day date NOT NULL,
 PRIMARY KEY(workspace_id,note_id)
);
-- +goose Down
ALTER TABLE notebook_days ADD CONSTRAINT preserve_notebook_days CHECK(false);
ALTER TABLE notebook_groups ADD CONSTRAINT preserve_views CHECK(layout='list');
ALTER TABLE notebook_groups DROP COLUMN layout;
DROP TABLE notebook_days;
