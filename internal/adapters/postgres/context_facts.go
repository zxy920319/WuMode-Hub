package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	cp "github.com/zxy920319/WuMode-Hub/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Hub/internal/core/evidence"
)

var ErrFactsChanged = errors.New("source_changed")
var ErrFactsLimit = errors.New("facts_too_large")

// One active assignment, never the newest session in a ticket's history.
// Progress recorded before acknowledgement belongs to the previous snapshot.
const factsSQL = `SELECT coalesce(e.id::text,''),coalesce(e.workspace_report->>'base_commit',''),
 coalesce(pr.request_id::text,''),coalesce(pr.summary,''),pr.recorded_at,
 coalesce(b.version,0),coalesce(b.reason,''),b.recorded_at,
 coalesce(ack.acknowledged,e.snapshot_id) IS DISTINCT FROM $4::uuid,
 coalesce(pr.recorded_at<ack.recorded_at,false),coalesce(b.recorded_at<ack.recorded_at,false),
 EXISTS(SELECT FROM owner_stops o WHERE (o.workspace_id,o.project_id,o.ticket_id,o.version)=(w.workspace_id,w.project_id,w.id,w.row_version))
 FROM ticket_work w LEFT JOIN executions e ON
 (e.workspace_id,e.project_id,e.ticket_id,e.session_id,e.assignment_epoch)=(w.workspace_id,w.project_id,w.id,w.session_id,w.assignment_epoch)
 AND e.state='active' AND w.state IN ('in_progress','blocked')
 LEFT JOIN LATERAL (SELECT request_id,summary,recorded_at FROM remote_progress
 WHERE workspace_id=$1 AND project_id=$2 AND execution_id=e.id ORDER BY recorded_at DESC,request_id DESC LIMIT 1) pr ON true
 LEFT JOIN LATERAL (SELECT version,reason,recorded_at FROM run_events
 WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3 AND execution_id=e.id AND kind='block' AND w.state='blocked'
 ORDER BY version DESC LIMIT 1) b ON true
 LEFT JOIN LATERAL (SELECT acknowledged,recorded_at FROM run_events
 WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3 AND execution_id=e.id AND acknowledged IS NOT NULL
 ORDER BY version DESC LIMIT 1) ack ON true
 WHERE w.workspace_id=$1 AND w.project_id=$2 AND w.id=$3`

var baseSHA = regexp.MustCompile("^[0-9a-f]{40}$")
var unsafeFact = regexp.MustCompile(`(?i)(?:[a-z]:[\\/]|\\\\|(?:^|\s)[/~]|https?://|[^\s]+@|bearer\s+|(?:password|token|secret|api[_-]?key|native[_-]?id|session[_-]?id|device[_-]?id|account|credential|cookie|username)["' ]*[:=]|PRIVATE KEY|gh[pousr]_|sk-)`)

func digestFact(value string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(value))) }

// SensitiveFact applies the same exclusion policy to preview text and reports.
func SensitiveFact(text string) bool { return unsafeFact.MatchString(text) }

func reported(id, kind, text string, at *time.Time, old, expand bool) *cp.Fact {
	if id == "" || at == nil {
		return nil
	}
	f := &cp.Fact{ID: id, Kind: kind, Source: "agent_report", Outcome: "unknown", Version: digestFact(text), Historical: old, At: at.UTC().Format(time.RFC3339Nano)}
	if SensitiveFact(text) || len(text) > 1024 && !expand {
		f.Omitted = true
	} else {
		f.Summary = text
	}
	return f
}

// ContextFacts must run in a repeatable, read-only view. A missing digest
// requires refreshing context, never materializing a new execution snapshot here.
func (q *Queries) ContextFacts(ctx context.Context, t RemoteContextParams, snap uuid.UUID, version int64, expand uuid.UUID) (cp.Facts, error) {
	var f cp.Facts
	var exists bool
	if err := q.db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id=$3)", t.WorkspaceID, t.ProjectID, t.ID).Scan(&exists); err != nil {
		return f, err
	}
	if !exists {
		return f, pgx.ErrNoRows
	}
	r, err := q.resolveContext(ctx, t, false)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, ErrFactsChanged
	}
	if err != nil {
		return f, err
	}
	if r.SnapshotID != snap || r.RowVersion != version {
		return f, ErrFactsChanged
	}
	return q.factsForRow(ctx, t, r, expand)
}

