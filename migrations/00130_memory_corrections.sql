-- +goose Up
-- Directory versions identify content. Retirement can restore an earlier tree.
ALTER TABLE memory_writes DROP CONSTRAINT memory_writes_pkey,
 ADD PRIMARY KEY (workspace_id,project_id,actor,request_id);
CREATE UNIQUE INDEX memory_git_commit_once ON memory_writes(workspace_id,commit_sha)
 WHERE commit_sha NOT LIKE 'dir:%';

-- Only map a former project lesson term to its current authorized document.
-- No metadata, shared histories, withdrawn excerpts or former text are returned.
-- +goose StatementBegin
CREATE FUNCTION memory_corrected_ids(ws uuid, snap uuid, permitted text[], term text)
RETURNS TABLE(doc_id text) LANGUAGE sql STABLE AS $$
 SELECT d.document_id FROM memory_documents d
 JOIN memory_writes current_write ON current_write.workspace_id=d.workspace_id
  AND current_write.project_id=d.project_id AND current_write.path=d.path
  AND d.document_id='knowledge:'||current_write.lesson::text
  AND d.markdown=current_write.lesson_record AND current_write.state='indexed'
 WHERE d.workspace_id=ws AND d.snapshot_id=snap AND d.document_id=ANY(permitted)
 AND d.scope='project' AND d.metadata->>'category'='lesson' AND NOT (d.metadata ? 'review_id')
 AND term<>'' AND current_write.revision>1 AND NOT EXISTS (
   SELECT FROM memory_writes later WHERE later.workspace_id=ws
   AND later.lesson=current_write.lesson AND later.revision>current_write.revision)
 AND EXISTS (
   SELECT FROM memory_writes prior WHERE prior.workspace_id=ws
   AND prior.project_id=current_write.project_id AND prior.lesson=current_write.lesson
   AND prior.path=current_write.path AND prior.revision<current_write.revision
   AND prior.state='indexed' AND strpos(prior.lesson_record,E'\n---\n')>0
   AND strpos(lower(substr(prior.lesson_record,strpos(prior.lesson_record,E'\n---\n')+5)),lower(term))>0)
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION memory_corrected_ids(uuid,uuid,text[],text);
-- Fails atomically when multiple receipts describe the same tree. Never discard one.
ALTER TABLE memory_writes DROP CONSTRAINT memory_writes_pkey,
 ADD PRIMARY KEY (workspace_id,commit_sha);
DROP INDEX memory_git_commit_once;
