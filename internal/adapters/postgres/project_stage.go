package postgres

import (
	"context"
	"github.com/google/uuid"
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

func (q *Queries) initialStage(ctx context.Context, w, p uuid.UUID, l *DeliveryLedger) error {
	var archived, imported, runtime bool
	err := q.db.QueryRow(ctx, `SELECT archived,
 EXISTS(SELECT FROM legacy_records WHERE workspace_id=$1 AND collection='projects' AND source_id=$2::uuid::text),
 EXISTS(SELECT FROM delivery_history WHERE workspace_id=$1 AND project_id=$2 AND source='fact'
 AND body->'Fact'->>'Kind'='runtime' AND body->'Fact'->>'Coverage'='pass'
 AND body->'Fact'->>'Environment'<>'' AND body->'Fact'->>'Evidence'<>'' AND body->'Fact'->>'SHA' ~ '^[0-9a-f]{40}$')
 FROM projects WHERE workspace_id=$1 AND id=$2`, w, p).Scan(&archived, &imported, &runtime)
	if err != nil {
		return err
	}
	l.ProjectStage = Developing
	l.ReviewStage = imported && !runtime
	if runtime {
		l.ProjectStage = InUse
	}
	if archived {
		l.ProjectStage = Archived
	}
	return nil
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
