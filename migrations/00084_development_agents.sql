-- +goose Up
-- Existing leases only disclosed Codex to the user. Re-registration narrows
-- the grant to the tools explicitly authorized for this project and instance.
ALTER TABLE assistant_devices ADD COLUMN development_agents text[] NOT NULL DEFAULT '{}';
UPDATE assistant_devices SET development_agents=ARRAY['codex'] WHERE development AND revoked_at IS NULL AND expires_at>clock_timestamp();
-- +goose Down
ALTER TABLE assistant_devices DROP COLUMN development_agents;
