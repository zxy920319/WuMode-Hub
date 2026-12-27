package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/core/evidence"
	"time"
)

type TraceTicket struct {
	Key   string
	ID    uuid.UUID
	Label string
}
type TraceStep struct{ Snapshot, Execution, Digest string }
type TraceDelivery struct {
	Completion, Execution, Digest, Binding string
	Current                                bool
	Git                                    VerifiedDelivery
}
type Trace struct {
	Outcomes              []RecordedOutcome
	TicketKey             string
	Deliveries            []TraceDelivery
	CurrentObservationIDs []string
	Missing               []string
	LegacyStatus          string
	Ticket                uuid.UUID
	Steps                 []TraceStep
	Observations          []evidence.Entry
	Legacy                []evidence.Legacy
}

func (q *Queries) TraceTickets(ctx context.Context, w, p uuid.UUID) ([]TraceTicket, error) {
	rows, err := q.db.Query(ctx, `SELECT n.ticket_key,t.id,concat_ws(' · ',n.ticket_key,nullif(left(coalesce(c.title,o.title),150),''))
 FROM ticket_work t JOIN ticket_numbers n ON (n.workspace_id,n.project_id,n.ticket_id)=(t.workspace_id,t.project_id,t.id)
 LEFT JOIN owner_captures o ON (o.workspace_id,o.project_id,o.id)=(t.workspace_id,t.project_id,t.id)
 LEFT JOIN LATERAL (
 SELECT replace(canonical_json,E'\\u0000',E'\\u0001')::json #>> '{ticket,title}' AS title
 FROM context_snapshots WHERE workspace_id=t.workspace_id AND project_id=t.project_id AND ticket_id=t.id ORDER BY created_at DESC,id DESC LIMIT 1
 ) c ON true WHERE t.workspace_id=$1 AND t.project_id=$2 ORDER BY 3,t.id`, w, p)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[TraceTicket])
}
func (q *Queries) Trace(ctx context.Context, w, p, t uuid.UUID) (Trace, error) {
	var trace Trace
	if err := q.db.QueryRow(ctx, "SELECT t.id,n.ticket_key FROM ticket_work t JOIN ticket_numbers n ON (n.workspace_id,n.project_id,n.ticket_id)=(t.workspace_id,t.project_id,t.id) WHERE t.workspace_id=$1 AND t.project_id=$2 AND t.id=$3", w, p, t).Scan(&trace.Ticket, &trace.TicketKey); err != nil {
		return Trace{}, err
	}
	rows, err := q.db.Query(ctx, `SELECT c.id::text,coalesce(x.id::text,''),c.digest FROM context_snapshots c
 LEFT JOIN executions x ON x.workspace_id=c.workspace_id AND x.project_id=c.project_id AND x.ticket_id=c.ticket_id AND x.snapshot_id=c.id
 WHERE c.workspace_id=$1 AND c.project_id=$2 AND c.ticket_id=$3 ORDER BY c.created_at DESC,x.started_at DESC,c.id`, w, p, t)
	if err != nil {
		return Trace{}, err
	}
	trace.Steps, err = pgx.CollectRows(rows, pgx.RowToStructByPos[TraceStep])
	if err != nil {
		return Trace{}, err
	}
	trace.Observations, err = q.Evidence(ctx, w, p, t)
	if err != nil {
		return Trace{}, err
	}
	if err = q.traceDeliveries(ctx, w, p, t, &trace); err != nil {
		return Trace{}, err
	}
	trace.Outcomes, err = q.RecordedOutcomes(ctx, w, p, t)
	if err != nil {
		return Trace{}, err
	}
	// Project only hashes and references, never raw imported records.
	rows, err = q.db.Query(ctx, `SELECT collection,ordinal,coalesce(source_id,''),sha256 FROM legacy_records
 WHERE workspace_id=$1 AND record->>'project_id'=$2 AND record->>'ticket_id'=$3
 ORDER BY collection,ordinal`, w, p.String(), t.String())
	if err != nil {
		return Trace{}, err
	}
	trace.Legacy, err = pgx.CollectRows(rows, pgx.RowToStructByPos[evidence.Legacy])
	if len(trace.Legacy) > 0 {
		trace.LegacyStatus = "legacy_unverified"
	}
	return trace, err
}

