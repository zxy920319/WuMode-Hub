package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/activity"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

func TestSessionActivityPostgres(t *testing.T) {
	pool := migratedTestPool(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string, args ...any) { t.Helper(); _, err := pool.Exec(ctx, sql, args...); must(err) }
	ws, p, other := uuid.New(), uuid.New(), uuid.New()
	store := db.Owners{Pool: pool, Workspace: ws}
	must(store.Bootstrap(ctx, uuid.NewString()))
	browser, err := store.OpenBrowserSession(ctx)
	must(err)
	auth, err := store.Resolve(ctx, browser)
	must(err)
	owner := uuid.MustParse(auth.SessionID)
	q := db.New(pool)
	for id, key := range map[uuid.UUID]string{p: "ONE", other: "TWO"} {
		_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: ws, ID: id, ProjectKey: key, Name: key, DefaultTicketType: "general"})
		must(err)
	}
	h := ownerServer{store: store, keys: testKeys{}, host: "core.test", origin: "https://core.test", app: &installedCalendar{project: p}}
	g := db.Grants{Owners: store, Keys: h.keys}
	native := uuid.NewString()
	sid, device := registerBoundSession(t, ctx, q, ws, p, native, "private-worktree")
	grant := func(project, session uuid.UUID, shared bool) (uuid.UUID, string) {
		t.Helper()
		id, token, e := g.Issue(ctx, owner, db.GrantRequest{Session: session, Project: project, CodexDevice: shared, Scopes: []authority.Scope{authority.Read, authority.ExecutionReport}, Expires: time.Now().Add(time.Hour)})
		must(e)
		return id, token
	}
	writer, token := grant(p, sid, true)
	_, reader, err := g.Issue(ctx, owner, db.GrantRequest{Session: sid, Project: p, Scopes: []authority.Scope{authority.Read}, Expires: time.Now().Add(time.Hour)})
	must(err)
	call := func(token string, in remote.Request, want int) remote.Response {
		t.Helper()
		raw, e := json.Marshal(in)
		must(e)
		req := httptest.NewRequest("POST", remote.Prefix+"manage", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("WuMode-Version", "1")
		rec := httptest.NewRecorder()
		h.remote(rec, req)
		if rec.Code != want {
			t.Fatalf("%s got %d want %d", in.Kind, rec.Code, want)
		}
		var out remote.Response
		if want == 200 {
			must(json.Unmarshal(rec.Body.Bytes(), &out))
			if !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") || strings.Contains(rec.Body.String(), native) || strings.Contains(rec.Body.String(), "private-") {
				t.Fatal("cache or raw content exposed")
			}
		}
		return out
	}
	base := time.Now().UTC().Add(-time.Second)
	event := func(kind string, gen, seq int64) activity.Event {
		return activity.Event{ID: uuid.NewString(), Version: 1, Kind: kind, Generation: gen, Sequence: seq, TTL: 120, ObservedAt: base}
	}
	observation := func(e activity.Event) remote.Request {
		raw, err := json.Marshal(e)
		must(err)
		return remote.Request{Project: p, Native: native, Kind: "activity_observe", Key: uuid.MustParse(e.ID), Task: raw}
	}
	read := func(filter string) activityPage {
		t.Helper()
		out := call(reader, remote.Request{Kind: "activity_snapshot", Project: p, Native: native, Task: json.RawMessage(filter)}, 200)
		var page activityPage
		must(json.Unmarshal(out.Context, &page))
		return page
	}
	route := func(path string, signedIn bool, want int) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", boardPath+path, nil)
		req.Host, req.TLS = h.host, &tls.ConnectionState{}
		if signedIn {
			req.AddCookie(&http.Cookie{Name: ownerCookie, Value: browser})
		}
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s got %d, want %d", path, rec.Code, want)
		}
		return rec
	}
	route("/activity?limit=5", true, 200)
	route("/activity?limit=5", false, 401)
	route("/activity?limit=5&limit=10", true, 400)
	route("/activity?extra=1", true, 400)
	route("/activity/extra?limit=5", true, 403)
	own := func(filter string) activityPage {
		t.Helper()
		rec := route("/activity"+filter, true, 200)
		var page activityPage
		must(json.Unmarshal(rec.Body.Bytes(), &page))
		return page
	}
	first := observation(event("turn_start", 2, 1))
	call(reader, first, 403)
	foreign := first
	foreign.Project = other
	call(token, foreign, 404)
	injection := first
	injection.Task = json.RawMessage(`{"device_id":"spoof","prompt":"private-text"}`)
	call(token, injection, 400)
	injection = first
	injection.Ticket = uuid.New()
	call(token, injection, 400)
	if read("{}").Total != 0 {
		t.Fatal("invalid observations persisted")
	}
	out := call(token, first, 200)
	if !bytes.Contains(out.Context, []byte(first.Key.String())) || !bytes.Contains(out.Context, []byte(`"accepted":true`)) {
		t.Fatal("missing receipt")
	}
	call(token, first, 200)
	conflict := observation(event("session_end", 2, 1))
	call(token, conflict, 409)
	wait := event("wait_approval", 1, 1)
	wait.TTL = 60
	second := observation(wait)
	second.Native = uuid.NewString()
	secondSession := call(token, second, 200).Session
	page := read(`{"limit":1}`)
	if page.Registered != 2 || page.Total != 2 || len(page.Items) != 1 || page.Counts["waiting"] != 1 || page.Counts["running"] != 1 {
		t.Fatalf("concurrent page %+v", page)
	}
	if len(page.Devices) != 0 || len(page.Agents) != 0 {
		t.Fatal("owner filters in remote response")
	}
	filters := own("?state=idle&limit=1")
	if filters.Total != 0 || filters.Devices[device] != "PC" || len(filters.Agents) != 1 || filters.Agents[0] != "codex" {
		t.Fatal("missing authorized filter options")
	}
	if page.ValidUntil == nil || !page.ValidUntil.Equal(base.Add(60*time.Second)) {
		t.Fatal("expected earliest activity expiry before pagination")
	}
	if own("?agent=codex&device_id=" + device.String() + "&limit=1&offset=1").Items[0].Bindings[0].Session == page.Items[0].Bindings[0].Session {
		t.Fatal("page repeated")
	}
	call(token, observation(event("session_end", 1, 8)), 200)
	call(token, observation(event("tool_start", 2, 2)), 200)
	call(token, observation(event("heartbeat", 2, 4)), 200)
	call(token, observation(event("wait_user", 2, 3)), 200)
	page = read(`{"session_id":"` + sid.String() + `"}`)
	if page.Total != 1 || page.Items[0].WaitingFor != "user" || page.Items[0].Sequence != 4 || page.Items[0].LastTool.IsZero() {
		t.Fatal("out-of-order generation/heartbeat", page)
	}
	child := event("child_start", 2, 1)
	child.Child = uuid.NewString()
	call(token, observation(child), 200)
	if page = read(`{"state":"running"}`); page.Total != 1 || page.Items[0].Child != child.Child || page.Registered != 3 {
		t.Fatal("child mixed with parent")
	}
	stale := event("turn_start", 3, 1)
	stale.ObservedAt = base.Add(-time.Hour)
	call(token, observation(stale), 200)
	call(token, observation(event("heartbeat", 3, 2)), 200)
	if page = read(`{"state":"unknown"}`); page.Total != 1 || !page.Items[0].Expired || page.Items[0].Connection != "connected" {
		t.Fatal("heartbeat changed progress")
	}
	ticket, otherTicket, snapshot, run := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec("INSERT INTO ticket_work(workspace_id,project_id,id,session_id,state,assignment_epoch) VALUES ($1,$2,$3,$4,'blocked',1),($1,$2,$5,$4,'todo',1)", ws, p, ticket, sid, otherTicket)
	exec("INSERT INTO context_snapshots(workspace_id,project_id,ticket_id,id,canonical_json,digest) VALUES ($1,$2,$3,$4,$5,encode(sha256(convert_to($5,'UTF8')),'hex'))", ws, p, ticket, snapshot, `{"ticket":{"id":"`+ticket.String()+`"}}`)
	exec("INSERT INTO executions(workspace_id,project_id,id,ticket_id,session_id,assignment_epoch,snapshot_id,workspace_report) VALUES($1,$2,$3,$4,$5,1,$6,'{}')", ws, p, run, ticket, sid, snapshot)
	exec("INSERT INTO run_events(workspace_id,project_id,ticket_id,version,execution_id,session_id,kind,reason,previous_target) VALUES($1,$2,$3,1,$4,$5,'block','private-reason','')", ws, p, ticket, run, sid)
	exec("INSERT INTO remote_progress(workspace_id,project_id,execution_id,request_id,summary) VALUES($1,$2,$3,gen_random_uuid(),'private-summary')", ws, p, run)
	call(token, observation(event("session_end", 3, 3)), 200)
	call(token, observation(event("turn_start", 3, 4)), 200)
	page = read(`{"state":"ended"}`)
	if page.Total != 1 || page.ValidUntil != nil {
		t.Fatal("terminal not sticky")
	}
	facts := string(page.Items[0].Bindings[0].Tickets)
	for _, want := range []string{ticket.String(), otherTicket.String(), run.String(), `"execution_state":"active"`, `"block":`, `"last_report":`, `"current":true`} {
		if !strings.Contains(facts, want) {
			t.Fatalf("observation changed ownership or missed facts: %s", facts)
		}
	}
	// Only the owner board, not the activity snapshot, includes the reason.
	t.Run("owner block reason", func(t *testing.T) {
		check := func(want string) {
			t.Helper()
			path := boardPath + "/" + p.String()
			for _, suffix := range []string{"?index=1", "/" + ticket.String()} {
				rec := httptest.NewRecorder()
				h.board(rec, httptest.NewRequest("GET", path+suffix, nil), uuid.MustParse(auth.ActorID))
				var cards []struct {
					ID     uuid.UUID
					Reason string
				}
				if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &cards) != nil {
					t.Fatalf("board read %s: %d", suffix, rec.Code)
				}
				found := false
				for _, c := range cards {
					if c.ID == ticket {
						found = true
						if c.Reason != want {
							t.Fatalf("%s: reason %q, want %q", suffix, c.Reason, want)
						}
					}
				}
				if !found {
					t.Fatalf("%s: ticket missing", suffix)
				}
			}
		}
		check("private-reason")
		exec("INSERT INTO run_events(workspace_id,project_id,ticket_id,version,execution_id,session_id,kind,reason,previous_target) VALUES($1,$2,$3,2,$4,$5,'resume','resuming',''),($1,$2,$3,3,$4,$5,'block','new reason','')", ws, p, ticket, run, sid)
		check("new reason")
		exec("UPDATE ticket_work SET state='in_progress' WHERE id=$1", ticket)
		check("")
		exec("UPDATE ticket_work SET state='blocked',assignment_epoch=2 WHERE id=$1", ticket)
		check("")
		exec("UPDATE ticket_work SET assignment_epoch=1 WHERE id=$1", ticket)
	})
	// Same trusted device, provider and thread bound to two projects.
	otherSession, binding := uuid.New(), uuid.New()
	exec("INSERT INTO workspace_bindings(workspace_id,project_id,device_id,id,local_path,branch,worktree) VALUES($1,$2,$3,$4,'private-other','main',true)", ws, other, device, binding)
	exec("INSERT INTO collaboration_sessions(workspace_id,project_id,id,actor_id,device_id,profile_id,native_id,binding_id) SELECT workspace_id,$1,$2,actor_id,device_id,profile_id,native_id,$3 FROM collaboration_sessions WHERE id=$4", other, otherSession, binding, sid)
	_, otherToken := grant(other, otherSession, false)
	pair := observation(event("session_end", 3, 3))
	pair.Project = other
	call(otherToken, pair, 200)
	if page = own("?state=ended"); page.Total != 1 || len(page.Items[0].Bindings) != 2 {
		t.Fatal("cross-project dedup", page)
	}
	if page = read(`{"state":"ended"}`); len(page.Items[0].Bindings) != 1 {
		t.Fatal("cross-project disclosure")
	}
	call(reader, remote.Request{Kind: "activity_snapshot", Project: p, Native: native, Task: json.RawMessage(`{"project_id":"` + other.String() + `"}`)}, 403)
	// The session filter includes child streams. Close the observed child
	// independently before checking that only the parent resumes.
	childEnd := event("child_end", 2, 2)
	childEnd.Child = child.Child
	call(token, observation(childEnd), 200)
	page = read(`{"session_id":"` + sid.String() + `","state":"ended"}`)
	if page.Total != 2 || page.Items[0].Child != "" || page.Items[1].Child != child.Child {
		t.Fatal("expected independently ended parent and child")
	}
	// Simulate the persisted result of a handoff. A delayed session end is
	// replayed twice *after* a resume, under the former assignee's identity.
	replacement := uuid.New()
	exec("UPDATE executions SET state='handed_off',ended_at=clock_timestamp() WHERE id=$1", run)
	exec("UPDATE ticket_work SET state='in_progress',session_id=$1,assignment_epoch=2,row_version=2 WHERE id=$2", secondSession, ticket)
	exec("INSERT INTO executions(workspace_id,project_id,id,ticket_id,session_id,assignment_epoch,snapshot_id,workspace_report) VALUES($1,$2,$3,$4,$5,2,$6,'{}')", ws, p, replacement, ticket, secondSession, snapshot)
	call(token, observation(event("session_start", 4, 1)), 200)
	call(token, observation(event("turn_start", 4, 2)), 200)
	late := observation(event("session_end", 3, 5))
	call(token, late, 200)
	call(token, late, 200)
	page = read(`{"session_id":"` + sid.String() + `","state":"running"}`)
	if page.Total != 1 || page.Items[0].Child != "" || page.Items[0].Generation != 4 || page.Items[0].Sequence != 2 {
		t.Fatal("late end replaced resumed round")
	}
	oldFacts := string(page.Items[0].Bindings[0].Tickets)
	if !strings.Contains(oldFacts, `"current":false`) || !strings.Contains(oldFacts, `"execution_state":"handed_off"`) || strings.Contains(oldFacts, replacement.String()) {
		t.Fatal("old session acquired replacement")
	}
	page = read(`{"session_id":"` + secondSession.String() + `"}`)
	if page.Total != 1 || page.Items[0].WaitingFor != "approval" {
		t.Fatal("waiting session changed")
	}
	newFacts := string(page.Items[0].Bindings[0].Tickets)
	if !strings.Contains(newFacts, replacement.String()) || !strings.Contains(newFacts, `"current":true`) || strings.Contains(newFacts, `"last_report"`) || strings.Contains(newFacts, `"block"`) {
		t.Fatal("handoff leaked prior progress")
	}
	var intact bool
	must(pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM ticket_work t JOIN executions e ON e.ticket_id=t.id AND e.session_id=t.session_id AND e.assignment_epoch=t.assignment_epoch WHERE t.id=$1 AND t.session_id=$2 AND t.row_version=2 AND t.assignment_epoch=2 AND t.state='in_progress' AND e.id=$3 AND e.state='active')`, ticket, secondSession, replacement).Scan(&intact))
	if !intact {
		t.Fatal("observations mutated business records")
	}
	t.Run("execution activity review", func(t *testing.T) {
		review := func() string {
			query := "project_id=" + p.String() + "&ticket_id=" + ticket.String()
			raw := route("/activity?"+query, true, 200).Body.Bytes()
			out := call(reader, remote.Request{Kind: "activity_snapshot", Project: p, Native: native, Task: json.RawMessage(`{"ticket_id":"` + ticket.String() + `"}`)}, 200)
			if !bytes.Equal(bytes.TrimSpace(raw), out.Context) {
				t.Fatal("owner and device review differ")
			}
			return string(raw)
		}
		if strings.Contains(review(), run.String()) {
			t.Fatal("unbound streams attributed")
		}
		turn := uuid.NewString()
		for i, kind := range []string{"turn_start", "wait_user", "resumed", "stop"} {
			ev := event(kind, 5, int64(i+1))
			ev.Turn = turn
			ev.ObservedAt = time.Now().UTC()
			call(token, observation(ev), 200)
		}
		// This session already handed off, so no event can accrue to its old run.
		if strings.Contains(review(), run.String()) {
			t.Fatal("handoff attributed to old run")
		}
		for i, kind := range []string{"turn_start", "wait_user", "resumed", "stop"} {
			ev := event(kind, 5, int64(i+1))
			ev.Turn = turn
			ev.ObservedAt = time.Now().UTC()
			req := observation(ev)
			req.Native = second.Native
			call(token, req, 200)
		}
		if got := review(); !strings.Contains(got, replacement.String()) || !strings.Contains(got, `"WaitMS"`) {
			t.Fatal("missing bound run", got)
		}
		// Overlapping tickets in this session invalidate attribution for a new turn.
		otherSnap := uuid.New()
		exec("INSERT INTO context_snapshots(workspace_id,project_id,ticket_id,id,canonical_json,digest) VALUES ($1,$2,$3,$4,$5,encode(sha256(convert_to($5,'UTF8')),'hex'))", ws, p, otherTicket, otherSnap, `{"ticket":{"id":"`+otherTicket.String()+`"}}`)
		exec("INSERT INTO executions(workspace_id,project_id,id,ticket_id,session_id,assignment_epoch,snapshot_id,workspace_report) VALUES($1,$2,$3,$4,$5,1,$6,'{}')", ws, p, uuid.New(), otherTicket, secondSession, otherSnap)
		mixed := uuid.NewString()
		for i, kind := range []string{"turn_start", "stop"} {
			ev := event(kind, 6, int64(i+1))
			ev.Turn = mixed
			ev.ObservedAt = time.Now().UTC()
			req := observation(ev)
			req.Native = second.Native
			call(token, req, 200)
		}
		if strings.Contains(review(), mixed) || strings.Contains(route("/activity?project_id="+p.String()+"&ticket_id="+otherTicket.String(), true, 200).Body.String(), mixed) {
			t.Fatal("overlap double charged")
		}
		route("/activity?ticket_id="+ticket.String(), true, 400)
		route("/activity?project_id="+p.String()+"&ticket_id="+ticket.String(), false, 401)
	})
	must(g.RevokeGrant(ctx, owner, writer))
	if strings.Contains(route("/activity?project_id="+p.String()+"&ticket_id="+ticket.String(), true, 200).Body.String(), replacement.String()) {
		t.Fatal("revocation exposed totals")
	}
	call(token, first, 401)
	if read("{}").Registered != 0 || own("?project_id="+p.String()).Total != 0 || own("").Total != 1 {
		t.Fatal("revocation leaked source")
	}
	must(g.RevokeDevice(ctx, owner, device))
	if cleared := own(""); cleared.Total != 0 || len(cleared.Devices) != 0 || len(cleared.Agents) != 0 {
		t.Fatal("revoked source still visible")
	}
}
