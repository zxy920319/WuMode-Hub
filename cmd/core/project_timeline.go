package main

// Restrict snapshots to board-visible properties. Never expose the full context.
// Use the inserting transaction of immutable records to correlate events only
// within this response. Never send or persist a database transaction ID.
const projectTimeline = `
WITH edits AS (
 SELECT cr.xmin::text txn, cr.recorded_at at, s.ticket_id ticket, cr.actor_id actor,cr.session_id sid,
 jsonb_build_object('title',t->'title','priority',t->'priority','tags',t->'tags',
 'archived',t->'board_archive','goal',t->'definition'->'goal') props
 FROM context_snapshots s JOIN command_receipts cr ON
 (cr.workspace_id,cr.project_id,cr.etag)=(s.workspace_id,s.project_id,s.id::text)
 CROSS JOIN LATERAL (SELECT s.canonical_json::jsonb->'ticket' t) data
 WHERE s.workspace_id=$1 AND s.project_id=$2 AND cr.operation IN
 ('POST /app/board/edit/'||s.ticket_id::text,'POST /remote/v1/manage/task/'||s.ticket_id::text)
), events AS (
 SELECT txn,at,ticket,actor,sid,'ticket.edit' action,props,
 lag(props) OVER(PARTITION BY ticket ORDER BY at) previous,ticket subject FROM edits
 UNION ALL
 SELECT a.xmin::text,a.recorded_at,coalesce(x.ticket_id,n.ticket_id),a.actor_id,a.session_id,a.action,null,null,a.subject_id
 FROM audit_events a LEFT JOIN executions x ON
 (x.workspace_id,x.project_id,x.id)=(a.workspace_id,a.project_id,a.subject_id)
 LEFT JOIN ticket_numbers n ON (n.workspace_id,n.project_id,n.ticket_id)=(a.workspace_id,a.project_id,a.subject_id)
 WHERE a.workspace_id=$1 AND a.project_id=$2
 UNION ALL
 SELECT m.xmin::text,m.at,m.ticket_id,m.actor_id,null,'ticket.move',
 jsonb_build_object('state',m.state),jsonb_build_object('state',m.previous_state),m.ticket_id
 FROM owner_board_moves m WHERE m.workspace_id=$1 AND m.project_id=$2
 UNION ALL
 SELECT c.xmin::text,c.created_at,c.id,c.owner_id,null,'ticket.capture',null,null,c.id
 FROM owner_captures c WHERE c.workspace_id=$1 AND c.project_id=$2
), recent AS (
 SELECT * FROM events ORDER BY at DESC LIMIT 500
)
SELECT coalesce(json_agg(e ORDER BY e.at DESC),'[]') FROM (
 SELECT dense_rank() OVER (ORDER BY txn,ticket) batch,at,ticket,actor,sid,action,props,previous,subject,
 n.ticket_key key,coalesce(a.role,CASE WHEN sid IS NOT NULL THEN 'agent' ELSE 'system' END) role
 FROM recent LEFT JOIN actors a ON a.workspace_id=$1 AND a.id=recent.actor
 LEFT JOIN ticket_numbers n ON n.workspace_id=$1 AND n.project_id=$2 AND n.ticket_id=recent.ticket
 WHERE EXISTS(SELECT FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived)
) e`
