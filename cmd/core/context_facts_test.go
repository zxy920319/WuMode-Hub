package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	cp "github.com/zxy920319/WuMode-Hub/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Hub/internal/core/evidence"
	"github.com/zxy920319/WuMode-Hub/internal/core/fulfillment"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

func readFacts(t *testing.T, req remote.Request, response remote.Response) cp.Facts {
	t.Helper()
	var f cp.Facts
	if err := json.Unmarshal(response.Context, &f); err != nil {
		t.Fatal(err)
	}
	if f.Schema != cp.FactsSchema || f.TicketID != req.Ticket.String() || f.SnapshotID != req.Snapshot.String() || f.RowVersion != req.Version || f.Revision == "" || f.AsOf == "" {
		t.Fatal("missing or mismatched facts identity")
	}
	return f
}
func hasFact(f cp.Facts, kind, source, outcome string, historical bool) bool {
	for _, r := range f.Records {
		if r.Kind == kind && r.Source == source && r.Outcome == outcome && r.Historical == historical && r.ID != "" {
			return true
		}
	}
	return false
}

// A05 uses the real remote report command and its idempotent retry, not a row-version mutation.
func testFactsReports(t *testing.T, send func(string, string, remote.Request, int) remote.Response, token string, req remote.Request) cp.Facts {
	t.Helper()
	base := remote.Request{Ticket: req.Ticket, Snapshot: req.Snapshot, Version: req.Version}
	read := func(in remote.Request) cp.Facts {
		t.Helper()
		out := send("context-facts", token, in, 200)
		if bytes.Contains(out.Context, []byte("private-needle")) || bytes.Contains(out.Context, []byte("isolated")) {
			t.Fatal("private report or workspace path exposed")
		}
		return readFacts(t, in, out)
	}
	report := func(summary string) remote.Request {
		t.Helper()
		in := base
		in.Key, in.Execution, in.Summary = uuid.New(), req.Execution, summary
		send("report", token, in, 200)
		return in
	}
	expand := func(id string) remote.Request {
		in := base
		in.Kind, in.Object = "report", uuid.MustParse(id)
		return in
	}
	first := read(base)
	if first.Execution != req.Execution.String() || first.Progress != nil || first.Base != strings.Repeat("c", 40) {
		t.Fatal("incorrect initial execution")
	}
	conflict := base
	conflict.Version++
	send("context-facts", token, conflict, 409)
	conflict = base
	conflict.Snapshot = uuid.New()
	send("context-facts", token, conflict, 409)
	long := report(strings.Repeat("长", 420))
	compact := read(base)
	if compact.Progress == nil || compact.Progress.ID != long.Key.String() || compact.Progress.Version == "" || compact.Progress.Summary != "" || !compact.Progress.Omitted || compact.Revision == first.Revision {
		t.Fatal("long report should be a versioned reference")
	}
	full := read(expand(compact.Progress.ID))
	if full.Progress == nil || full.Progress.Summary != long.Summary || full.Revision != compact.Revision || full.Progress.Omitted {
		t.Fatal("report expansion lost text or changed identity")
	}
	secret := report("username=private-needle")
	send("context-facts", token, expand(compact.Progress.ID), 409)
	if got := read(expand(secret.Key.String())); got.Progress == nil || !got.Progress.Omitted || got.Progress.Summary != "" {
		t.Fatal("expansion exposed restricted progress")
	}
	update := report("Previous attempt failed. Check receipt.")
	after := read(base)
	send("report", token, update, 200)
	again := read(base)
	if after.Progress == nil || after.Progress.Source != "agent_report" || after.Progress.Outcome != "unknown" || after.Progress.ID != update.Key.String() || after.Progress.Summary != update.Summary || after.Progress.Historical || after.Revision == compact.Revision || again.Revision != after.Revision {
		t.Fatal("A05: wrong current report, implied verification, or unstable revision after replay")
	}
	return after
}

