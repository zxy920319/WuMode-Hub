-- +goose Up
ALTER TABLE memory_actions ADD COLUMN file_intent jsonb;
CREATE UNIQUE INDEX memory_directory_one_pending ON memory_actions(workspace_id) WHERE file_intent IS NOT NULL;
-- Immutable business evidence for authorized lesson history, never an editing target.
ALTER TABLE memory_writes ADD COLUMN lesson_record text;
-- +goose Down
ALTER TABLE memory_actions ADD CHECK(file_intent IS NULL);
ALTER TABLE memory_writes ADD CHECK(lesson_record IS NULL);
ALTER TABLE memory_actions DROP COLUMN file_intent;
ALTER TABLE memory_writes DROP COLUMN lesson_record;
