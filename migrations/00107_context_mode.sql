-- +goose Up
ALTER TABLE assistant_devices ADD COLUMN context_modes jsonb NOT NULL DEFAULT '{}';
ALTER TABLE assistant_reviews
 ADD COLUMN context_binding jsonb,
 ADD COLUMN clean_brief text NOT NULL DEFAULT '',
 ADD COLUMN context_reads text[];
ALTER TABLE assistant_dispatches
 ADD COLUMN context_binding jsonb,
 ADD COLUMN context_reads text[],
 ADD COLUMN context_effective boolean NOT NULL DEFAULT false;

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM assistant_reviews WHERE context_binding IS NOT NULL)
 OR EXISTS(SELECT FROM assistant_dispatches WHERE context_binding IS NOT NULL) THEN
  RAISE EXCEPTION 'Preserve mode-bound requests and receipts before downgrade';
 END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE assistant_dispatches DROP COLUMN context_binding, DROP COLUMN context_reads, DROP COLUMN context_effective;
ALTER TABLE assistant_reviews DROP COLUMN context_binding, DROP COLUMN clean_brief, DROP COLUMN context_reads;
ALTER TABLE assistant_devices DROP COLUMN context_modes;
