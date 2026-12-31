package postgres

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/core/fulfillment"
)

// Compute the stage from durable history, including events preceding this
// feature. Replacing a plan, reverting a version or restoring an archive must
// never silently turn off tracking.
const (
	Developing = "developing"
	InUse      = "in_use"
	Archived   = "archived"
)

type ledgers map[uuid.UUID]*DeliveryLedger

// A nil project selects only active projects for workspace summaries.
func (q *Queries) ledgers(ctx context.Context, w uuid.UUID, project *uuid.UUID) (ledgers, error) {
	rows, err := q.db.Query(ctx, `SELECT p.id,p.archived,
 EXISTS(SELECT FROM workspace_evidence WHERE workspace_id=$1 AND collection='projects' AND source_id=p.id::text),
 EXISTS(SELECT FROM delivery_history WHERE workspace_id=$1 AND project_id=p.id AND source='fact'
 AND body->'Fact'->>'Kind'='runtime' AND body->'Fact'->>'Coverage'='pass'
 AND body->'Fact'->>'Environment'<>'' AND body->'Fact'->>'Evidence'<>'' AND body->'Fact'->>'SHA' ~ '^[0-9a-f]{40}$')
 FROM projects p WHERE p.workspace_id=$1 AND
 (p.id=$2 OR ($2::uuid IS NULL AND NOT p.archived))`, w, project)
	if err != nil {
		return nil, err
	}
	books := ledgers{}
	var id uuid.UUID
	var archived, imported, runtime bool
	_, err = pgx.ForEachRow(rows, []any{&id, &archived, &imported, &runtime}, func() error {
		l := &DeliveryLedger{}
		books[id] = l
		l.ProjectStage = Developing
		l.ReviewStage = imported && !runtime
		if runtime {
			l.ProjectStage = InUse
		}
		if archived {
			l.ProjectStage = Archived
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if project != nil && books[*project] == nil {
		return nil, pgx.ErrNoRows
	}
	if len(books) == 0 {
		return books, nil
	}
	rows, err = q.db.Query(ctx, `SELECT project_id,revision,actor_id,session_id,recorded_at,change FROM fulfillment_events
 WHERE workspace_id=$1 AND project_id=ANY($2) ORDER BY project_id,revision`, w, books.ids())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e DeliveryEvent
		var revision int64
		if err = rows.Scan(&id, &revision, &e.Actor, &e.Session, &e.At, &e.Change); err != nil {
			return nil, err
		}
		l := books[id]
		l.Revision = revision
		if err = l.Apply(e.Change, e.Session == nil, e.At); err != nil {
			return nil, err
		}
		l.observeStage(e.Change)
		l.History = append(l.History, e)
	}
	return books, rows.Err()
}

func (books ledgers) ids() []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(books))
	for id := range books {
		ids = append(ids, id)
	}
	return ids
}

func (l *DeliveryLedger) observeStage(c fulfillment.Change) {
	if l.ProjectStage != Developing {
		return
	}
	if c.Action == "runner" && c.Stage == "delivered" {
		l.ProjectStage = InUse
		l.ReviewStage = false
		return
	}
	if c.Action == "history" {
		l.ReviewStage = true
	}
	if c.Action != "result" || c.Stage != "passed" || c.Scope != "verify" || c.Evidence == "" {
		return
	}
	r := l.Releases[c.Release]
	for _, id := range r.Included {
		u := l.Plans[id].Units[r.Product]
		if u.Stage == "delivered" && u.Evidence != "" && u.Target.Environment != "" && u.Release == c.Release {
			l.ProjectStage = InUse
			l.ReviewStage = false
			return
		}
	}
}
