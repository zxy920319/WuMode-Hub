package postgres

import "context"

// Resolve membership against the published registry. Ideas are workspace-readable,
// but neither link targets nor provenance are part of this projection.
func (q *Queries) MemoryIdeas(ctx context.Context, v *MemoryView, terms []string, shared bool, limit int) ([]map[string]any, error) {
	rows, err := q.db.Query(ctx, `WITH matches AS (
 SELECT DISTINCT ON(i.id) i.id,i.version,i.updated_at,i.data->>'title' title,i.data->'tags' tags,t.term,t.ord
 FROM unnest($4::text[]) WITH ORDINALITY t(term,ord) JOIN ideas i ON
 idea_pairs(idea_text(data)) @> idea_pairs(lower(t.term)) AND strpos(idea_text(data),lower(t.term))>0
 WHERE i.workspace_id=$1 AND data->>'status'<>'Archived' AND NOT coalesce(data->'tags' ? 'memory:off',false)
 ORDER BY i.id,t.ord
), classified AS (
 SELECT m.*,CASE
 WHEN local_link THEN 'project'
 WHEN $5 AND tags ? 'memory:global' THEN 'global'
 WHEN $5 AND ('wumode'=ANY($6::text[])) AND (tags ? 'memory:space/wumode' OR products>1) THEN 'space/wumode'
 WHEN $5 AND n=0 AND NOT coalesce(tags ?| ARRAY['memory:global','memory:space/wumode'],false) THEN 'inbox'
 END AS scope
 FROM matches m CROSS JOIN LATERAL (
 SELECT count(*) n,bool_or(l.project_id=$3) local_link,count(distinct mm.project_id) products
 FROM idea_links l LEFT JOIN memory_memberships mm ON mm.workspace_id=l.workspace_id AND mm.snapshot_id=$2 AND mm.project_id=l.project_id AND mm.space_id='wumode'
 WHERE l.workspace_id=$1 AND l.src=m.id AND l.until_version IS NULL AND l.kind<>'idea'
 ) links
) SELECT id::text,title,version,term,scope FROM classified WHERE scope IS NOT NULL ORDER BY ord,updated_at DESC,id LIMIT $7`, v.Workspace, v.Snapshot, v.Project.ID, terms, shared, v.Project.Spaces, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hits := []map[string]any{}
	for rows.Next() {
		var id, title, term, scope string
		var version int64
		if err := rows.Scan(&id, &title, &version, &term, &scope); err != nil {
			return nil, err
		}
		hits = append(hits, map[string]any{"idea_id": id, "title": title, "version": version, "reason": term, "scope": scope, "source": map[string]string{"kind": "idea_get", "object_id": id}})
	}
	return hits, rows.Err()
}
