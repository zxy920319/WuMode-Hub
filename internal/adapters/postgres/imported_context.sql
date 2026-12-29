-- Build from published revisions and immutable definitions. Never use a
-- historical session, workspace binding, or claim as current authority.
WITH RECURSIVE edits AS (/*board_edits*/), board_links AS (/*board_links*/), lineage(id,depth,path) AS (
 SELECT $3::uuid,0,ARRAY[$3::uuid]
 UNION ALL
 SELECT l.parent_ticket_id,a.depth+1,path||l.parent_ticket_id
 FROM lineage a JOIN board_links l ON l.ticket_id=a.id
 WHERE l.workspace_id=$1 AND l.project_id=$2 AND NOT l.parent_ticket_id=ANY(path)
), cards AS (
 SELECT a.depth,coalesce(e.ticket,r.record,json_build_object('id',a.id,'title',cap.title,'type',cap.task_type,'completion_gate','work_completed')) t,e.ticket edited,
 r.record original,cap.id IS NOT NULL native FROM lineage a LEFT JOIN legacy_records r
 ON r.workspace_id=$1 AND r.collection='tickets' AND r.source_id=a.id::text AND r.record->>'project_id'=$2::uuid::text
 LEFT JOIN owner_captures cap ON cap.workspace_id=$1 AND cap.project_id=$2 AND cap.id=a.id
 LEFT JOIN edits e ON e.ticket_id=a.id
 WHERE r.source_id IS NOT NULL OR (cap.id IS NOT NULL AND (a.depth>0 OR e.ticket IS NOT NULL OR EXISTS(SELECT FROM board_links WHERE parent_ticket_id=a.id)))
), milestones AS (
 SELECT depth,t FROM cards WHERE t->>'type'='milestone'
), specs AS (
 SELECT DISTINCT json_array_elements_text(nullif((t->'definition'->'spec_ids')::text,'null')::json)::uuid id FROM cards
), published AS (
 SELECT d.kind,d.id,dr.revision,dr.body,dr.body_sha256 AS sha256
 FROM documents d JOIN document_revisions dr ON dr.workspace_id=d.workspace_id
 AND dr.project_id=d.project_id AND dr.document_id=d.id AND dr.revision=d.published
 WHERE d.workspace_id=$1 AND d.project_id=$2 AND NOT d.archived
), deps AS (
 SELECT ticket_id,state,CASE WHEN defect IS NULL THEN evidence END AS completion_id,summary,result_commit
 FROM (/*dependency_evidence*/) evidence_rows
)
SELECT w.state,w.row_version,
 json_build_object(
 -- Reparenting must not implicitly retarget an active code checkout.
 -- Explicit ticket targets and retarget events still take precedence.
 'inherited_target',coalesce((SELECT e.workspace_report->>'target_branch'
 FROM executions e JOIN context_snapshots snap ON (snap.workspace_id,snap.project_id,snap.ticket_id,snap.id)=(e.workspace_id,e.project_id,e.ticket_id,e.snapshot_id)
 WHERE e.workspace_id=$1 AND e.project_id=$2 AND e.ticket_id=$3 AND e.state='active'
 AND a.t->>'type'='code' AND nullif(a.t->>'target_branch','') IS NULL
 AND (inherited.branch IS NOT NULL OR snap.canonical_json::json->>'inherited_target' IS NOT NULL)),inherited.branch),
 'ticket',(SELECT CASE WHEN change.target IS NULL THEN original ELSE jsonb_set(original::jsonb,'{target_branch}',to_jsonb(change.target))::json END FROM (SELECT coalesce(a.edited,json_build_object('id',w.id,'project_id',w.project_id,'key',a.t->>'key',
 'title',a.t->>'title','type',a.t->>'type','task_version',a.t->'task_version',
 'completion_gate',a.t->>'completion_gate','definition',a.t->'definition','target_branch',a.t->'target_branch','work_branch',a.t->'work_branch')) original) source LEFT JOIN LATERAL (SELECT target FROM run_events WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3 AND target IS NOT NULL ORDER BY version DESC LIMIT 1) change ON true),
 'ancestors',coalesce((SELECT json_agg(json_build_object('ticket_id',t->>'id','definition',CASE WHEN t->>'board_archive'='true' AND t->'definition'->>'goal' IS NOT NULL
 THEN ((t->'definition')::jsonb - 'goal')::json ELSE t->'definition' END,
 'task_version',t->'task_version') ORDER BY depth DESC) FROM cards WHERE depth>0),'[]'::json),
 'instruction',(SELECT row_to_json(i) FROM published i WHERE kind='instruction'),
 'specs',coalesce((SELECT json_agg(s ORDER BY s.id) FROM published s JOIN specs USING(id) WHERE s.kind='spec'),'[]'::json),
 'dependencies',coalesce((SELECT json_agg(d ORDER BY d.ticket_id) FROM deps d),'[]'::json),
 'repository',(SELECT CASE WHEN e.version>0 THEN json_build_object('canonical_url',e.canonical_url,'integration_branch',e.integration_branch,'version',e.version,'aliases',COALESCE((SELECT aliases FROM project_repository_settings m WHERE (m.workspace_id,m.project_id,m.version)=(e.workspace_id,e.project_id,e.version)),''),'merge_method',COALESCE((SELECT strategy FROM project_repository_settings m WHERE (m.workspace_id,m.project_id,m.version)=(e.workspace_id,e.project_id,e.version)),(SELECT merge_method FROM repository_bindings b WHERE (b.workspace_id,b.project_id,b.revision)=(e.workspace_id,e.project_id,e.binding_revision)),'merge')) ELSE l.record->'repository' END FROM effective_repositories e LEFT JOIN legacy_records l ON l.workspace_id=e.workspace_id AND l.collection='projects' AND l.source_id=e.project_id::text WHERE e.workspace_id=$1 AND e.project_id=$2),
 'tool_manifest',(SELECT record FROM legacy_records WHERE workspace_id=$1 AND collection='tool_manifests' AND record->>'project_id'=$2::uuid::text),
 'leaf',NOT EXISTS(SELECT FROM board_links l WHERE l.workspace_id=$1 AND l.project_id=$2 AND l.parent_ticket_id=w.id),
 'ready',a.t->>'type' IS DISTINCT FROM 'milestone'
 AND NOT EXISTS(SELECT FROM cards ca WHERE ca.edited->>'board_archive'='true') AND NOT coalesce((a.original->>'archived')::boolean,false)
 AND (NOT a.native OR EXISTS(SELECT FROM board_links WHERE parent_ticket_id=w.id) OR (coalesce((a.t->>'prepared')::boolean,false) AND (a.t->>'type'='general' OR (a.t->>'type'='code' AND EXISTS(SELECT FROM active_repository_bindings b WHERE b.workspace_id=$1 AND b.project_id=$2)))))
 AND NOT EXISTS(SELECT FROM cards ca JOIN ticket_work tw ON tw.workspace_id=$1 AND tw.project_id=$2 AND tw.id=(ca.t->>'id')::uuid WHERE ca.depth>0 AND (tw.state IN ('done','cancelled') OR coalesce((ca.original->>'archived')::boolean,false))) AND NOT p.archived AND
 EXISTS(SELECT FROM published WHERE kind='instruction') AND
 NOT EXISTS(SELECT FROM specs x WHERE NOT EXISTS(SELECT FROM published y WHERE y.id=x.id AND y.kind='spec')) AND
 NOT EXISTS(SELECT FROM deps WHERE state IS DISTINCT FROM 'done' OR completion_id IS NULL)
 )::text,
 CASE WHEN EXISTS(SELECT FROM board_links WHERE parent_ticket_id=w.id) THEN (
   SELECT encode(sha256(convert_to(json_agg(json_build_array(c.child_id,c.outcome,t.row_version) ORDER BY c.child_id)::text,'UTF8')),'hex')
   FROM (/*child_results*/) c JOIN ticket_work t ON t.workspace_id=$1 AND t.project_id=$2 AND t.id=c.child_id::uuid
 ) END,
 -- Keep the AC and Goal text in their original definitions. Only bind
 -- references from the current lineage, never a previously visited tree.
 (SELECT json_build_object(
   'ticket_id',m.t->>'id','task_version',m.t->'task_version',
   'parent_id',(SELECT t->>'id' FROM milestones WHERE depth>m.depth ORDER BY depth LIMIT 1),
   'goal_source',src.t->>'id','goal_version',src.t->'task_version',
   'goal_available',src.t IS NOT NULL
 )::text FROM milestones m LEFT JOIN LATERAL (
   SELECT c.t FROM cards c
   WHERE c.depth>=m.depth AND c.t->>'board_archive' IS DISTINCT FROM 'true'
   AND nullif(btrim(c.t->'definition'->>'goal'),'') IS NOT NULL
   AND (c.depth=m.depth OR c.t->>'id'=m.t->'definition'->>'goal_source')
   ORDER BY c.depth LIMIT 1
 ) src ON true ORDER BY m.depth LIMIT 1)
FROM cards a JOIN ticket_work w ON w.workspace_id=$1 AND w.project_id=$2 AND w.id=$3
JOIN projects p ON p.workspace_id=w.workspace_id AND p.id=w.project_id
 CROSS JOIN LATERAL (SELECT coalesce(
   (SELECT b.body->>'branch' FROM milestone_baselines b
    WHERE b.workspace_id=$1 AND b.project_id=$2 AND b.milestone_id=(
      SELECT (m.t->>'id')::uuid FROM milestones m WHERE m.depth>0 ORDER BY m.depth LIMIT 1)
    ORDER BY b.revision DESC LIMIT 1),
   (SELECT coalesce(nullif(t->>'work_branch',''),nullif(t->>'target_branch','')) FROM cards WHERE depth>0 AND coalesce(nullif(t->>'work_branch',''),nullif(t->>'target_branch','')) IS NOT NULL ORDER BY depth LIMIT 1)
 ) AS branch) inherited WHERE a.depth=0
