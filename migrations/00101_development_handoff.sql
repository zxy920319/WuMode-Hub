-- +goose Up
-- This binding is only an eligibility check. The recipient still needs a
-- valid CLI grant, an owner-selected lease and the private reservation.
ALTER TABLE assistant_devices ADD COLUMN transfer_client uuid;
ALTER TABLE assistant_dispatches ADD COLUMN transfer jsonb;
-- +goose Down
ALTER TABLE assistant_dispatches DROP COLUMN transfer;
ALTER TABLE assistant_devices DROP COLUMN transfer_client;