func (q *Queries) factsForRow(ctx context.Context, t RemoteContextParams, r RemoteContextRow, expand uuid.UUID) (cp.Facts, error) {
	snap, version := r.SnapshotID, r.RowVersion
	var err error
	f := cp.Facts{Schema: cp.FactsSchema, TicketID: t.ID.String(), SnapshotID: snap.String(), RowVersion: version, State: r.State, Stop: "unknown", Next: "unknown", Acceptance: map[string]string{}, Records: []cp.Fact{}}
	var req Requirements
	if err = json.Unmarshal([]byte(r.CanonicalJson), &req); err != nil {
		return f, err
	}
	for _, a := range req.Ticket.Definition.Acceptance {
		f.Acceptance[a.ID] = "unknown"
	}
	var id, summary, reason string
	var block int64
	var at, blocked *time.Time
	var stale, older, prior, stopped bool
	err = q.db.QueryRow(ctx, factsSQL, t.WorkspaceID, t.ProjectID, t.ID, snap).Scan(&f.Execution, &f.Base, &id, &summary, &at, &block, &reason, &blocked, &stale, &older, &prior, &stopped)
	if err != nil {
		return f, err
	}
	if !baseSHA.MatchString(f.Base) {
		f.Base = "unknown"
	}
	if f.Execution == "" {
		f.Execution = "unknown"
	}
	if expand != uuid.Nil && id != expand.String() {
		return f, ErrFactsChanged
	}
	f.Progress = reported(id, "progress", summary, at, stale || older, expand != uuid.Nil)
	f.Block = reported(strconv.FormatInt(block, 10), "block", reason, blocked, stale || prior, false)
	switch f.State {
	case "cancelled":
		f.Stop = "cancelled"
		f.Next = "do_not_restart"
	case "blocked":
		f.Next = "check_block"
	case "done":
		f.Next = "check_evidence"
	case "todo", "backlog":
		f.Next = "review_requirements"
	case "in_progress":
		f.Next = "reconcile_execution"
	}
	if stopped {
		f.Stop = "owner_stop"
	}
	// No legacy bodies, other sessions, or project-wide history.
	var trace Trace
	trace.Observations, err = q.Evidence(ctx, t.WorkspaceID, t.ProjectID, t.ID)
	if err != nil {
		return f, err
	}
	if err = q.traceDeliveries(ctx, t.WorkspaceID, t.ProjectID, t.ID, &trace); err != nil {
		return f, err
	}
	trace.Outcomes, err = q.RecordedOutcomes(ctx, t.WorkspaceID, t.ProjectID, t.ID)
	if err != nil {
		return f, err
	}
	projectTrace(&f, trace, t.ProjectID.String())
	if err = q.requirementFacts(ctx, t, &f); err != nil {
		return f, err
	}
	if err = q.activeChecks(ctx, t, &f, stale); err != nil {
		return f, err
	}
	if err = q.deliveryFacts(ctx, t, &f); err != nil {
		return f, err
	}
	f.Availability = map[string]string{"merge": "unknown", "delivery": "unknown", "deployment": "unknown", "acceptance": "unknown", "checks": "unknown", "runtime": "unknown", "progress": "unknown", "block": "unknown"}
	for _, rec := range f.Records {
		if !rec.Historical {
			f.Availability[rec.Kind] = "recorded"
		}
	}
	for _, rec := range []*cp.Fact{f.Progress, f.Block} {
		if rec != nil && !rec.Historical {
			rec.Snapshot = f.SnapshotID
			f.Availability[rec.Kind] = "recorded"
		}
	}
	// The expanded and compact views have the same identity.
	stable := f
	if stable.Progress != nil {
		stable.Progress = reported(id, "progress", summary, at, stale || older, false)
		stable.Progress.Snapshot = f.Progress.Snapshot
	}
	body, err := json.Marshal(stable)
	if err != nil {
		return f, err
	}
	f.Revision = digestFact(string(body))
	f.AsOf = time.Now().UTC().Format(time.RFC3339Nano)
	return f, nil
}