// Read-only P and ungranted Q deliberately share a reserved key and UUID.
// Seed two snapshots to distinguish historical evidence from current observations.
func TestContextFactsPostgres(t *testing.T) {
	pool := migratedTestPool(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string, args ...any) { t.Helper(); _, err := pool.Exec(ctx, sql, args...); must(err) }
	w, p, other, ticket := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	store := db.Owners{Pool: pool, Workspace: w}
	pass := uuid.NewString()
	must(store.Bootstrap(ctx, pass))
	cookie, err := store.Login(ctx, pass)
	must(err)
	owner, err := store.Resolve(ctx, cookie)
	must(err)
	h, err := ownerHandler(store, "https://core.test", "")
	must(err)
	h.keys = testKeys{}
	q := db.New(pool)
	for id, name := range map[uuid.UUID]string{p: "FACTP", other: "FACTQ"} {
		_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: id, ProjectKey: name, Name: name, DefaultTicketType: "code"})
		must(err)
		exec("INSERT INTO ticket_numbers(workspace_id,project_id,ticket_id,ticket_key) VALUES($1,$2,$3,'OLD-001')", w, id, ticket)
		must(q.RegisterTicket(ctx, db.RegisterTicketParams{WorkspaceID: w, ProjectID: id, ID: ticket}))
	}
	snapshot := func(project uuid.UUID, title string, at time.Time) uuid.UUID {
		t.Helper()
		id := uuid.New()
		data := fmt.Sprintf(`{"ready":true,"leaf":true,"ticket":{"type":"code","id":"%s","title":"%s","definition":{"acceptance":[{"id":"AC-1","required":true}]}}}`, ticket, title)
		must(q.StoreSnapshot(ctx, db.StoreSnapshotParams{WorkspaceID: w, ProjectID: project, TicketID: ticket, ID: id, CanonicalJson: data, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(data))), CreatedAt: pgtype.Timestamptz{Time: at, Valid: true}}))
		return id
	}
	now := time.Now()
	old := snapshot(p, "previous", now.Add(-time.Hour))
	snap := snapshot(p, "manual completion", now)
	hidden := snapshot(other, "private-needle", now)
	exec("INSERT INTO owner_board_moves(workspace_id,project_id,ticket_id,version,actor_id,previous_state,state,note) VALUES($1,$2,$3,2,$4,'todo','done','private-needle')", w, p, ticket, uuid.MustParse(owner.ActorID))
	exec("UPDATE ticket_work SET state='done',row_version=2 WHERE workspace_id=$1 AND project_id=$2 AND id=$3", w, p, ticket)
	sid, _ := registerBoundSession(t, ctx, q, w, p, "private-needle", "/home/private-needle")
	grants := db.Grants{Owners: store, Keys: h.keys}
	ownerSession := uuid.MustParse(owner.SessionID)
	grant, token, err := grants.Issue(ctx, ownerSession, db.GrantRequest{Session: sid, Project: p, Scopes: []authority.Scope{authority.Read}, Expires: now.Add(time.Hour)})
	must(err)
	request := func(in remote.Request, want int) remote.Response {
		t.Helper()
		in.Native = "private-needle"
		body, err := json.Marshal(in)
		must(err)
		r := httptest.NewRequest("POST", remote.Prefix+"context-facts", bytes.NewReader(body))
		r.TLS = &tls.ConnectionState{}
		r.Host = "core.test"
		r.Header.Set("Origin", "https://core.test")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("WuMode-Version", remote.Version)
		r.Header.Set("Authorization", "Bearer "+token)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, r)
		if rr.Code != want {
			t.Fatalf("facts status %d, want %d", rr.Code, want)
		}
		if bytes.Contains(rr.Body.Bytes(), []byte("private-needle")) || rr.Body.Len() > cp.FactsLimit {
			t.Fatal("unapproved field or oversized response")
		}
		if want == 422 && !bytes.Contains(rr.Body.Bytes(), []byte("facts_too_large")) {
			t.Fatal("oversized facts should identify the limit, not return partial data")
		}
		var out remote.Response
		if want == 200 {
			if rr.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("cacheable facts")
			}
			must(json.Unmarshal(rr.Body.Bytes(), &out))
		}
		return out
	}
	in := remote.Request{Project: p, Ticket: ticket, Snapshot: snap, Version: 2}
	read := func() cp.Facts { t.Helper(); return readFacts(t, in, request(in, 200)) }
	first := read()
	if first.State != "done" || first.Execution != "unknown" || first.Acceptance["AC-1"] != "unknown" || len(first.Records) != 0 {
		t.Fatal("A06: manual completion inferred verification or delivery")
	}
	for _, kind := range []string{"merge", "delivery", "deployment", "acceptance", "checks", "runtime", "progress", "block"} {
		if first.Availability[kind] != "unknown" {
			t.Fatalf("manual completion with no evidence must show unknown %s", kind)
		}
	}
	cross := in
	cross.Project, cross.Snapshot = other, hidden
	request(cross, 404)
	cross.Project = p
	request(cross, 409)
	cross = in
	cross.Ticket = uuid.New()
	request(cross, 404)
	forged := in
	forged.Task = json.RawMessage(`{"owner":true}`)
	request(forged, 400)
	observe := func(project, snapshot uuid.UUID, source evidence.ReportSource, dimension evidence.Dimension, outcome evidence.Outcome) {
		t.Helper()
		var digest string
		must(pool.QueryRow(ctx, "SELECT digest FROM context_snapshots WHERE id=$1", snapshot).Scan(&digest))
		e := evidence.Report{ID: uuid.NewString(), ActorID: "private-needle", Source: source, Observation: evidence.Observation{
			Subject:     evidence.Subject{ProjectID: project.String(), TicketID: ticket.String(), SnapshotID: snapshot.String(), SnapshotSHA256: digest},
			ArtifactRef: "/home/private-needle", Dimension: dimension, Outcome: outcome, ObservedAt: now, Digest: strings.Repeat("a", 64)}}
		exec(`INSERT INTO evidence_ledger(workspace_id,project_id,ticket_id,snapshot_id,evidence_id,dimension,source_kind,source_identity,external_id,observed_at,digest,outcome,payload)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,'',$9,$10,$11,$12)`, w, project, ticket, snapshot, e.ID, dimension, source, e.ActorID, now, e.Observation.Digest, outcome, e)
	}
	observe(other, hidden, evidence.RuntimeObservation, evidence.Deployment, evidence.Pass)
	if after := read(); after.Revision != first.Revision || len(after.Records) != 0 {
		t.Fatal("unrelated project changed P facts")
	}
	observe(p, old, evidence.OwnerConfirmation, evidence.Acceptance, evidence.Pass)
	observe(p, snap, evidence.AgentReport, evidence.Acceptance, evidence.Pass)
	observe(p, snap, evidence.OwnerConfirmation, evidence.Acceptance, evidence.Fail)
	f := read()
	t.Run("owner preview and CLI facts parity", func(t *testing.T) {
		testOwnerPreview(t, h, p, ticket, cookie, f)
	})
	if f.Revision == first.Revision || f.Acceptance["AC-1"] != "unknown" || len(f.Records) != 3 ||
		!hasFact(f, "acceptance", "owner_confirmation", "pass", true) ||
		!hasFact(f, "acceptance", "agent_report", "pass", false) ||
		!hasFact(f, "acceptance", "owner_confirmation", "fail", false) {
		t.Fatal("A06: current failure, self-report and historical success were conflated")
	}
	deliver := func(revision int, change fulfillment.Change) {
		t.Helper()
		exec(`INSERT INTO fulfillment_events(workspace_id,project_id,revision,actor_id,recorded_at,change)
 VALUES($1,$2,$3,$4,now(),$5)`, w, p, revision, uuid.MustParse(owner.ActorID), change)
	}
	ids := []string{ticket.String()}
	result := fulfillment.Change{Action: "result", Tickets: ids, Stage: "passed", Evidence: "private-needle"}
	deliver(1, result)
	if read().Revision != f.Revision {
		t.Fatal("release affected an excluded ticket")
	}
	result.Included = ids
	deliver(2, result)
	if current := read(); !hasFact(current, "delivery", "release_result", "passed", false) || current.Availability["delivery"] != "recorded" || current.Availability["deployment"] != "unknown" {
		t.Fatal("release result lost or conflated with deployment")
	}
	deliver(3, fulfillment.Change{Action: "plan", Tickets: ids})
	if current := read(); !hasFact(current, "delivery", "release_result", "passed", true) || current.Availability["delivery"] != "unknown" {
		t.Fatal("previous release presented as evidence for a newer plan")
	}
	exec(`INSERT INTO fulfillment_events(workspace_id,project_id,revision,actor_id,recorded_at,change)
 SELECT $1,$2,n,$3,now(),$4 FROM generate_series(4,404) n`, w, p, uuid.MustParse(owner.ActorID), result)
	request(in, 422)
	must(grants.RevokeGrant(ctx, ownerSession, grant))
	request(in, 401)
}
