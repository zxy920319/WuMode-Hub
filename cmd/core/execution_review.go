package main

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/activity"
)

type executionReview struct {
	Execution, Session uuid.UUID
	State              string
	Started            time.Time
	Ended              *time.Time
	LastReport         *uuid.UUID
	VerifiedAt         *time.Time
	Review             activity.Review
	Truncated          bool
}

// Activity v1 carries no execution ID. Only use a parent turn with a stable
// alias wholly within a single execution binding. Reject the entire turn on
// overlap, even if a single call within it would have looked unambiguous.
// All joins precede aggregation, including source grant and session liveness.
const reviewSQL = `WITH events AS (
 SELECT a.session_id,a.generation,a.child_id,a.observation,
 a.observation->>'turn' AS turn,(a.observation->>'observed_at')::timestamptz AS at
 FROM session_activity a
 JOIN agent_grants g ON (g.workspace_id,g.project_id,g.id)=(a.workspace_id,a.project_id,a.grant_id)
 JOIN live_device_sessions s ON (s.workspace_id,s.project_id,s.id)=(a.workspace_id,a.project_id,a.session_id)
 JOIN projects p ON (p.workspace_id,p.id)=(a.workspace_id,a.project_id)
 WHERE a.workspace_id=$1 AND a.project_id=$2 AND NOT p.archived AND g.revoked_at IS NULL
 AND g.expires_at>statement_timestamp() AND a.observation->>'turn' IS NOT NULL
 AND EXISTS(SELECT FROM executions x WHERE (x.workspace_id,x.project_id,x.ticket_id,x.session_id)=($1,$2,$3,a.session_id))
), turns AS (
 SELECT session_id,generation,turn,min(at) AS first_at,max(at) AS last_at
 FROM events GROUP BY session_id,generation,turn
 HAVING count(*) FILTER(WHERE child_id='' AND observation->>'kind'='turn_start')=1
), bound AS (
 SELECT t.*,x.id FROM turns t JOIN executions x ON
 (x.workspace_id,x.project_id,x.ticket_id,x.session_id)=($1,$2,$3,t.session_id)
 AND t.first_at>=x.started_at AND (x.ended_at IS NULL OR t.last_at<x.ended_at)
 WHERE NOT EXISTS(SELECT FROM executions other WHERE
 (other.workspace_id,other.project_id,other.session_id)=($1,$2,x.session_id)
 AND other.id<>x.id AND other.started_at<=t.last_at AND (other.ended_at IS NULL OR other.ended_at>t.first_at))
)
SELECT x.id,x.session_id,x.state,x.started_at,x.ended_at,
 (SELECT request_id FROM remote_progress WHERE (workspace_id,project_id,execution_id)=($1,$2,x.id) ORDER BY recorded_at DESC LIMIT 1),
 (SELECT max(observed_at) FROM evidence_ledger WHERE (workspace_id,project_id,ticket_id)=($1,$2,$3)
 AND source_kind='provider_verified' AND outcome='pass' AND payload#>>'{Observation,Subject,ExecutionID}'=x.id::text),
 (SELECT jsonb_agg(observation) FROM (SELECT e.observation FROM bound b JOIN events e USING(session_id,generation,turn)
 WHERE b.id=x.id ORDER BY e.at DESC,e.observation->>'event_id' LIMIT 2001) z)
 FROM executions x WHERE (x.workspace_id,x.project_id,x.ticket_id)=($1,$2,$3)
 AND EXISTS(SELECT FROM bound b WHERE b.id=x.id)
 ORDER BY x.started_at DESC,x.id LIMIT $4 OFFSET $5`

func readReview(ctx context.Context, conn db.DBTX, w uuid.UUID, f activityFilter) ([]executionReview, error) {
	rows, err := conn.Query(ctx, reviewSQL, w, f.Project, f.Ticket, f.Limit, f.Offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []executionReview{}
	for rows.Next() {
		var rec executionReview
		var events []activity.Event
		if err := rows.Scan(&rec.Execution, &rec.Session, &rec.State, &rec.Started, &rec.Ended, &rec.LastReport, &rec.VerifiedAt, &events); err != nil {
			return nil, err
		}
		rec.Truncated = len(events) > 2000
		if rec.Truncated {
			events = events[:2000]
		}
		rec.Review = activity.ReviewEvents(events)
		list = append(list, rec)
	}
	return list, rows.Err()
}
func activityResponse(ctx context.Context, conn db.DBTX, w uuid.UUID, f activityFilter) (json.RawMessage, error) {
	if f.Ticket != uuid.Nil {
		reviews, err := readReview(ctx, conn, w, f)
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]any{"executions": reviews, "attribution": "exclusive_turn"})
	}
	page, err := readActivity(ctx, conn, w, f)
	if err != nil {
		return nil, err
	}
	return json.Marshal(page)
}
