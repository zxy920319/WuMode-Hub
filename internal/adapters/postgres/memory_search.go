package postgres

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
)

const MemoryMode = "lexical"

// SearchMemory receives IDs already filtered for this request, not from the
// client. Apply document diversity before the global limit.
func (q *Queries) SearchMemory(ctx context.Context, w, snapshot uuid.UUID, allowed []string, query string, limit int) ([]knowledge.Chunk, error) {
	query = strings.TrimSpace(query)
	if limit < 1 || limit > 50 || query == "" || len(allowed) == 0 {
		return []knowledge.Chunk{}, nil
	}
	rows, err := q.db.Query(ctx, `WITH terms AS (
 SELECT plainto_tsquery('simple',$4) AS ts,lower($5::text) AS exact
 ), matches AS (
 SELECT c.chunk_id,c.document_id,c.start_line,
 CASE WHEN c.search_vector @@ t.ts THEN ts_rank_cd(c.search_vector,t.ts) END AS score,
 coalesce(lower(c.document_id)=t.exact OR c.document_id IN (SELECT doc_id FROM memory_corrected_ids($1,$2,$3,$5)) OR
  (d.kind='project' AND lower(p.registry->>'Key')=t.exact) OR
  (d.kind='change' AND ('#'||(d.metadata->>'pr')=t.exact OR d.metadata->>'pr'=t.exact)),false) AS direct
 FROM memory_chunks c JOIN memory_documents d USING(workspace_id,snapshot_id,document_id)
 LEFT JOIN memory_projects p ON (p.workspace_id,p.snapshot_id,p.project_id)=(d.workspace_id,d.snapshot_id,d.project_id)
 CROSS JOIN terms t
 WHERE c.workspace_id=$1 AND c.snapshot_id=$2 AND c.document_id=ANY($3::text[])

 ), ranked AS (
 SELECT *,row_number() OVER(PARTITION BY document_id ORDER BY direct DESC,score DESC NULLS LAST,start_line,chunk_id) AS n
 FROM matches WHERE direct OR score IS NOT NULL
 ), chosen AS (
 SELECT * FROM ranked WHERE n<=2
 ORDER BY direct DESC,score DESC NULLS LAST,document_id COLLATE "C",start_line,chunk_id LIMIT $6
 )
 SELECT c.chunk_id,c.document_id,c.heading_path,c.section_ordinal,c.start_line,c.end_line,c.body,c.content_hash,c.token_count
 FROM chosen r JOIN memory_chunks c ON c.workspace_id=$1 AND c.snapshot_id=$2 AND c.chunk_id=r.chunk_id
 ORDER BY r.direct DESC,r.score DESC NULLS LAST,r.document_id COLLATE "C",r.start_line,r.chunk_id`,
		w, snapshot, allowed, knowledge.Lexemes(query), query, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (knowledge.Chunk, error) {
		var c knowledge.Chunk
		err := row.Scan(&c.ID, &c.DocumentID, &c.HeadingPath, &c.Ordinal, &c.StartLine, &c.EndLine, &c.Text, &c.Hash, &c.Tokens)
		return c, err
	})
}
