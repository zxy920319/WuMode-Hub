-- +goose Up
-- Calendar writes mark only the original row/version in this transaction.
-- A combined board edit can also have a new title in a separate snapshot.
-- Never infer a calendar-only edit just from the two ticket_work rows.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION hub_changed() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  prefix text := (CASE WHEN TG_OP='DELETE' THEN OLD.workspace_id ELSE NEW.workspace_id END)::text || ':';
  event text := TG_ARGV[0];
BEGIN
  IF TG_TABLE_NAME='ticket_work' AND TG_OP='UPDATE' THEN
    IF current_setting('wumode.calendar_due',true)=OLD.id::text||':'||OLD.row_version::text
      AND OLD.state IN ('todo','backlog') AND OLD.session_id IS NULL
      AND NEW.row_version=OLD.row_version+1
      AND (to_jsonb(OLD)-'due_date'-'row_version')=(to_jsonb(NEW)-'due_date'-'row_version') THEN
      event := 'due:'||NEW.project_id||':'||NEW.id||':'||NEW.row_version||':'||coalesce(to_char(NEW.due_date,'YYYY-MM-DD'),'');
    END IF;
  END IF;
  PERFORM pg_notify('wumode_live',prefix||event);
  RETURN NULL;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION hub_changed() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  prefix text := (CASE WHEN TG_OP='DELETE' THEN OLD.workspace_id ELSE NEW.workspace_id END)::text || ':';
  event text := TG_ARGV[0];
BEGIN
  IF TG_TABLE_NAME='ticket_work' AND TG_OP='UPDATE' THEN
    IF current_setting('wumode.calendar_due',true)=OLD.id::text||':'||OLD.row_version::text
      AND OLD.state IN ('todo','backlog') AND OLD.session_id IS NULL
      AND NEW.row_version=OLD.row_version+1
      AND (to_jsonb(OLD)-'due_date'-'row_version')=(to_jsonb(NEW)-'due_date'-'row_version') THEN
      event := 'due:'||NEW.project_id||':'||NEW.id||':'||NEW.row_version||':'||coalesce(to_char(NEW.due_date,'YYYY-MM-DD'),'');
    END IF;
  END IF;
  PERFORM pg_notify('wumode_live',prefix||event);
  PERFORM pg_notify('witchup_live',prefix||TG_ARGV[0]);
  RETURN NULL;
END;
$$;
-- +goose StatementEnd
