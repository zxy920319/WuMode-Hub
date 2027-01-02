package main

import (
	"context"
	"encoding/json"

	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Only conditional board reads with a ticket target, Read scope and a
// repeatable-read transaction belong here. Duplicate keys fail at compile time.
type ticketQuery struct {
	target  db.RemoteContextParams
	session db.CollaborationSession
	request remote.Request
}

type ticketRead func(context.Context, *db.Queries, ticketQuery) (json.RawMessage, int64, error)

var ticketReads = map[string]ticketRead{
	"milestone_progress": func(ctx context.Context, q *db.Queries, query ticketQuery) (json.RawMessage, int64, error) {
		progress, err := q.MilestoneProgress(ctx, query.target)
		if err != nil {
			return nil, 0, err
		}
		raw, err := json.Marshal(progress)
		return raw, progress.Version, err
	},
	"milestone_results": func(ctx context.Context, q *db.Queries, query ticketQuery) (json.RawMessage, int64, error) {
		view, err := q.MilestoneResults(ctx, query.target)
		if err != nil {
			return nil, 0, err
		}
		raw, err := json.Marshal(view)
		return raw, 0, err
	},
	// Receipt verification hashes the original completion request, including evidence.
	"delivery_gaps": func(ctx context.Context, q *db.Queries, query ticketQuery) (json.RawMessage, int64, error) {
		return q.DeliveryGaps(ctx, query.target, query.session.ID, query.session.ActorID, query.request)
	},
}
