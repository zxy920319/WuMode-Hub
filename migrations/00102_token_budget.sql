-- +goose Up
-- An optional per-dispatch limit. Native counters stay on the bound device.
ALTER TABLE assistant_devices ADD COLUMN budget_version integer NOT NULL DEFAULT 0 CHECK (budget_version IN (0,1));
ALTER TABLE assistant_dispatches ADD COLUMN token_budget bigint NOT NULL DEFAULT 0
  CHECK (token_budget BETWEEN 0 AND 1000000000000 AND (token_budget=0 OR agent='codex'));
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS (SELECT 1 FROM assistant_dispatches WHERE token_budget>0) THEN
  RAISE EXCEPTION 'Cannot remove recorded dispatch budgets';
 END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE assistant_dispatches DROP COLUMN token_budget;
ALTER TABLE assistant_devices DROP COLUMN budget_version;
