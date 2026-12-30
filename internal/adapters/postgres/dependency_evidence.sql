 SELECT v.id AS ticket_id, w.state, CASE WHEN grp.is_group THEN CASE WHEN w.state='done' THEN coalesce(g.id::text,pa.id::text,cl.source_id) END
 ELSE coalesce(f.id::text,c.source_id) END AS evidence, d.seq AS defect,
 CASE WHEN grp.is_group THEN g.summary ELSE coalesce(f.payload->>'summary',c.record->>'summary') END AS summary,
 CASE WHEN grp.is_group THEN g.git->>'Result' ELSE coalesce(f.payload->>'result_commit',c.record->'result'->>'result_commit') END AS result_commit
 FROM cards a CROSS JOIN LATERAL json_array_elements_text(nullif((a.t->'definition'->'depends_on_ids')::text,'null')::json) v(id)
 LEFT JOIN ticket_work w ON w.workspace_id=$1 AND w.project_id=$2 AND w.id=v.id::uuid
 LEFT JOIN outstanding_defects d ON d.workspace_id=$1 AND d.project_id=$2 AND d.ticket_id=w.id
 LEFT JOIN legacy_records dt ON dt.workspace_id=$1 AND dt.collection='tickets'
 AND dt.source_id=v.id AND dt.record->>'project_id'=$2::uuid::text
 CROSS JOIN LATERAL (SELECT /*result_version*/ AS version) rv
 LEFT JOIN group_decisions g ON g.workspace_id=$1 AND g.project_id=$2 AND g.ticket_id=w.id AND g.version=rv.version
 LEFT JOIN imported_parent_acceptances pa ON pa.workspace_id=$1 AND pa.project_id=$2 AND pa.ticket_id=w.id AND pa.previous_version=rv.version-1
 LEFT JOIN legacy_records cl ON cl.workspace_id=$1 AND cl.collection='closures'
 AND cl.source_id=dt.record->>'current_closure_id' AND cl.record->>'ticket_id'=v.id
 AND cl.record->>'valid'='true' AND dt.record->>'closure_valid'='true'
 AND dt.record->>'row_version'=rv.version::text
 -- Removing the last child does not erase the group's accepted result.
 -- Reopened groups still cannot inherit earlier leaf results.
 CROSS JOIN LATERAL (SELECT g.id IS NOT NULL OR pa.id IS NOT NULL OR cl.source_id IS NOT NULL
 OR EXISTS(SELECT FROM board_links l WHERE l.workspace_id=$1
 AND l.project_id=$2 AND l.parent_ticket_id=w.id) AS is_group) grp
 LEFT JOIN legacy_records c ON c.workspace_id=$1 AND c.collection='completions'
 AND c.source_id=dt.record->>'current_completion_id' AND c.record->>'ticket_id'=v.id
 AND c.record->>'task_version'=dt.record->>'task_version'
 AND dt.record->'attention'->>'kind'='none'
 LEFT JOIN LATERAL (
 SELECT r.id,r.payload FROM execution_results r JOIN executions e
 ON e.workspace_id=r.workspace_id AND e.project_id=r.project_id AND e.id=r.execution_id
 WHERE e.workspace_id=$1 AND e.project_id=$2 AND e.ticket_id=w.id AND e.state='completed'
 AND (r.payload->>'milestone_child' IS DISTINCT FROM 'true' OR (w.state='done' AND e.assignment_epoch=w.assignment_epoch))
 ORDER BY r.recorded_at DESC,r.id LIMIT 1
 ) f ON true
 WHERE a.depth=0
