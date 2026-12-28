package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Keep the TLS listener in the parent and serve the invocation in a
// short-lived Core process. Only this fixture's private pipe carries the
// synthetic credential. The next CLI command reaches a different process.
func TestAutomationInvokeProcess(t *testing.T) {
	if os.Getenv("WUMODE_TEST_INVOKE_PROCESS") != "1" {
		t.Skip("test helper")
	}
	schema := os.Getenv("WUMODE_TEST_INVOKE_SCHEMA")
	if !strings.HasPrefix(schema, "core_test_") {
		t.Fatal("expected disposable schema")
	}
	cfg, err := pgxpool.ParseConfig(os.Getenv("WUMODE_TEST_POSTGRES"))
	if err != nil {
		t.Fatal("test database configuration")
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal("database unavailable")
	}
	defer pool.Close()
	origin := os.Getenv("WUMODE_TEST_INVOKE_ORIGIN")
	workspace := uuid.MustParse(os.Getenv("WUMODE_TEST_INVOKE_WORKSPACE"))
	h, err := ownerHandler(db.Owners{Workspace: workspace, Pool: pool}, origin, "")
	if err != nil {
		t.Fatal(err)
	}
	h.keys = testKeys{}
	var input struct {
		Authorization string
		Body          json.RawMessage
	}
	if json.NewDecoder(os.Stdin).Decode(&input) != nil {
		t.Fatal("request")
	}
	r := httptest.NewRequest("POST", origin+remote.Prefix+"manage", bytes.NewReader(input.Body))
	r.URL.Scheme, r.URL.Host = "", ""
	r.Header.Set("Authorization", input.Authorization)
	r.Header.Set("WuMode-Version", remote.Version)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", origin)
	res := httptest.NewRecorder()
	h.ServeHTTP(res, r)
	if res.Code != 200 {
		t.Fatalf("invoke status %d", res.Code)
	}
	fmt.Println(res.Body.String())
}