func projectTrace(f *cp.Facts, t Trace, project string) {
	times := map[string]string{}
	for _, r := range t.Outcomes {
		times[r.ID] = r.At.UTC().Format(time.RFC3339Nano)
	}
	var subject *evidence.Subject
	for _, d := range t.Deliveries {
		g := d.Git
		current := d.Current && g.Snapshot == f.SnapshotID && baseSHA.MatchString(g.Result)
		if current {
			subject = &evidence.Subject{ProjectID: project, TicketID: f.TicketID, ExecutionID: d.Execution, SnapshotID: g.Snapshot, SnapshotSHA256: d.Digest, RepositoryID: d.Binding, ConfigurationRevision: g.BindingRevision, Ref: "refs/heads/" + g.Target, Commit: g.Result}
		}
		merged := cp.Fact{Kind: "merge", ID: d.Completion, Outcome: "merged", Source: "provider_verified", Historical: !current, Version: g.Result, Snapshot: g.Snapshot, At: times[d.Completion]}
		var prs []struct {
			PR int64 `json:"pr"`
		}
		if json.Unmarshal(g.Merges, &prs) == nil && len(prs) > 0 {
			merged.PR = prs[len(prs)-1].PR
		}
		f.Records = append(f.Records, merged)
	}
	for _, r := range t.Outcomes {
		old := r.Snapshot != f.SnapshotID || len(r.CurrentCriteria) == 0 || string(r.CurrentCriteria) == "null"
		var refs map[string]json.RawMessage
		if !old && json.Unmarshal(r.Evidence, &refs) == nil {
			for key := range f.Acceptance {
				if len(refs[key]) > 0 {
					f.Acceptance[key] = r.ID
				}
			}
		}
		f.Records = append(f.Records, cp.Fact{ID: r.ID, Snapshot: r.Snapshot, Kind: "completion", Outcome: "recorded", Source: "receipt", Historical: old, Version: digestFact(string(r.Evidence)), At: r.At.UTC().Format(time.RFC3339Nano)})
	}
	execution := f.Execution
	if execution == "unknown" {
		execution = ""
	}
	replaced := map[string]bool{}
	for _, e := range t.Observations {
		if e.Observation.SupersedesID != "" && e.Observation.Subject.SnapshotID == f.SnapshotID {
			replaced[e.Observation.SupersedesID] = true
		}
	}
	for _, e := range t.Observations {
		o := e.Observation
		s := o.Subject
		current := s.ProjectID == project && s.TicketID == f.TicketID && s.SnapshotID == f.SnapshotID && s.Commit == "" && s.ExecutionID == execution
		if subject != nil {
			current = s == *subject
		}
		f.Records = append(f.Records, cp.Fact{ID: evidenceRef(e.ID), Snapshot: s.SnapshotID, Kind: string(o.Dimension), Source: string(e.Source), Outcome: string(o.Outcome), Version: o.Digest, Historical: !current || replaced[e.ID], At: o.ObservedAt.UTC().Format(time.RFC3339Nano), Supersedes: evidenceRef(o.SupersedesID)})
	}
}

var safeRef = regexp.MustCompile("^[A-Za-z0-9._:-]{1,120}$")

