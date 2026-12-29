-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
 IF to_regclass(format('%I.business_decisions',current_schema())) IS NOT NULL THEN
  LOCK TABLE business_decisions IN ACCESS EXCLUSIVE MODE;
  -- Retire only outstanding retry keys. The empty payload digest cannot
  -- match a valid JSON command. Existing execution receipts take precedence.
  INSERT INTO command_receipts
   (id,workspace_id,project_id,actor_id,session_id,operation,request_key,request_hash,status_code,response,etag)
  SELECT gen_random_uuid(),workspace_id,project_id,actor,session_id,
         'POST /remote/v1/manage/business',request_key,sha256(''::bytea),204,''::bytea,''
  FROM business_decisions WHERE used_at IS NULL
  ON CONFLICT (workspace_id,project_id,actor_id,session_id,operation,request_key) DO NOTHING;
  DROP TABLE business_decisions;
 END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
-- Removed payloads cannot be restored by a downgrade.
SELECT 1;