// No real profiles or credentials. Optional installed CLI is executed as a
// separate process for each call against a loopback TLS Hub and disposable DB.
func TestAutomationCaller(t *testing.T) {
	pool := migratedTestPool(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	w, p, ticket, def, prompt := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	store := db.Owners{Pool: pool, Workspace: w}
	password := uuid.NewString()
	must(store.Bootstrap(ctx, password))
	cookie, err := store.OpenBrowserSession(ctx)
	must(err)
	who, err := store.Resolve(ctx, cookie)
	must(err)
	owner := uuid.MustParse(who.ActorID)
	q := db.New(pool)
	_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: "DEMO", Name: "Demo", DefaultTicketType: "general"})
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO board_properties(workspace_id,project_id,version,data) VALUES($1,$2,1,'{"Labels":[{"Name":"Reviewed","Color":"#228855"}],"Fields":[],"Values":{}}')`, w, p)
	must(err)
	_, _, err = q.ChangePrompt(ctx, w, prompt, 0, "Check", "Is a target and output specified?", false)
	must(err)
	e := db.BoardEdit{Project: p, ID: ticket, Title: "Export active tasks", Description: "Export all open tasks to a UTF-8 CSV", Tags: []string{"existing"}, Version: 1, Create: true, Request: uuid.New()}
	must(q.CaptureBoardTask(ctx, w, owner, e))
	raw, _ := json.Marshal(e)
	_, _, err = db.ExecuteOnce(ctx, pool, db.Command{WorkspaceID: w, ProjectID: p, ActorID: owner, Key: e.Request, Operation: "POST /app/board/edit/" + ticket.String(), Payload: raw}, func(ctx context.Context, q *db.Queries) (db.Reply, []db.Message, error) {
		return q.ApplyBoardEdit(ctx, w, e)
	})
	must(err)
	server := httptest.NewUnstartedServer(nil)
	origin := "https://" + server.Listener.Addr().String()
	var live atomic.Pointer[ownerServer]
	restart := func() {
		h, err := ownerHandler(store, origin, "")
		must(err)
		h.keys = testKeys{}
		h.app = &installedCalendar{root: "../../apps/web/calendar-dist", project: p}
		live.Store(h)
	}
	restart()
	var drop, child atomic.Bool
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == remote.Prefix+"manage" && child.CompareAndSwap(true, false) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				w.WriteHeader(500)
				return
			}
			input, _ := json.Marshal(map[string]any{"Authorization": r.Header.Get("Authorization"), "Body": json.RawMessage(body)})
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestAutomationInvokeProcess$")
			cmd.Env = append(os.Environ(), "WUMODE_TEST_INVOKE_PROCESS=1", "WUMODE_TEST_INVOKE_SCHEMA="+pool.Config().ConnConfig.RuntimeParams["search_path"], "WUMODE_TEST_INVOKE_ORIGIN="+origin, "WUMODE_TEST_INVOKE_WORKSPACE="+store.Workspace.String())
			cmd.Stdin = bytes.NewReader(input)
			out, err := cmd.Output()
			line, _, _ := bytes.Cut(out, []byte("\n"))
			if err != nil || !json.Valid(line) {
				t.Error("isolated invocation failed")
				w.WriteHeader(500)
				return
			}
			w.Header().Set("WuMode-Version", remote.Version)
			w.Header().Set("Content-Type", "application/json")
			w.Write(line)
			return
		}
		if r.URL.Path == remote.Prefix+"manage" && drop.CompareAndSwap(true, false) {
			rec := httptest.NewRecorder()
			live.Load().ServeHTTP(rec, r)
			if rec.Code != 200 {
				t.Errorf("dropped request failed: %d", rec.Code)
			}
			panic(http.ErrAbortHandler)
		}
		live.Load().ServeHTTP(w, r)
	})
	server.StartTLS()
	defer server.Close()
	dir := t.TempDir()
	native := uuid.NewString()
	sid, _ := registerBoundSession(t, ctx, q, w, p, native, dir)
	grants := db.Grants{Owners: store, Keys: testKeys{}}
	_, token, err := grants.Issue(ctx, uuid.MustParse(who.SessionID), db.GrantRequest{Session: sid, Project: p, Scopes: []authority.Scope{authority.Read, authority.PlanWrite}, Expires: time.Now().Add(time.Hour)})
	must(err)
	ownerCall := func(in any) []byte {
		t.Helper()
		buf, err := json.Marshal(in)
		must(err)
		req, err := http.NewRequestWithContext(ctx, "POST", origin+"/app/board/automation", bytes.NewReader(buf))
		must(err)
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf(cookie))
		req.AddCookie(&http.Cookie{Name: ownerCookie, Value: cookie})
		res, err := server.Client().Do(req)
		must(err)
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		must(err)
		if res.StatusCode != 200 {
			t.Fatalf("owner %d %s", res.StatusCode, data)
		}
		return data
	}
	draft := a.Recipe{Protocol: 1, Title: "Check export requirements", Trigger: "invoke", Projects: map[string]a.Mapping{p.String(): {Label: "Reviewed"}}, Steps: []a.Operation{{Kind: "load", ID: "data"}, {Kind: "analyze", ID: "judge", Input: "data", Prompt: prompt}, {Kind: "label", ID: "mark", Input: "data", When: "judge"}}}
	write := func(kind string, revision uuid.UUID, v int64, preview string) db.DefinitionView {
		t.Helper()
		in := db.DefinitionRequest{Kind: kind, Key: uuid.New(), ID: def, Revision: revision, Version: v, Preview: preview}
		if kind == "draft" {
			in.Draft = &draft
		}
		var out db.DefinitionView
		must(json.Unmarshal(ownerCall(in), &out))
		return out
	}
	write("draft", uuid.Nil, 0, "")
	sim := write("simulate", uuid.Nil, 0, "")
	rev := write("publish", uuid.Nil, sim.Version, sim.Preview).Revision
	sim = write("simulate", rev, 0, "")
	write("select", rev, sim.Version, sim.Preview)
	grant := func(version int, on bool) {
		ownerCall(map[string]any{"kind": "caller", "id": def, "request_id": uuid.New(), "project_id": p, "revision_id": rev, "version": version, "caller": map[string]any{"session_id": sid, "provider": "codex", "enabled": on}})
	}
	cli := os.Getenv("WUMODE_TEST_CALLER_EXE")
	execute := func(input string, fail bool, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(ctx, cli, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "APPDATA="+dir, "LOCALAPPDATA="+dir, "WUMODE_SESSION_ID="+native, "CODEX_THREAD_ID="+native)
		cmd.Stdin = strings.NewReader(input)
		b, err := cmd.CombinedOutput()
		if bytes.Contains(b, []byte(token)) {
			t.Fatal("credential printed")
		}
		if (err != nil) != fail {
			t.Fatalf("CLI %s %v %s", args[0], err, b)
		}
		return b
	}
	if cli != "" {
		cert := filepath.Join(dir, "fixture.pem")
		must(os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600))
		execute("", false, "config", origin, p.String(), cert)
		execute(token, false, "login")
	}
	call := func(req a.Request, key uuid.UUID, want int) json.RawMessage {
		t.Helper()
		task, err := json.Marshal(req)
		must(err)
		in := remote.Request{Kind: "automation", Task: task, Key: key}
		var data []byte
		if cli != "" {
			raw, _ := json.Marshal(in)
			data = execute(string(raw), want != 200, "manage")
		} else {
			in.Native = native
			in.Project = p
			raw, _ := json.Marshal(in)
			r, err := http.NewRequestWithContext(ctx, "POST", origin+remote.Prefix+"manage", bytes.NewReader(raw))
			must(err)
			r.Header.Set("WuMode-Version", remote.Version)
			r.Header.Set("Origin", origin)
			r.Header.Set("Authorization", "Bearer "+token)
			r.Header.Set("Content-Type", "application/json")
			res, err := server.Client().Do(r)
			if want == 0 && err != nil {
				return nil
			}
			must(err)
			defer res.Body.Close()
			data, err = io.ReadAll(res.Body)
			must(err)
			if res.StatusCode != want {
				t.Fatalf("%s got %d want %d %s", req.Action, res.StatusCode, want, data)
			}
		}
		if want != 200 {
			return nil
		}
		var out remote.Response
		must(json.Unmarshal(data, &out))
		return out.Context
	}
	invoke := a.Request{Action: "invoke", Definition: def, Ticket: ticket}
	call(invoke, uuid.New(), 403)
	grant(0, true)
	if !bytes.Contains(call(a.Request{Action: "discover"}, uuid.Nil, 200), []byte(def.String())) {
		t.Fatal("missing discovery")
	}
	startKey := uuid.New()
	var start a.Receipt
	child.Store(cli != "")
	must(json.Unmarshal(call(invoke, startKey, 200), &start))
	if start.Status != "waiting_ai" {
		t.Fatal(start)
	}
	restart()
	step := func(id uuid.UUID) a.View {
		call(a.Request{Action: "next", Run: id}, uuid.New(), 200)
		var v a.View
		must(json.Unmarshal(call(a.Request{Action: "step", Run: id}, uuid.Nil, 200), &v))
		if len(v.Prompt) != 1 || v.Description != e.Description || v.Progress.Assignment == nil || !json.Valid(v.OutputSchema) {
			t.Fatal("step projection")
		}
		return v
	}
	v := step(start.ID)
	output := json.RawMessage(`{"ready":true,"missing":[],"reason":"Scope and CSV specified"}`)
	if os.Getenv("WUMODE_TEST_CALLER_INPUT") == "1" && cli != "" {
		fmt.Println("TEST STEP", v.Prompt[0].Body, v.Title, v.Description)
		must(json.NewDecoder(os.Stdin).Decode(&output))
	}
	req := a.Request{Action: "submit", Run: v.ID, Submission: &a.Submission{Step: v.Progress.Assignment.Step, Output: output}}
	key := uuid.New()
	drop.Store(true)
	call(req, key, 0)
	var done a.View
	must(json.Unmarshal(call(a.Request{Action: "reconcile"}, startKey, 200), &done))
	if done.ID != v.ID || done.Progress.Status != "succeeded" {
		t.Fatal("reconcile")
	}
	call(req, key, 200)
	var web a.View
	inspect := func(id uuid.UUID) a.View {
		var view a.View
		must(json.Unmarshal(ownerCall(map[string]any{"kind": "run", "project_id": p, "request": a.Request{Action: "get", Run: id, Ticket: ticket}}), &view))
		return view
	}
	web = inspect(v.ID)
	if len(web.Events) != 6 || len(done.Events) != 6 || web.Events[4].Effect == nil || done.Events[4].Effect == nil || *web.Events[4].Effect != *done.Events[4].Effect || len(web.Prompt) > 0 {
		t.Fatal("effect or redaction mismatch")
	}
	t.Logf("Run %s effect %s; lost-response replay reconciled", done.ID, *web.Events[4].Effect)
	grant(1, false)
	call(req, key, 403)
	grant(2, true)
	must(json.Unmarshal(call(invoke, uuid.New(), 200), &start))
	v = step(start.ID)
	req.Run = v.ID
	req.Submission.Step = v.Progress.Assignment.Step
	req.Submission.Input++
	call(req, uuid.New(), 409)
	call(a.Request{Action: "cancel", Run: v.ID, Cursor: v.Progress.Cursor, Reason: "stop"}, uuid.New(), 200)
	if inspect(v.ID).Progress.Status != "cancelled" {
		t.Fatal("caller stop")
	}
	must(json.Unmarshal(call(invoke, uuid.New(), 200), &start))
	// Run a second, read-only recipe through the same HTTP and CLI contract.
	def = uuid.New()
	draft.Title = "Plan export"
	draft.Steps = append(draft.Steps[:2], a.Operation{Kind: "lookup", ID: "matches", Input: "judge"}, a.Operation{Kind: "plan", ID: "propose", Input: "matches", Prompt: prompt})
	write("draft", uuid.Nil, 0, "")
	sim = write("simulate", uuid.Nil, 0, "")
	rev = write("publish", uuid.Nil, sim.Version, sim.Preview).Revision
	sim = write("simulate", rev, 0, "")
	write("select", rev, sim.Version, sim.Preview)
	grant(0, true)
	var plan a.Receipt
	must(json.Unmarshal(call(a.Request{Action: "invoke", Definition: def, Ticket: ticket}, uuid.New(), 200), &plan))
	for _, data := range []json.RawMessage{output, json.RawMessage(`{"items":[{"title":"Build CSV reader","acceptance":["Include header row"],"duplicate_reason":"No matching task"}]}`)} {
		s := step(plan.ID)
		if len(s.Context) == 0 {
			t.Fatal("missing planning context")
		}
		call(a.Request{Action: "submit", Run: plan.ID, Submission: &a.Submission{Step: s.Progress.Assignment.Step, Output: data}}, uuid.New(), 200)
	}
	if got := inspect(plan.ID); got.Progress.Status != "plan_ready" || got.Progress.Planning.Plan == nil {
		t.Fatal(got.Progress)
	}
	// The same caller can apply a separately authorized revision, only
	// after an owner confirms this exact plan.
	def = uuid.New()
	firstTicket := ticket
	ticket = uuid.New()
	e.ID, e.Request = ticket, uuid.New()
	e.Tags = []string{"Reviewed"}
	must(q.CaptureBoardTask(ctx, w, owner, e))
	raw, err = json.Marshal(e)
	must(err)
	_, _, err = db.ExecuteOnce(ctx, pool, db.Command{WorkspaceID: w, ProjectID: p, ActorID: owner, Key: e.Request, Operation: "POST /app/board/edit/" + ticket.String(), Payload: raw}, func(ctx context.Context, q *db.Queries) (db.Reply, []db.Message, error) {
		return q.ApplyBoardEdit(ctx, w, e)
	})
	must(err)
	draft.Title = "Apply export"
	draft.Projects[p.String()] = a.Mapping{Label: "Reviewed", Mode: "confirm", MaxChildren: 1, Channel: "demo"}
	draft.Steps = append(draft.Steps, a.Operation{Kind: "create", ID: "children", Input: "propose"}, a.Operation{Kind: "label", ID: "done", Input: "children"}, a.Operation{Kind: "summary", ID: "digest", Input: "done", Prompt: prompt}, a.Operation{Kind: "notify", ID: "notice", Input: "digest"})
	write("draft", uuid.Nil, 0, "")
	sim = write("simulate", uuid.Nil, 0, "")
	rev = write("publish", uuid.Nil, sim.Version, sim.Preview).Revision
	sim = write("simulate", rev, 0, "")
	write("select", rev, sim.Version, sim.Preview)
	grant(0, true)
	var batch a.Receipt
	must(json.Unmarshal(call(a.Request{Action: "invoke", Definition: def, Ticket: ticket}, uuid.New(), 200), &batch))
	for _, data := range []json.RawMessage{output, json.RawMessage(`{"items":[{"title":"Build CSV reader","acceptance":["Include header row"],"duplicate_reason":"No matching task"}]}`)} {
		s := step(batch.ID)
		must(json.Unmarshal(call(a.Request{Action: "submit", Run: batch.ID, Submission: &a.Submission{Step: s.Progress.Assignment.Step, Output: data}}, uuid.New(), 200), &batch))
	}
	if batch.Status != "waiting_confirmation" {
		t.Fatal(batch)
	}
	call(a.Request{Action: "next", Run: batch.ID, Cursor: batch.Cursor}, uuid.New(), 409)
	must(json.Unmarshal(ownerCall(map[string]any{"kind": "run", "project_id": p, "request_id": uuid.New(), "request": a.Request{Action: "confirm", Run: batch.ID, Ticket: ticket, Cursor: batch.Cursor, Reason: "reviewed isolated example"}}), &batch))
	for range 2 {
		must(json.Unmarshal(call(a.Request{Action: "next", Run: batch.ID, Cursor: batch.Cursor}, uuid.New(), 200), &batch))
	}
	var posts, queries atomic.Int32
	var delivered atomic.Value
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Idempotency-Key")
		if !strings.HasSuffix(r.URL.Path, "/"+key) || key == "" || r.Header.Get("Authorization") != "" {
			t.Error("wrong envelope")
		}
		if r.Method == "POST" {
			data, _ := io.ReadAll(r.Body)
			if bytes.Contains(data, []byte("CSV")) || !bytes.Contains(data, []byte("/app/#board?project=")) {
				t.Error("unsafe notice")
			}
			posts.Add(1)
			delivered.Store(key)
			panic(http.ErrAbortHandler)
		}
		queries.Add(1)
		if key != delivered.Load() {
			t.Error("wrong key")
		}
		json.NewEncoder(w).Encode(map[string]any{"key": key, "receipt": uuid.New(), "state": "confirmed"})
	}))
	defer receiver.Close()
	config, _ := json.Marshal(noticeTarget{Project: p, Channel: "demo", Endpoint: receiver.URL})
	t.Setenv("WUMODE_AUTOMATION_RECEIVER", string(config))
	var summary a.View
	must(json.Unmarshal(call(a.Request{Action: "step", Run: batch.ID}, uuid.Nil, 200), &summary))
	if summary.Title != "" || summary.Description != "" || summary.Progress.Assignment.ID != "digest" {
		t.Fatal("not minimized")
	}
	submission := a.Request{Action: "submit", Run: batch.ID, Submission: &a.Submission{Step: summary.Progress.Assignment.Step, Output: json.RawMessage(`{"created":1,"skipped":0,"unconfirmed":0}`)}}
	submitKey := uuid.New()
	for range 2 {
		call(submission, submitKey, 200)
	}
	call(a.Request{Action: "delivery", Run: batch.ID}, uuid.New(), 200)
	if posts.Load() != 1 || queries.Load() != 1 {
		t.Fatal(posts.Load(), queries.Load())
	}
	if got := inspect(batch.ID); got.Progress.Status != "succeeded" || got.Progress.Notice.State != "confirmed" || got.Progress.Batch.Items[0].Receipt == nil || got.Progress.Batch.Label != "unchanged" {
		t.Fatal(got.Progress)
	}
	// The same receipt is addressable from the child, independent of
	// the recent activity window. Caller grants do not imply management.
	childID := inspect(batch.ID).Progress.Batch.Items[0].Ticket
	admin := func(body any, want int) []byte {
		t.Helper()
		data, err := json.Marshal(body)
		must(err)
		return call(a.Request{Action: "admin", Admin: data}, uuid.New(), want)
	}
	rights := func(version int, names ...string) {
		if names == nil {
			names = []string{}
		}
		ownerCall(map[string]any{"kind": "manager", "version": version, "project_id": p, "request_id": uuid.New(), "manager": map[string]any{"session_id": sid, "rights": names}})
	}
	trace := map[string]any{"kind": "trace", "ticket_id": childID}
	admin(trace, 403)
	rights(0, "monitor")
	pending := admin(map[string]any{"kind": "pending"}, 200)
	if !bytes.Contains(pending, []byte(start.ID.String())) || bytes.Contains(pending, []byte(batch.ID.String())) {
		t.Fatal("wrong pending runs")
	}
	admin(map[string]any{"kind": "run", "request": a.Request{Action: "pause", Ticket: firstTicket, Run: start.ID, Cursor: start.Cursor, Reason: "denied"}}, 403)
	admin(map[string]any{"kind": "catalog"}, 403)
	if !bytes.Contains(admin(trace, 200), []byte("children/")) {
		t.Fatal("missing origin")
	}
	rights(1, "monitor", "edit", "publish", "activate", "control")
	if !bytes.Contains(admin(map[string]any{"kind": "catalog"}, 200), []byte(def.String())) {
		t.Fatal("empty catalog")
	}
	managementID := uuid.New()
	draft.Title = "Simulated workflow"
	admin(map[string]any{"kind": "draft", "id": managementID, "draft": draft}, 200)
	var preview db.Preview
	must(json.Unmarshal(admin(map[string]any{"kind": "preview", "id": managementID}, 200), &preview))
	if len(preview.Hits) != 1 || len(preview.Unknown) != 3 || len(preview.Expected) != 3 || preview.Preview == "" {
		t.Fatal(preview)
	}
	var pub db.DefinitionView
	must(json.Unmarshal(admin(map[string]any{"kind": "publish", "id": managementID, "version": preview.Version, "preview": preview.Preview}, 200), &pub))
	must(json.Unmarshal(admin(map[string]any{"kind": "preview", "id": managementID, "revision_id": pub.Revision}, 200), &preview))
	admin(map[string]any{"kind": "select", "id": managementID, "version": preview.Version, "revision_id": pub.Revision, "preview": preview.Preview}, 200)
	admin(map[string]any{"kind": "disable", "id": managementID, "version": preview.Version + 1}, 200)
	admin(map[string]any{"kind": "history"}, 200)
	wrongProject := uuid.New()
	draft.Projects[wrongProject.String()] = draft.Projects[p.String()]
	admin(map[string]any{"kind": "draft", "id": uuid.New(), "draft": draft}, 403)
	delete(draft.Projects, wrongProject.String())
	badID := uuid.New()
	draft.Projects[p.String()] = a.Mapping{Label: "missing", Mode: "confirm", MaxChildren: 1, Channel: "demo"}
	admin(map[string]any{"kind": "draft", "id": badID, "draft": draft}, 200)
	var invalid db.Preview
	must(json.Unmarshal(admin(map[string]any{"kind": "preview", "id": badID, "sample_label": "not present"}, 200), &invalid))
	if len(invalid.Missing) != 1 || len(invalid.Hits) != 0 || len(invalid.Expected) != 0 || invalid.Preview != "" {
		t.Fatal(invalid)
	}
	if posts.Load() != 1 {
		t.Fatal("simulation sent notification")
	}
	rights(2)
	admin(trace, 403)
	ticket = firstTicket
	if os.Getenv("WUMODE_TEST_CALLER_BROWSER") == "1" {
		cmd := exec.CommandContext(ctx, "node", "automation.browser.mjs")
		input, _ := json.Marshal(map[string]any{"origin": origin, "password": password, "ticket": ticket, "project": p, "completed": done.ID, "waiting": start.ID, "plan": plan.ID, "child": childID, "batch": batch.ID, "managed": managementID})
		cmd.Stdin = bytes.NewReader(input)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		must(cmd.Run())
	} else {
		ownerCall(map[string]any{"kind": "run", "project_id": p, "request_id": uuid.New(), "request": a.Request{Action: "cancel", Run: start.ID, Ticket: ticket, Cursor: start.Cursor, Reason: "owner stop"}})
	}
	var status a.View
	must(json.Unmarshal(call(a.Request{Action: "get", Run: start.ID}, uuid.Nil, 200), &status))
	if status.Progress.Status != "cancelled" {
		t.Fatal("owner stop")
	}
	liveCard, err := q.LiveContext(ctx, db.RemoteContextParams{WorkspaceID: w, ProjectID: p, ID: ticket})
	must(err)
	var card struct{ Ticket db.BoardEdit }
	must(json.Unmarshal([]byte(liveCard.CanonicalJson), &card))
	if liveCard.RowVersion != 3 || strings.Join(card.Ticket.Tags, ",") != "existing,Reviewed" {
		t.Fatal("unexpected ticket writes")
	}
}
