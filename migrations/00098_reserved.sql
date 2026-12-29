-- +goose Up
-- Keep the sequence number for databases that already applied this version.
SELECT 1;
-- +goose Down
SELECT 1;
