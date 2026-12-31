package postgres

import (
	"context"

	"github.com/google/uuid"
)

// Traverse effective links, including moved and imported cards. Closed and
// archived branches remain untouched even after an owner override.
const activeTree = BoardView + `, eligible AS (
 SELECT w.id FROM ticket_work w
 LEFT JOIN edits ed ON ed.ticket_id=w.id
 LEFT JOIN workspace_evidence r ON r.workspace_id=w.workspace_id AND r.collection='tickets' AND r.source_id=w.id::text
 WHERE w.workspace_id=$1 AND w.project_id=$2 AND w.state NOT IN ('cancelled','done')
 AND NOT coalesce((ed.ticket->>'board_archive')::boolean,false)
 AND NOT coalesce((r.record->>'archived')::boolean,false)
)`

// StartAncestors runs in the child's transition transaction. Only advance
// pending groups, never assign a session or create execution evidence.
func (q *Queries) StartAncestors(ctx context.Context, w, p, child uuid.UUID) error {
	_, err := q.db.Exec(ctx, activeTree+`, ancestors AS (
 WITH RECURSIVE chain(id) AS (
 SELECT id FROM eligible WHERE id=$3
 UNION
 SELECT l.parent_ticket_id FROM chain a JOIN board_links l ON l.ticket_id=a.id
 JOIN eligible e ON e.id=l.parent_ticket_id
 ) SELECT id FROM chain WHERE id<>$3
 )
 UPDATE ticket_work SET state='in_progress',row_version=row_version+1
 WHERE workspace_id=$1 AND project_id=$2 AND id IN (SELECT id FROM ancestors)
 AND state IN ('todo','backlog')`, w, p, child)
	return err
}

func (q *Queries) activeDescendants(ctx context.Context, w, p, parent uuid.UUID) (bool, error) {
	var active bool
	// A moved subtree can contain running work below a closed card.
	// Inspect the entire subtree without reopening any intermediate card.
	err := q.db.QueryRow(ctx, BoardView+`, descendants AS (
 WITH RECURSIVE tree(id) AS (
 SELECT $3::uuid
 UNION
 SELECT l.ticket_id FROM tree a JOIN board_links l ON l.parent_ticket_id=a.id
 ) SELECT id FROM tree WHERE id<>$3
 )
 SELECT EXISTS(SELECT FROM ticket_work WHERE workspace_id=$1 AND project_id=$2
 AND id IN (SELECT id FROM descendants) AND state='in_progress')`, w, p, parent).Scan(&active)
	return active, err
}