// Keep completion proofs separate from the append-only observation ledger.
func (q *Queries) traceDeliveries(ctx context.Context, w, p, t uuid.UUID, trace *Trace) error {
	rows, err := q.db.Query(ctx, `WITH ticket AS (
 SELECT tw.*, (SELECT c.id::text FROM context_snapshots c WHERE c.workspace_id=$1 AND c.project_id=$2 AND c.ticket_id=$3 ORDER BY created_at DESC,id DESC LIMIT 1) snap
 FROM ticket_work tw WHERE workspace_id=$1 AND project_id=$2 AND id=$3
 ), proofs AS (
 SELECT r.id completion,e.id::text execution,r.payload::jsonb->'git' git,
 e.assignment_epoch=t.assignment_epoch AND e.state='completed' AND r.payload::jsonb->>'snapshot_id'=t.snap eligible
 FROM ticket t JOIN executions e ON (e.workspace_id,e.project_id,e.ticket_id)=(t.workspace_id,t.project_id,t.id)
 JOIN execution_results r ON (r.workspace_id,r.project_id,r.execution_id)=(e.workspace_id,e.project_id,e.id)
 UNION ALL
 SELECT g.id,'',g.git::jsonb,g.version=t.row_version FROM ticket t JOIN group_decisions g
 ON (g.workspace_id,g.project_id,g.ticket_id)=(t.workspace_id,t.project_id,t.id)
 )
 SELECT d.completion::text,d.execution,coalesce(c.digest,''),coalesce(b.binding_id::text,''),
 coalesce(t.state='done' AND d.eligible AND d.git->>'Snapshot'=t.snap AND b.binding_id IS NOT NULL,false),d.git
 FROM proofs d CROSS JOIN ticket t
 LEFT JOIN context_snapshots c ON c.workspace_id=$1 AND c.project_id=$2 AND c.ticket_id=$3 AND c.id::text=d.git->>'Snapshot'
 LEFT JOIN repository_bindings b ON b.workspace_id=$1 AND b.project_id=$2 AND b.github_id::text=d.git->>'Repository' AND b.revision::text=d.git->>'BindingRevision'
 WHERE jsonb_typeof(d.git)='object' ORDER BY 5 DESC,1`, w, p, t)
	if err != nil {
		return err
	}
	trace.Deliveries, err = pgx.CollectRows(rows, pgx.RowToStructByPos[TraceDelivery])
	if err != nil {
		return err
	}
	trace.classify(p)
	return nil
}
func (trace *Trace) classify(p uuid.UUID) {
	seen := map[evidence.Dimension]bool{}
	var current *evidence.Subject
	for _, d := range trace.Deliveries {
		if !d.Current {
			continue
		}
		g := d.Git
		current = &evidence.Subject{ProjectID: p.String(), TicketID: trace.Ticket.String(), ExecutionID: d.Execution, SnapshotID: g.Snapshot, SnapshotSHA256: d.Digest, RepositoryID: d.Binding, ConfigurationRevision: g.BindingRevision, Ref: "refs/heads/" + g.Target, Commit: g.Result}
		seen[evidence.Integration] = true
		break
	}
	for _, e := range trace.Observations {
		s := e.Observation.Subject
		if current != nil {
			if s != *current {
				continue
			}
		} else if s.Commit != "" || len(trace.Deliveries) > 0 || len(trace.Steps) == 0 || s.SnapshotID != trace.Steps[0].Snapshot || s.ExecutionID != trace.Steps[0].Execution || s.SnapshotSHA256 != trace.Steps[0].Digest {
			continue
		}
		trace.CurrentObservationIDs = append(trace.CurrentObservationIDs, e.ID)
		seen[e.Observation.Dimension] = true
	}
	for _, d := range []evidence.Dimension{evidence.Integration, evidence.Checks, evidence.Acceptance, evidence.Deployment, evidence.Runtime} {
		if !seen[d] {
			trace.Missing = append(trace.Missing, string(d))
		}
	}
}

// RecordedOutcome is a historical receipt, never inferred from the board lane.
type RecordedOutcome struct {
	Snapshot        string `json:"-"`
	ID              string
	At              time.Time
	Summary         string
	Evidence        json.RawMessage
	Merges          json.RawMessage
	CurrentCriteria json.RawMessage `json:",omitempty"`
}

func (q *Queries) RecordedOutcomes(ctx context.Context, w, p, t uuid.UUID) ([]RecordedOutcome, error) {
	rows, err := q.db.Query(ctx, `WITH latest AS (
 SELECT tw.state,tw.assignment_epoch,tw.row_version,c.id::text snap,
 c.canonical_json::json#>'{ticket,definition,acceptance}' criteria
 FROM ticket_work tw LEFT JOIN LATERAL (
 SELECT id,canonical_json FROM context_snapshots WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3
 ORDER BY created_at DESC,id DESC LIMIT 1
 ) c ON true WHERE tw.workspace_id=$1 AND tw.project_id=$2 AND tw.id=$3
 )
 SELECT coalesce(r.payload->>'snapshot_id',''), r.id::text, r.recorded_at, coalesce(r.payload->>'summary',''), r.payload->'evidence', r.payload#>'{git,Merges}',
 CASE WHEN l.state='done' AND e.assignment_epoch=l.assignment_epoch AND e.state='completed'
 AND r.payload->>'snapshot_id'=l.snap THEN l.criteria END
 FROM executions e JOIN execution_results r USING(workspace_id,project_id) CROSS JOIN latest l
 WHERE (e.workspace_id,e.project_id,e.ticket_id)=($1,$2,$3) AND r.execution_id=e.id
 UNION ALL SELECT coalesce(g.git->>'Snapshot',''),g.id::text,g.recorded_at,g.summary,g.evidence::json,(g.git->'Merges')::json,
 CASE WHEN l.state='done' AND g.version=l.row_version AND g.git->>'Snapshot'=l.snap THEN l.criteria END
 FROM group_decisions g CROSS JOIN latest l WHERE (g.workspace_id,g.project_id,g.ticket_id)=($1,$2,$3)
 ORDER BY 3 DESC,2`, w, p, t)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[RecordedOutcome])
}
