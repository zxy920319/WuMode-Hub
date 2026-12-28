package main

// Resolve the report first, then include its full history (also revisions
// preceding the ticket link). Only an exact candidate source starts a chain.
// Later actions use a different source, so follow the stable record ID.
const retroDetail = `WITH history AS (
 SELECT id,revision,report::jsonb AS report,recorded_at FROM retrospectives
 WHERE workspace_id=$1 AND project_id=$2 AND id=coalesce($3::uuid,(
 SELECT DISTINCT id FROM retrospectives WHERE workspace_id=$1 AND project_id=$2 AND report->>'ticket_id'=$4::uuid::text))
), chosen AS (
 SELECT * FROM history WHERE $5::bigint=0 OR revision=$5 ORDER BY revision DESC LIMIT 1
), records AS (
 SELECT id,version,kind,actor_id,title,body,source,created_at FROM project_records
 WHERE workspace_id=$1 AND project_id=$2 AND recipient IS NULL
)
SELECT json_build_object('id',id,'revision',revision,'recorded_at',recorded_at,
 'report', (report - 'runs') || jsonb_build_object('runs',coalesce((
 SELECT jsonb_agg(item - 'checkout' ORDER BY ord) FROM jsonb_array_elements(
 CASE WHEN jsonb_typeof(report->'runs')='array' THEN report->'runs' ELSE '[]' END
 ) WITH ORDINALITY AS runs(item,ord)), '[]'::jsonb)),
 'history',(SELECT json_agg(json_build_object('revision',h.revision,'kind',h.report->>'kind','recorded_at',h.recorded_at) ORDER BY h.revision) FROM history h),
 'records',coalesce((SELECT json_agg(r ORDER BY r.id,r.version) FROM records r
 WHERE r.id IN (SELECT c.id FROM records c WHERE c.kind='candidate' AND
 c.source=chosen.id::text||'@'||chosen.revision::text)), '[]'))
FROM chosen`