func (q *Queries) requirementFacts(ctx context.Context, t RemoteContextParams, f *cp.Facts) error {
	var linked bool
	if err := q.db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM project_records WHERE workspace_id=$1 AND project_id=$2 AND kind='requirement_decision'
 AND (body::jsonb->>'Original'=$3 OR body::jsonb->>'Successor'=$3))`, t.WorkspaceID, t.ProjectID, t.ID.String()).Scan(&linked); err != nil || !linked {
		return err
	}
	g, err := q.requirementGraph(ctx, t.WorkspaceID, t.ProjectID)
	if err != nil {
		return err
	}
	appendLinks(f, g, t.ID)
	return nil
}

func appendLinks(f *cp.Facts, g requirementGraph, id uuid.UUID) {
	for _, e := range g.events {
		if _, ok := g.active[e.ID]; !ok || e.Original != id && e.Successor != id {
			continue
		}
		other, state := e.Successor, "superseded_by"
		if e.Relation == "duplicates" {
			state = "duplicate_of"
		}
		if id == e.Successor {
			other, state = e.Original, e.Relation
		}
		if _, ok := g.tickets[other]; !ok {
			continue
		}
		if e.Coverage != "full" || !g.current(e) {
			state = "review_" + state
		}
		f.Records = append(f.Records, cp.Fact{ID: e.ID.String(), Kind: "requirement_link", Source: "requirement_decision", Outcome: state, RelatedTicket: other.String(), At: e.At.UTC().Format(time.RFC3339Nano), Version: fmt.Sprintf("%d-%d", e.OriginalVersion, e.SuccessorVersion)})
	}
}

func evidenceRef(id string) string {
	if id == "" || safeRef.MatchString(id) && !unsafeFact.MatchString(id) {
		return id
	}
	return "ref:" + digestFact(id)
}

func (q *Queries) activeChecks(ctx context.Context, t RemoteContextParams, f *cp.Facts, stale bool) error {
	if f.Execution == "unknown" {
		return nil
	}
	rows, err := q.db.Query(ctx, `SELECT DISTINCT ON (criterion) criterion,request_id::text,at,
 encode(sha256(convert_to(evidence,'UTF8')),'hex'),
 EXISTS(SELECT FROM run_events e WHERE e.workspace_id=$1 AND e.project_id=$2 AND e.ticket_id=$3 AND e.execution_id=c.execution_id AND e.acknowledged IS NOT NULL AND e.recorded_at>c.at)
 FROM partial_checks c WHERE workspace_id=$1 AND project_id=$2 AND execution_id=$4
 ORDER BY criterion,at DESC,request_id DESC`, t.WorkspaceID, t.ProjectID, t.ID, f.Execution)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var criterion, id, hash string
		var at time.Time
		var older bool
		if err := rows.Scan(&criterion, &id, &at, &hash, &older); err != nil {
			return err
		}
		if _, ok := f.Acceptance[criterion]; !ok {
			continue
		}
		if !stale && !older {
			f.Acceptance[criterion] = id
		}
		f.Records = append(f.Records, cp.Fact{ID: id, Criterion: criterion, Kind: "criterion", Source: "agent_report", Outcome: "reported", Version: hash, At: at.UTC().Format(time.RFC3339Nano), Historical: stale || older})
	}
	return rows.Err()
}

// Keep a release result separate from the verified Git receipt. Only explicit
// inclusion links count, and results preceding the current plan are historical.
func (q *Queries) deliveryFacts(ctx context.Context, t RemoteContextParams, f *cp.Facts) error {
	rows, err := q.db.Query(ctx, `SELECT revision, recorded_at, change->>'Stage',
 encode(sha256(convert_to(change->>'Evidence','UTF8')),'hex'),
 revision < coalesce((SELECT max(revision) FROM fulfillment_events WHERE workspace_id=$1 AND project_id=$2
 AND change->>'Action'='plan' AND change->'Tickets' ? $3::text),0)
 FROM fulfillment_events WHERE workspace_id=$1 AND project_id=$2 AND change->>'Action'='result'
 AND change->'Included' ? $3::text AND change->'Tickets' ? $3::text ORDER BY revision`, t.WorkspaceID, t.ProjectID, t.ID.String())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var rev int64
		var at time.Time
		var stage, hash string
		var old bool
		if err := rows.Scan(&rev, &at, &stage, &hash, &old); err != nil {
			return err
		}
		f.Records = append(f.Records, cp.Fact{ID: strconv.FormatInt(rev, 10), Kind: "delivery", Source: "release_result", Outcome: stage, Version: hash, At: at.UTC().Format(time.RFC3339Nano), Historical: old})
	}
	return rows.Err()
}
