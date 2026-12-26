package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"time"
)

// Exercise the actual consent, dispatch and run paths with no legacy caller or
// management rows. The caller operates a frozen sample, not the Assistant queue.
func TestInteractiveAutomation(t *testing.T) {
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

	ownerSession := uuid.MustParse(who.SessionID)
	native := uuid.New()
	dir := t.TempDir()
	var secret [32]byte
	rand.Read(secret[:])
	challenge := sha256.Sum256(secret[:])
	grants := db.Grants{Owners: store, Keys: testKeys{}}
	must(grants.ApproveDevice(ctx, ownerSession, db.Consent{Business: true, Label: "Interactive", Challenge: hex.EncodeToString(challenge[:])}))
	bundle, err := grants.Connect(ctx, hex.EncodeToString(secret[:]), native, dir, "main")
	must(err)
	token := bundle.Hub[p]
	server := httptest.NewUnstartedServer(nil)
	origin := "https://" + server.Listener.Addr().String()
	h, err := ownerHandler(store, origin, "")
	must(err)
	h.keys = testKeys{}
	server.Config.Handler = h
	server.StartTLS()
	defer server.Close()
	rpc := func(req remote.Request, want int) remote.Response {
		t.Helper()
		req.Project = p
		req.Native = native.String()
		raw, err := json.Marshal(req)
		must(err)
		r := httptest.NewRequest(http.MethodPost, origin+remote.Prefix+"manage", bytes.NewReader(raw))
		r.URL.Scheme, r.URL.Host = "", ""
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("WuMode-Version", remote.Version)
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != want {
			t.Fatalf("%s got %d want %d", req.Kind, rec.Code, want)
		}
		var out remote.Response
		if want == 200 {
			must(json.Unmarshal(rec.Body.Bytes(), &out))
		}
		return out
	}
	report := func() capabilityReport {
		var c capabilityReport
		must(json.Unmarshal(rpc(remote.Request{Kind: "capabilities"}, 200).Context, &c))
		return c
	}
	first := report()
	if first.Operations["automation.catalog"].Status != "available" || first.Operations["automation.caller.invoke"].Reason != "no_callable_revision" || first.Operations["automation.impact"].Status != "conditional" || first.Operations["automation.runs"].Status != "conditional" {
		t.Fatal("empty catalog confused with denied access")
	}
	session := rpc(remote.Request{Kind: "capabilities"}, 200).Session
	actor := first.Actor
	call := func(in a.Request, key uuid.UUID, want int) []byte {
		t.Helper()
		task, err := json.Marshal(in)
		must(err)
		return rpc(remote.Request{Kind: "automation", Task: task, Key: key}, want).Context
	}
	admin := func(in db.Management, want int) []byte {
		t.Helper()
		raw, err := json.Marshal(in)
		must(err)
		return call(a.Request{Action: "admin", Admin: raw}, uuid.New(), want)
	}
	manage := func(kind string, revision uuid.UUID, version int64, preview string, recipe *a.Recipe) db.DefinitionView {
		t.Helper()
		var result db.DefinitionView
		raw := admin(db.Management{DefinitionRequest: db.DefinitionRequest{ID: def, Kind: kind, Revision: revision, Version: version, Preview: preview, Draft: recipe}}, 200)
		must(json.Unmarshal(raw, &result))
		return result
	}
	recipe := a.Recipe{Protocol: 1, Title: "Check export requirements", Trigger: "invoke", Projects: map[string]a.Mapping{p.String(): {Label: "Reviewed"}}, Steps: []a.Operation{{Kind: "load", ID: "data"}, {Kind: "analyze", ID: "judge", Input: "data", Prompt: prompt}, {Kind: "label", ID: "mark", Input: "data", When: "judge"}}}
	other := uuid.New().String()
	recipe.Projects[other] = a.Mapping{Label: "Reviewed"}
	admin(db.Management{DefinitionRequest: db.DefinitionRequest{Kind: "draft", ID: def, Draft: &recipe}}, 403)
	delete(recipe.Projects, other)
	draft := manage("draft", uuid.Nil, 0, "", &recipe)
	recipe.Title = "Review requirements"
	manage("draft", uuid.Nil, draft.Version, "", &recipe)
	preview := manage("preview", uuid.Nil, 0, "", nil)
	admin(db.Management{DefinitionRequest: db.DefinitionRequest{Kind: "publish", ID: def, Version: draft.Version, Preview: preview.Preview}}, 404)
	published := manage("publish", uuid.Nil, preview.Version, preview.Preview, nil)
	rev := published.Revision
	preview = manage("preview", rev, 0, "", nil)
	enabled := manage("select", rev, preview.Version, preview.Preview, nil)
	if !bytes.Contains(admin(db.Management{DefinitionRequest: db.DefinitionRequest{Kind: "impact", ID: prompt}}, 200), []byte(def.String())) {
		t.Fatal("no impact")
	}
	assertCounts := func(wantRuns int) {
		t.Helper()
		var runs, delegations, tickets int
		must(pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM automation_runs),(SELECT count(*) FROM automation_grants),(SELECT count(*) FROM ticket_work)`).Scan(&runs, &delegations, &tickets))
		if runs != wantRuns || delegations != 0 || tickets != 1 {
			t.Fatalf("runs=%d delegations=%d tickets=%d", runs, delegations, tickets)
		}
	}
	assertCounts(0)
	discover := a.Request{Action: "discover"}
	if !bytes.Contains(call(discover, uuid.Nil, 200), []byte(rev.String())) || report().Operations["automation.caller.invoke"].Reason == "no_callable_revision" {
		t.Fatal("missing active revision")
	}
	options := func(enabled, registered bool) {
		t.Helper()
		value, err := q.Management(ctx, db.Command{WorkspaceID: w, ProjectID: p, ActorID: owner}, db.Management{DefinitionRequest: db.DefinitionRequest{Kind: "options", ID: def, Revision: rev}})
		must(err)
		var data struct {
			Active      bool `json:"interactive_active"`
			Interactive []struct {
				Actor uuid.UUID `json:"actor_id"`
			}
		}
		must(json.Unmarshal(value.(json.RawMessage), &data))
		if enabled != data.Active || registered != (len(data.Interactive) == 1) || registered && data.Interactive[0].Actor != actor {
			t.Fatal("wrong interactive agent status")
		}
	}
	options(true, true)
	// A legacy registration has the same routes but lacks the active revision.
	oldSession, _ := registerBoundSession(t, ctx, q, w, p, native.String(), t.TempDir())
	_, legacy, err := grants.Issue(ctx, ownerSession, db.GrantRequest{Session: oldSession, Project: p, Scopes: []authority.Scope{authority.Read, authority.PlanWrite}, Expires: time.Now().Add(time.Hour)})
	must(err)
	token = legacy
	if report().Operations["automation.caller.invoke"].Reason != "missing_caller_permission" || bytes.Contains(call(discover, uuid.Nil, 200), []byte(def.String())) {
		t.Fatal("legacy registration gained access or cannot distinguish denial")
	}
	token = bundle.Hub[p]
	invoke := a.Request{Action: "invoke", Definition: def, Ticket: ticket}
	key := uuid.New()
	call(invoke, key, 200) // lost response
	var run a.View
	must(json.Unmarshal(call(a.Request{Action: "reconcile"}, key, 200), &run))
	if run.Actor != actor || run.Session == nil || *run.Session != session || run.Revision != rev || run.Progress.Status != "waiting_ai" {
		t.Fatal("caller attribution or state")
	}
	call(invoke, key, 200)
	assertCounts(1)
	if !bytes.Contains(admin(db.Management{DefinitionRequest: db.DefinitionRequest{Kind: "runs"}, Ticket: ticket}, 200), []byte(run.ID.String())) {
		t.Fatal("not monitored")
	}
	if cli := os.Getenv("WUMODE_TEST_AUTOMATION_EXE"); cli != "" {
		execute := func(input []byte, args ...string) []byte {
			t.Helper()
			cmd := exec.CommandContext(ctx, cli, args...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "APPDATA="+dir, "LOCALAPPDATA="+dir, "XDG_CONFIG_HOME="+dir, "HOME="+dir, "WUMODE_SESSION_ID="+native.String(), "CODEX_THREAD_ID="+native.String())
			cmd.Stdin = bytes.NewReader(input)
			b, err := cmd.CombinedOutput()
			if bytes.Contains(b, []byte(token)) {
				t.Fatal("credential printed")
			}
			if err != nil {
				t.Fatalf("CLI %s %v %s", args[0], err, b)
			}
			return b
		}
		cert := filepath.Join(dir, "fixture.pem")
		must(os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600))
		execute(nil, "config", origin, p.String(), cert)
		execute([]byte(token), "login")
		if !bytes.Contains(execute(nil, "automation", "discover"), []byte(rev.String())) || !bytes.Contains(execute([]byte(`{"ticket_id":"`+ticket.String()+`"}`), "automation", "admin", "runs"), []byte(run.ID.String())) || !bytes.Contains(execute([]byte(`{"id":"`+prompt.String()+`"}`), "automation", "admin", "impact"), []byte(def.String())) {
			t.Fatal("CLI lost results")
		}
	}
	control := func(action string, cursor int64, want int) []byte {
		t.Helper()
		return admin(db.Management{DefinitionRequest: db.DefinitionRequest{Kind: "run"}, Request: &a.Request{Action: action, Run: run.ID, Ticket: ticket, Cursor: cursor, Reason: "interactive control"}}, want)
	}
	var paused a.Receipt
	must(json.Unmarshal(control("pause", run.Progress.Cursor, 200), &paused))
	if paused.Status != "paused" {
		t.Fatal(paused)
	}
	control("resume", paused.Cursor, 200)
	call(a.Request{Action: "next", Run: run.ID}, uuid.New(), 200)
	var step a.View
	must(json.Unmarshal(call(a.Request{Action: "step", Run: run.ID}, uuid.Nil, 200), &step))
	if step.Progress.Assignment == nil || len(step.Prompt) != 1 {
		t.Fatal("expected assignment")
	}
	submission := a.Request{Action: "submit", Run: run.ID, Submission: &a.Submission{Step: step.Progress.Assignment.Step, Output: json.RawMessage(`{"ready":true,"missing":[],"reason":"ok"}`)}}
	submission.Submission.Input++
	call(submission, uuid.New(), 409)
	submission.Submission.Input--
	// An independent label rule can match the explicit submission. No new
	// Assistant grant, model call or implicit execution is allowed.
	source := def
	def = uuid.New()
	recipe.Title = "Await explicit Assistant delegation"
	recipe.Projects[p.String()] = a.Mapping{Label: "Reviewed", OnLabel: "Reviewed"}
	manage("draft", uuid.Nil, 0, "", &recipe)
	bg := manage("preview", uuid.Nil, 0, "", nil)
	bgRev := manage("publish", uuid.Nil, bg.Version, bg.Preview, nil).Revision
	bg = manage("preview", bgRev, 0, "", nil)
	manage("select", bgRev, bg.Version, bg.Preview, nil)
	def = source
	assertCounts(1)
	submitKey := uuid.New()
	call(submission, submitKey, 200)
	call(submission, submitKey, 200)
	var completed a.View
	must(json.Unmarshal(call(a.Request{Action: "reconcile"}, key, 200), &completed))
	if completed.Progress.Status != "succeeded" || completed.Actor != actor || completed.Session == nil || *completed.Session != session {
		t.Fatal("lost caller identity or effect")
	}
	checkEffects := func() {
		t.Helper()
		var background, effects int
		must(pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM automation_runs WHERE revision_id=$1 AND session_id IS NULL AND progress->>'status'='waiting_grant'),(SELECT count(*) FROM automation_events WHERE run_id=$2 AND effect_id IS NOT NULL AND actor_id=$3)`, bgRev, completed.ID, actor).Scan(&background, &effects))
		if background != 1 || effects != 1 {
			t.Fatalf("background=%d effects=%d", background, effects)
		}
	}
	checkEffects()
	// Keep a second real AI lease open through revocation.
	var live a.Receipt
	must(json.Unmarshal(call(invoke, uuid.New(), 200), &live))
	run.ID = live.ID
	must(json.Unmarshal(call(a.Request{Action: "step", Run: run.ID}, uuid.Nil, 200), &step))
	if step.Progress.Assignment == nil || step.ID != live.ID {
		t.Fatal("missing second lease")
	}
	submission.Run = live.ID
	submission.Submission.Step = step.Progress.Assignment.Step
	manage("disable", uuid.Nil, enabled.Version, "", nil)
	if bytes.Contains(call(discover, uuid.Nil, 200), []byte(rev.String())) {
		t.Fatal("disabled revision matched")
	}
	call(invoke, uuid.New(), 404)
	options(false, true)
	// Simulate older allowlists remaining in storage while revoking the device.
	ownerCmd := db.Command{WorkspaceID: w, ProjectID: p, ActorID: owner}
	on, off := true, false
	_, _, err = q.SetCaller(ctx, ownerCmd, db.DefinitionRequest{ID: def, Revision: rev}, db.CallerPermission{Session: session, Provider: "codex", Enabled: &on})
	must(err)
	_, _, err = q.SetManager(ctx, ownerCmd, db.DefinitionRequest{}, db.Manager{Session: session, Rights: []string{"edit", "monitor", "control"}})
	must(err)
	settings, err := grants.Settings(ctx)
	must(err)
	must(grants.EditAccess(ctx, ownerSession, db.AccessEdit{Business: &off, Session: session, Device: bundle.Device, Revision: settings.Revision}))
	options(false, false)
	call(discover, uuid.Nil, 401)
	call(a.Request{Action: "step", Run: run.ID}, uuid.Nil, 401)
	call(submission, uuid.New(), 401)
	control("cancel", step.Progress.Cursor, 401)
	call(invoke, key, 401)
	assertCounts(3)
	checkEffects()
}
