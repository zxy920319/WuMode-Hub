-- Run inside a read-only transaction with wumode.workspace and wumode.project set locally.
WITH scope AS (
 SELECT current_setting('wumode.workspace')::uuid AS workspace_id,
        current_setting('wumode.project')::uuid AS project_id
), receipts AS (
 SELECT cr.id,cr.actor_id,cr.session_id,cr.operation,cr.etag,cr.recorded_at
 FROM command_receipts cr JOIN scope USING(workspace_id,project_id)
), edits AS (
 SELECT s.ticket_id,cr.id AS receipt,s.id AS snapshot,
        (s.canonical_json::json->'ticket'->>'task_version')::bigint AS version,
        'edit' AS source, EXISTS (
          SELECT FROM ticket_work w JOIN owner_board_moves m ON
           (m.workspace_id,m.project_id,m.ticket_id,m.state)=(w.workspace_id,w.project_id,w.id,w.state)
          WHERE (w.workspace_id,w.project_id,w.id)=(s.workspace_id,s.project_id,s.ticket_id)
            AND w.state='in_progress' AND w.session_id IS NULL
            AND (s.canonical_json::json->'ticket'->>'board_row_version')::bigint=w.row_version
            AND (s.canonical_json::json->'ticket'->>'board_state_version')::bigint=m.version
        ) AS claim_guard
 FROM context_snapshots s JOIN scope x USING(workspace_id,project_id)
 JOIN receipts cr ON cr.etag=s.id::text
 JOIN actors a ON a.workspace_id=x.workspace_id AND a.id=cr.actor_id
 WHERE (a.role='owner' AND cr.session_id IS NULL AND cr.operation='POST /app/board/edit/'||s.ticket_id::text)
    OR (cr.session_id IS NOT NULL AND cr.operation='POST /remote/v1/manage/task/'||s.ticket_id::text)
 UNION ALL
 SELECT t.ticket_id,NULL,NULL,(t.ticket->>'task_version')::bigint,'transfer',false
 FROM ticket_transfers t JOIN scope x ON (t.workspace_id,t.destination)=(x.workspace_id,x.project_id)
), versions AS (
 SELECT e.*,rank() OVER (PARTITION BY ticket_id ORDER BY version DESC) AS precedence
 FROM edits e
), tickets AS (
 SELECT w.id AS ticket_id,v.receipt,v.snapshot,v.version,
        coalesce(v.source,CASE WHEN c.id IS NOT NULL THEN 'capture'
          WHEN r.source_id IS NOT NULL THEN 'import' ELSE 'unresolved' END) AS source,
        coalesce(v.precedence=1,true) AS current_definition
 FROM ticket_work w JOIN scope USING(workspace_id,project_id)
 LEFT JOIN versions v ON v.ticket_id=w.id
 LEFT JOIN owner_captures c ON (c.workspace_id,c.project_id,c.id)=(w.workspace_id,w.project_id,w.id)
 LEFT JOIN workspace_evidence r ON r.workspace_id=w.workspace_id AND r.collection='tickets'
   AND r.source_id=w.id::text AND r.record->>'project_id'=w.project_id::text
), delivery AS (
 SELECT j.command_id,count(DISTINCT j.id) AS jobs,count(a.attempt) AS attempts
 FROM outbox_jobs j JOIN scope USING(workspace_id,project_id)
 LEFT JOIN calendar_delivery_attempts a ON a.job_id=j.id GROUP BY j.command_id
)
SELECT coalesce(t.ticket_id,e.ticket_id) AS ticket_id,t.source,t.version,
       coalesce(t.current_definition,false) AS current_definition,
       cr.id AS receipt_id,coalesce(t.snapshot,e.snapshot) AS snapshot_id,cr.recorded_at,
       cr.id IS NOT NULL AS idempotency,e.receipt IS NOT NULL AS edit_audit,
       coalesce(e.claim_guard,false) AS claim_guard,
       coalesce(d.jobs,0) AS jobs,coalesce(d.attempts,0) AS attempts
FROM tickets t FULL JOIN receipts cr ON cr.id=t.receipt
LEFT JOIN edits e ON e.receipt=cr.id
LEFT JOIN delivery d ON d.command_id=cr.id
ORDER BY ticket_id,t.version DESC,cr.id;
