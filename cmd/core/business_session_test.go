package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// The recovery contract runs with the regular database suite as well as the
// optional compiled CLI journey. A receipt is never an authorization token.
func TestBusinessPickupRecovery(t *testing.T) {
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	pool := migratedTestPool(t)
	w, p, first, second := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	store := db.Owners{Pool: pool, Workspace: w}
	must(store.Bootstrap(ctx, uuid.NewString()))
	browser, err := store.OpenBrowserSession(ctx)
	must(err)
	who, err := store.Resolve(ctx, browser)
	must(err)
	owner := uuid.MustParse(who.SessionID)
	create := func(id uuid.UUID, key string) {
		_, err := db.New(pool).CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: id, ProjectKey: key, Name: key, DefaultTicketType: "general"})
		must(err)
	}
	create(p, "BASE")
	grants := db.Grants{Owners: store, Keys: testKeys{}}
	var raw [32]byte
	rand.Read(raw[:])
	challenge := sha256.Sum256(raw[:])
	native := uuid.New()
	must(grants.ApproveDevice(ctx, owner, db.Consent{Business: true, Label: "Recovery", Challenge: hex.EncodeToString(challenge[:])}))
	enrolled, err := grants.Connect(ctx, hex.EncodeToString(raw[:]), native, t.TempDir(), "main")
	must(err)
	create(first, "ONE")
	pickup := func(thread, ack uuid.UUID) (db.DeviceBundle, error) {
		return grants.PickupBusinessAccess(ctx, enrolled.Hub[p], enrolled.Device, p, thread, ack)
	}
	sent, err := pickup(native, uuid.Nil)
	must(err)
	if sent.Receipt == uuid.Nil || sent.Hub[first] == "" || sent.Memory[first] == "" {
		t.Fatal("missing initial delivery")
	}
	_, err = pool.Exec(ctx, "UPDATE collaboration_sessions SET ended_at=clock_timestamp() WHERE workspace_id=$1 AND native_id=$2", w, native.String())
	must(err)
	if _, err = pickup(native, sent.Receipt); err == nil {
		t.Fatal("closed conversation acknowledged pickup")
	}
	replacement := uuid.New()
	replay, err := pickup(replacement, uuid.Nil)
	must(err)
	if replay.Receipt != sent.Receipt || replay.Hub[first] != sent.Hub[first] || replay.Memory[first] != sent.Memory[first] {
		t.Fatal("credentials rotated during recovery")
	}
	_, err = pickup(replacement, sent.Receipt)
	must(err)
	create(second, "TWO")
	next, err := pickup(replacement, uuid.Nil)
	must(err)
	_, err = pickup(replacement, sent.Receipt)
	must(err)
	replay, err = pickup(replacement, uuid.Nil)
	must(err)
	if next.Receipt == sent.Receipt || replay.Receipt != next.Receipt || replay.Hub[second] == "" || replay.Hub[second] != next.Hub[second] {
		t.Fatal("stale ACK discarded another delivery")
	}
	_, err = pickup(replacement, next.Receipt)
	must(err)
	empty, err := pickup(replacement, uuid.Nil)
	must(err)
	if empty.Receipt != uuid.Nil || len(empty.Hub) != 0 || len(empty.Memory) != 0 {
		t.Fatal("acknowledged grant reissued")
	}
}

// Exercise the compiled client and its installed skill, with a disposable user
// profile. Owner operations are confined to fixture setup and revocation.
func TestBusinessSessionCLI(t *testing.T) {
	exe := os.Getenv("WUMODE_TEST_BUSINESS_EXE")
	if exe == "" {
		t.Skip("set WUMODE_TEST_BUSINESS_EXE to the compiled client")
	}
	if !filepath.IsAbs(exe) {
		t.Fatal("absolute CLI path required")
	}
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	pool := migratedTestPool(t)
	w, original := uuid.New(), uuid.New()
	store := db.Owners{Pool: pool, Workspace: w}
	must(store.Bootstrap(ctx, uuid.NewString()))
	browser, err := store.OpenBrowserSession(ctx)
	must(err)
	who, err := store.Resolve(ctx, browser)
	must(err)
	owner := uuid.MustParse(who.SessionID)
	q := db.New(pool)
	_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: original, ProjectKey: "BASE", Name: "Base", DefaultTicketType: "general"})
	must(err)
	dir := t.TempDir()
	actor := uuid.MustParse(who.ActorID)
	body := "Review work\n```wumode-foundations\n" + `{"mission":"Review work","objective":{"outcome":"Fewer failed reviews"},"rules":[{"scope":"project","decision":"verification","value":"Check the audit trail"}]}` + "\n```"
	_, err = pool.Exec(ctx, "INSERT INTO documents(workspace_id,project_id,id,kind,title,body) VALUES($1,$2,$2,'instruction','',$3)", w, original, body)
	must(err)
	_, err = q.Publish(ctx, db.PublishParams{WorkspaceID: w, ProjectID: original, ID: original, RowVersion: 1, ActorID: actor, ChangeNote: "initial"})
	must(err)
	chat, other := uuid.New(), uuid.New()
	grants := db.Grants{Owners: store, Keys: testKeys{}}
	var raw [32]byte
	rand.Read(raw[:])
	challenge := sha256.Sum256(raw[:])
	must(grants.ApproveDevice(ctx, owner, db.Consent{Business: true, Label: "CLI fixture", Challenge: hex.EncodeToString(challenge[:])}))
	enrolled, err := grants.Connect(ctx, hex.EncodeToString(raw[:]), chat, dir, "main")
	must(err)
	token := enrolled.Hub[original]
	if token == "" {
		t.Fatal("missing initial grant")
	}
	server := httptest.NewUnstartedServer(nil)
	origin := "https://" + server.Listener.Addr().String()
	var handler atomic.Pointer[ownerServer]
	restart := func() {
		h, err := ownerHandler(store, origin, "")
		must(err)
		h.keys = testKeys{}
		h.app = &installedCalendar{project: original}
		if os.Getenv("WUMODE_TEST_EXECUTION_REVIEW") == "1" || os.Getenv("WUMODE_TEST_RELEASE_JOURNEY") == "1" {
			must(h.installApp("../../apps/web/calendar-dist", ""))
		}
		handler.Store(h)
	}
	restart()
	ticket := uuid.New()
	post := func(path string, data any) {
		body, err := json.Marshal(data)
		must(err)
		req := httptest.NewRequest("POST", boardPath+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.Load().board(rec, req, actor)
		if rec.Code != 204 {
			t.Fatalf("fixture %s: %d", path, rec.Code)
		}
	}
	post("", map[string]any{"ID": ticket, "Project": original, "Title": "Shared work"})
	post("/edit", db.BoardEdit{ID: ticket, Project: original, Version: 1, Request: uuid.New(), Title: "Shared work", Description: "Verify delivery", Tags: []string{}, Plan: &db.BoardPlan{Type: "general", Prepared: true, Criteria: []string{"Works"}}})
	var syncCalls atomic.Int32
	var loseCreate, loseResponse, loseReport, offlineReport, loseComplete, beforeFile atomic.Bool
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == remote.Prefix+"files" && beforeFile.Swap(false) {
			panic(http.ErrAbortHandler)
		}
		if r.URL.Path == remote.Prefix+"report" && offlineReport.Load() {
			panic(http.ErrAbortHandler)
		}
		dropACK := r.URL.Path == remote.Prefix+"sync-access" && syncCalls.Add(1) == 2
		if r.URL.Path == remote.Prefix+"complete" && loseComplete.Swap(false) || dropACK || r.URL.Path == remote.Prefix+"manage" && loseCreate.Swap(false) || r.URL.Path == remote.Prefix+"sync-access" && loseResponse.Swap(false) || r.URL.Path == remote.Prefix+"report" && loseReport.Swap(false) {
			rec := httptest.NewRecorder()
			handler.Load().ServeHTTP(rec, r)
			if rec.Code != 200 {
				t.Errorf("dropped sync returned %d", rec.Code)
			}
			// Commit on the server, then interrupt the first response.
			panic(http.ErrAbortHandler)
		}
		handler.Load().ServeHTTP(w, r)
	})
	server.StartTLS()
	defer server.Close()
	cert := filepath.Join(dir, "fixture.pem")
	must(os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600))
	candidate, previous := exe, os.Getenv("WUMODE_TEST_PREVIOUS_EXE")
	if previous != "" {
		if !filepath.IsAbs(previous) || previous == candidate {
			t.Fatal("supply distinct absolute Client paths")
		}
		exe = previous
	}
	run := func(id uuid.UUID, ok bool, input string, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(ctx, exe, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "APPDATA="+dir, "LOCALAPPDATA="+dir, "XDG_CONFIG_HOME="+dir, "USERPROFILE="+dir, "HOME="+dir, "WUMODE_SESSION_ID="+id.String(), "CODEX_THREAD_ID="+id.String())
		if previous != "" {
			// A generic shell session must not inherit Codex identity.
			cmd.Env = append(cmd.Env, "CODEX_THREAD_ID=", "CODEX_SESSION_ID=", "CODEX_HOME="+dir)
		}
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.CombinedOutput()
		if bytes.Contains(out, []byte(token)) || bytes.Contains(out, []byte("wu2_")) {
			t.Fatal("credential printed")
		}
		if (err == nil) != ok {
			t.Fatalf("CLI %s %v expected success=%t, %s", args[len(args)-1], err, ok, out)
		}
		return out
	}
	if previous != "" {
		// Local desktop credential selection does not need a Hub login.
		local := uuid.NewString()
		printed := run(chat, true, "", "desktop", "init", original.String(), local, origin, cert)
		if got := run(other, true, "", "desktop", "check-binding", original.String(), local, origin); !bytes.Equal(printed, got) || bytes.Contains(got, []byte("wd1_")) {
			t.Fatal("local binding read failed")
		}
		run(chat, false, "{}", "--project", original.String(), "status")
	}
	run(chat, true, "", "--project", original.String(), "config", origin, original.String(), cert)
	run(chat, true, token, "--project", original.String(), "login")
	if previous != "" {
		// The original binary configured this disposable profile. Neither
		// version should need to pair again when switched on PATH.
		exe = candidate
		testClientCompatibility(t, run, chat, other, original, ticket, origin, cert, func(old bool) {
			exe = candidate
			if old {
				exe = previous
			}
		})
	}
	run(chat, true, "", "skill", "list")
	run(chat, true, "", "skill", "sync", "wumode")
	guide, err := os.ReadFile(filepath.Join(dir, ".agents", "skills", "wumode", "SKILL.md"))
	must(err)
	if !bytes.Contains(guide, []byte("guide access")) || !bytes.Contains(run(chat, true, "", "guide", "access"), []byte("capabilities --for")) {
		t.Fatal("missing capability guidance")
	}
	t.Log("skill list and skill sync wumode installed the bundled guide in a disposable profile")
	testFoundationClient(t, run, original, chat, other)
	checkRevokedBusiness := testBusinessCLI(t, run, original, ticket, chat, other)
	command := func(id, project uuid.UUID, action string, request remote.Request, ok bool) []byte {
		t.Helper()
		input, err := json.Marshal(request)
		must(err)
		return run(id, ok, string(input), "--project", project.String(), action)
	}
	read := func(id, project uuid.UUID, action string, request remote.Request) remote.Response {
		t.Helper()
		var response remote.Response
		must(json.Unmarshal(command(id, project, action, request, true), &response))
		if response.Device != enrolled.Device || response.Session == uuid.Nil {
			t.Fatal("wrong session")
		}
		return response
	}
	// A repeated read must neither create a receipt nor expose a missing ticket.
	missingProgress := remote.Request{Kind: "milestone_progress", Ticket: uuid.New()}
	for range 2 {
		if got := command(chat, original, "manage", missingProgress, false); !bytes.Contains(got, []byte("HTTP 404")) {
			t.Fatal("missing milestone did not return 404")
		}
	}
	checkRevokedFile := testUnboundDelivery(t, run, original, chat, other, &beforeFile, &loseComplete)
	t.Run("milestone handoff", func(t *testing.T) {
		parent, child := uuid.New(), uuid.New()
		write := func(id uuid.UUID, version int64, payload string) remote.Response {
			return read(chat, original, "manage", remote.Request{
				Object: id, Version: version, Key: uuid.New(), Kind: "task", Task: json.RawMessage(payload),
			})
		}
		created := write(parent, 0, `{"Title":"Transfer","Tags":[],"Goal":"Read on B","Plan":{"Type":"general","Criteria":["Same file"]}}`)
		write(parent, created.Version, `{"Plan":{"Type":"milestone"}}`)
		write(child, 0, `{"Title":"Upload","Tags":[],"Move":true,"Parent":"`+parent.String()+`","Description":"Write file","Plan":{"Type":"general","Prepared":true,"Criteria":["Write A"]}}`)
		got := read(other, original, "context", remote.Request{Ticket: child})
		c := readMilestone(t, got.Context)
		if got.Session == created.Session || c.Scope == nil || c.Scope.ID != parent || c.Scope.Source != parent ||
			c.Scope.GoalVersion != 2 || len(c.Ancestors) != 1 || c.Ancestors[0].ID != parent ||
			c.Ancestors[0].Definition.Goal != "Read on B" || len(c.Ancestors[0].Definition.Acceptance) != 1 ||
			c.Ancestors[0].Definition.Acceptance[0].Text != "Same file" {
			t.Fatal("CLI handoff lost milestone context")
		}
		// Local checks alone can pass while the recipient still has no file.
		source := filepath.Join(t.TempDir(), "sample")
		dest := filepath.Join(t.TempDir(), "sample")
		content := []byte("milestone\x00fixture")
		must(os.WriteFile(source, content, 0600))
		check := func(path string) {
			t.Helper()
			data, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(data, content) {
				t.Fatal("file comparison failed", err)
			}
		}
		check(source)
		submit := func(session uuid.UUID, summary string) {
			t.Helper()
			view := read(session, original, "context", remote.Request{Ticket: child})
			req := remote.Request{Ticket: child, Version: view.Version, Snapshot: *view.Snapshot, Key: uuid.New()}
			req.Version = read(session, original, "claim", req).Version
			req.Key, req.Workspace = uuid.New(), json.RawMessage(`{"checkout":"isolated"}`)
			run := read(session, original, "start", req)
			result := remote.Request{Ticket: child, Key: uuid.New(), Snapshot: req.Snapshot, Version: run.Version,
				Execution: *run.Execution, Kind: "milestone_result", Summary: summary, Evidence: map[string]string{"AC-1": summary}}
			if loseComplete.Load() {
				command(session, original, "complete", result, false)
			}
			read(session, original, "complete", result)
			read(session, original, "complete", result)
		}
		progress := func() db.MilestoneProgress {
			t.Helper()
			var p db.MilestoneProgress
			must(json.Unmarshal(read(other, original, "manage", remote.Request{Kind: "milestone_progress", Ticket: parent}).Context, &p))
			web := httptest.NewRecorder()
			handler.Load().board(web, httptest.NewRequest("GET", boardPath+"/"+original.String()+"/"+parent.String()+"/milestone", nil), actor)
			var board db.MilestoneProgress
			if web.Code != 200 || json.Unmarshal(web.Body.Bytes(), &board) != nil || !reflect.DeepEqual(p, board) {
				t.Fatalf("Web and CLI disagree, HTTP %d", web.Code)
			}
			return p
		}
		review := func(p db.MilestoneProgress, issue, observed string, ok bool) {
			t.Helper()
			view := read(other, original, "context", remote.Request{Ticket: parent})
			in := remote.Request{Ticket: parent, Version: view.Version, Key: uuid.New(), Snapshot: *view.Snapshot}
			v := db.GoalReview{Manifest: p.Manifest, Issue: issue}
			if issue != "" {
				v.Ticket = child
				in.Kind, in.Summary = "milestone_review", "B missing file"
			} else {
				s := db.GoalScenario{Criterion: "AC-1", Environment: "temporary directories", Version: p.Items[0].Result.ID.String(),
					Expected: []string{"write A", "read B", "equal bytes"}, Observed: []string{"write A", observed, "equal bytes"}, Passed: true, Evidence: "bytes.Equal"}
				v.Goal, v.Entry, v.Scenarios = p.Goal, "sample", []db.GoalScenario{s}
				in.Kind, in.Summary = "milestone_close", observed
				in.Evidence = map[string]string{"AC-1": "equal bytes", "goal.status": "achieved", "goal.result": observed, "goal.evidence": "bytes.Equal", "goal.gaps": "none"}
			}
			in.Task, err = json.Marshal(v)
			must(err)
			if ok {
				read(other, original, "complete", in)
				read(other, original, "complete", in)
			} else {
				command(other, original, "complete", in, false)
			}
		}
		loseComplete.Store(true)
		submit(chat, "A local check passed")
		first := progress()
		if loseComplete.Load() || !first.Ready || first.Total != 1 || first.Items[0].Result == nil {
			t.Fatal("missing handoff after interruption")
		}
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Fatal("expected B to be missing")
		}
		review(first, "", "read A", false)
		if p := progress(); len(p.History) != 0 || p.State != "in_progress" {
			t.Fatal("wrong observation accepted")
		}
		review(first, "ticket", "", true)
		if p := progress(); p.Ready || p.Items[0].Status != "repair" {
			t.Fatal("no repair requested")
		}
		data, err := os.ReadFile(source)
		must(err)
		must(os.WriteFile(dest, data, 0600))
		submit(other, "A export passed")
		check(dest)
		second := progress()
		if !second.Ready || second.Manifest == first.Manifest || second.Items[0].Result.ID == first.Items[0].Result.ID {
			t.Fatal("repair did not renew handoff")
		}
		var results db.MilestoneResultView
		must(json.Unmarshal(read(chat, original, "manage", remote.Request{Kind: "milestone_results", Ticket: child}).Context, &results))
		if len(results.History) != 2 || results.Current == nil || results.Current.ID != second.Items[0].Result.ID {
			t.Fatal("lost or duplicate handoff")
		}
		local := read(chat, original, "context", remote.Request{Ticket: child})
		complete := remote.Request{Kind: "milestone_child", Ticket: child, Snapshot: *local.Snapshot, Version: local.Version, Key: uuid.New()}
		read(chat, original, "complete", complete)
		read(chat, original, "complete", complete)
		second = progress()
		if !second.Ready || second.State != "in_progress" || second.Items[0].State != "done" || second.Items[0].Result == nil ||
			read(other, original, "context", remote.Request{Ticket: child}).State != "done" {
			t.Fatal("local closure not reflected in Web and CLI")
		}
		var hist struct {
			Tasks []struct {
				ID    uuid.UUID
				State string
			}
		}
		must(json.Unmarshal(read(chat, original, "history", remote.Request{Object: child}).Context, &hist))
		if len(hist.Tasks) != 1 || hist.Tasks[0].ID != child || hist.Tasks[0].State != "done" {
			t.Fatal("history did not retain local closure")
		}
		if os.Getenv("WUMODE_TEST_MILESTONE_NEXT") == "1" {
			list := run(chat, true, "", "--project", original.String(), "next")
			if bytes.Contains(list, []byte(child.String())) || !bytes.Contains(list, []byte(parent.String())) {
				t.Fatal("next should show only the open milestone of this pair")
			}
		}
		review(second, "", "read B", true)
		restart()
		if p := progress(); p.State != "done" || len(p.History) != 2 || p.Review == nil || p.Review.Status != "achieved" ||
			read(chat, original, "context", remote.Request{Ticket: child}).State != "done" {
			t.Fatal("closure did not survive restart")
		}
	})
	if os.Getenv("WUMODE_TEST_TICKET_HOOK") == "1" {
		entry := uuid.New()
		post("", map[string]any{"ID": entry, "Project": original, "Title": "Round trip"})
		post("/edit", db.BoardEdit{ID: entry, Project: original, Version: 1, Request: uuid.New(), Title: "Round trip", Description: "Verify delivery", Tags: []string{}, Plan: &db.BoardPlan{Type: "general", Prepared: true, Criteria: []string{"Works"}}})
		current := func() remote.Response { return read(chat, original, "context", remote.Request{Ticket: entry}) }
		first := current()
		hook := func(action string, ok bool, input any, flags ...string) []byte {
			t.Helper()
			body, err := json.Marshal(input)
			must(err)
			return run(chat, ok, string(body), append([]string{"--project", original.String(), "ticket-hook", action, first.TicketKey}, flags...)...)
		}
		hook("start", true, nil)
		if current().Assigned {
			t.Fatal("preview claimed work")
		}
		hook("start", true, nil, "--apply")
		active := current()
		if active.Execution == nil {
			t.Fatal("no execution")
		}
		hook("start", true, nil, "--apply")
		if *current().Execution != *active.Execution {
			t.Fatal("duplicate start")
		}
		if !bytes.Contains(hook("stop", true, map[string]any{}), []byte("AC-1")) {
			t.Fatal("stop must list missing acceptance")
		}
		input := map[string]any{"request_id": uuid.New(), "row_version": active.Version, "execution_id": active.Execution, "snapshot_id": active.Snapshot, "summary": "Review complete"}
		hook("report", true, input)
		active = current()
		input["row_version"], input["request_id"] = active.Version, uuid.New()
		hook("complete", false, input)
		input["evidence"] = map[string]string{"AC-1": "verified from fixture"}
		input["execution_id"] = uuid.New()
		hook("complete", false, input)
		input["execution_id"] = active.Execution
		loseComplete.Store(true)
		hook("complete", false, input)
		if current().State != "done" || loseComplete.Load() {
			t.Fatal("expected committed completion before loss")
		}
		restart()
		if !bytes.Contains(hook("complete", true, input), []byte("reconciled")) {
			t.Fatal("reconciled result missing")
		}
		input["summary"] = "different"
		hook("complete", false, input)
		t.Log("ticket-hook preview, authorized start, repeat, report, stop, stale execution, lost completion and restart verified")
	}
	labels := remote.Request{Kind: "labels"}
	write := func(id, p uuid.UUID, name string) {
		t.Helper()
		v := read(id, p, "manage", labels)
		task, _ := json.Marshal(map[string]any{"Labels": []map[string]string{{"Name": name, "Color": "#abcdef", "Description": "Fixture"}}})
		read(id, p, "manage", remote.Request{Kind: "set_labels", Key: uuid.New(), Version: v.Version, Task: task})
	}
	check := func(id, p uuid.UUID, want string) {
		t.Helper()
		caps := read(id, p, "capabilities", remote.Request{})
		var report capabilityReport
		must(json.Unmarshal(caps.Context, &report))
		if report.Project != p || report.Workspace != w || report.Operations["board.set_labels"].Entry == "" || report.Operations["board.set_labels"].Status == "denied" {
			t.Fatal("incorrect project or authorization")
		}
		if !bytes.Contains(read(id, p, "manage", labels).Context, []byte(want)) {
			t.Fatalf("missing label %s", want)
		}
	}
	a := read(chat, original, "status", remote.Request{})
	write(chat, original, "Primary")
	restart()
	b := read(other, original, "status", remote.Request{})
	if a.Session == b.Session || a.Session != read(chat, original, "status", remote.Request{}).Session {
		t.Fatal("session mapping did not survive restart")
	}
	check(other, original, "Primary")
	write(other, original, "Continued")
	check(chat, original, "Continued")
	t.Log("same device, two auditable native sessions, restarted Hub, read/write verified")
	view := read(chat, original, "context", remote.Request{Ticket: ticket})
	if view.Snapshot == nil || view.TicketKey == "" {
		t.Fatal("missing ticket context")
	}
	req := remote.Request{Ticket: ticket, Snapshot: *view.Snapshot, Version: view.Version, Key: uuid.New()}
	req.Version = read(chat, original, "claim", req).Version
	req.Key, req.Workspace = uuid.New(), json.RawMessage(`{"checkout":"isolated"}`)
	started := read(chat, original, "start", req)
	if os.Getenv("WUMODE_TEST_EXECUTION_REVIEW") == "1" {
		deviceID := enrolled.Device.String()
		run(chat, true, "", "--device", deviceID, "--project", original.String(), "config", origin, original.String(), cert)
		run(chat, true, token, "--device", deviceID, "--project", original.String(), "login")
		turn := uuid.NewString()
		for _, kind := range []string{"PreModelRequest", "PreToolUse", "PostToolUse", "Stop"} {
			payload, _ := json.Marshal(map[string]string{"hook_event_name": kind, "session_id": chat.String(), "turn_id": turn, "tool_use_id": "example"})
			run(chat, true, string(payload), "--device", deviceID, "--project", original.String(), "activity", "codex")
		}
		run(chat, true, "", "--device", deviceID, "--project", original.String(), "activity", "sync")
		filter, _ := json.Marshal(map[string]uuid.UUID{"ticket_id": ticket})
		result := read(chat, original, "manage", remote.Request{Kind: "activity_snapshot", Task: filter})
		var view struct{ Executions []executionReview }
		must(json.Unmarshal(result.Context, &view))
		if len(view.Executions) != 1 || view.Executions[0].Execution != *started.Execution || view.Executions[0].Review.Calls != 1 {
			t.Fatal("missing attributed call")
		}
		digest := sha256.Sum256(server.Certificate().RawSubjectPublicKeyInfo)
		input, _ := json.Marshal(map[string]any{"cookie": ownerCookie, "value": browser, "origin": origin, "project": original, "ticket": ticket, "spki": base64.StdEncoding.EncodeToString(digest[:]), "record": view.Executions[0]})
		probe := exec.CommandContext(ctx, "node", "execution_review.browser.mjs")
		probe.Stdin = bytes.NewReader(input)
		probe.Stderr = os.Stderr
		must(probe.Run())
		t.Log("execution review CLI/Edge matched the same authorized execution and call")
	}
	offered := read(other, original, "context", remote.Request{Ticket: ticket})
	if started.Execution == nil || offered.Continuable == nil || *offered.Continuable != *started.Execution {
		t.Fatal("missing eligible continuation")
	}
	ticketCommand := func(id uuid.UUID, ok bool, args ...string) []byte {
		t.Helper()
		return run(id, ok, "", append([]string{"--project", original.String()}, args...)...)
	}
	if !bytes.Contains(ticketCommand(other, false, "take", view.TicketKey, "--from", uuid.NewString(), "--confirm"), []byte("does not match")) {
		t.Fatal("missing conflict reason")
	}
	ticketCommand(other, true, "take", view.TicketKey, "--from", started.Execution.String(), "--confirm")
	resumed := read(other, original, "context", remote.Request{Ticket: ticket})
	if resumed.Execution == nil || *resumed.Execution == *started.Execution {
		t.Fatal("old execution reused")
	}
	ticketCommand(chat, false, "note", view.TicketKey, "stale")
	loseReport.Store(true)
	if !bytes.Contains(ticketCommand(other, true, "note", view.TicketKey, "delivered once"), []byte("queued")) {
		t.Fatal("unknown delivery not retained")
	}
	if !bytes.Contains(ticketCommand(other, true, "sync"), []byte(`"status":"synced"`)) {
		t.Fatal("original request did not reconcile")
	}
	var accepted, stale int
	must(pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE execution_id=$1 AND summary='delivered once'),
		count(*) FILTER (WHERE summary='stale') FROM remote_progress WHERE execution_id IN ($1,$2)`,
		*resumed.Execution, *started.Execution).Scan(&accepted, &stale))
	if accepted != 1 || stale != 0 || read(chat, original, "context", remote.Request{Ticket: ticket}).LatestProgress != "delivered once" {
		t.Fatal("progress missing, duplicated or attributed to a former executor")
	}
	t.Log("stale continuation refused, accepted explicit take and reconciled a lost report response")
	create := func(name, want string) uuid.UUID {
		t.Helper()
		p := uuid.New()
		var r struct {
			Access struct {
				Project uuid.UUID `json:"project_id"`
				Status  string    `json:"status"`
			} `json:"project_access"`
		}
		must(json.Unmarshal(command(other, original, "manage", remote.Request{Kind: "create_project", Title: name, Source: name, Key: uuid.New(), Object: p}, true), &r))
		if r.Access.Project != p || r.Access.Status != want {
			t.Fatalf("create %s: pickup %s, expected %s", name, r.Access.Status, want)
		}
		return p
	}
	projectCount := func() int {
		var n int
		must(pool.QueryRow(ctx, "SELECT count(*) FROM projects WHERE workspace_id=$1", w).Scan(&n))
		return n
	}
	before := projectCount()
	syncCalls.Store(0)
	loseCreate.Store(true)
	replayed := create("REPLAY", "verified")
	if loseCreate.Load() || syncCalls.Load() != 2 || projectCount() != before+1 {
		t.Fatal("lost create and ACK replies did not reconcile exactly once")
	}
	run(other, true, "", "--project", original.String(), "sync-access")
	if syncCalls.Load() != 2 {
		t.Fatal("received credentials without pending access")
	}
	write(other, replayed, "Once")
	check(chat, replayed, "Once")
	added := create("ADDED", "verified")
	write(other, added, "OnlyNew")
	check(chat, added, "OnlyNew")
	check(chat, original, "Continued")
	must(os.MkdirAll(filepath.Join(dir, ".wumode"), 0700))
	must(os.WriteFile(filepath.Join(dir, ".wumode", "project.yaml"), []byte("project_id: "+original.String()+"\n"), 0600))
	if !bytes.Contains(run(chat, true, "", "status"), []byte(original.String())) {
		t.Fatal("implicit default route switched to new project")
	}
	t.Log("create_project automatically installed and verified its own target, original labels unchanged")
	loseResponse.Store(true)
	recovered := create("RECOVER", "pending")
	var sealed []byte
	must(pool.QueryRow(ctx, "SELECT sealed FROM business_pickup WHERE workspace_id=$1 AND device=$2", w, enrolled.Device).Scan(&sealed))
	if bytes.Contains(sealed, []byte("wu2_")) || bytes.Contains(sealed, []byte(token)) {
		t.Fatal("plaintext in recovery record")
	}
	restart()
	preview := run(chat, true, "", "projects", "--access-read-only")
	if !bytes.Contains(preview, []byte(`"access_pending":true`)) || bytes.Contains(preview, []byte(recovered.String())) {
		t.Fatal("preview consumed pickup or hid pending")
	}
	result := run(chat, true, "", "projects", "--access")
	if !bytes.Contains(result, []byte(recovered.String())) || !bytes.Contains(result, []byte(`"business_access":true`)) {
		t.Fatal("interrupted pickup did not recover")
	}
	write(chat, recovered, "Recovered")
	check(other, recovered, "Recovered")
	count := func(want int) {
		t.Helper()
		var n int
		must(pool.QueryRow(ctx, "SELECT count(*) FROM business_pickup WHERE workspace_id=$1", w).Scan(&n))
		if n != want {
			t.Fatal("unexpected pending receipts", n)
		}
	}
	count(0)
	t.Log("recovered an interrupted post-commit response and acknowledged it after readback")
	if os.Getenv("WUMODE_TEST_MERGED_HANDOFF") == "1" {
		testMergedHandoff(t, store, actor, original, chat, other, read, command)
	}
	if os.Getenv("WUMODE_TEST_RELEASE_JOURNEY") == "1" {
		running := runJourney(t, pool, w, recovered, actor)
		snapshot := read(chat, recovered, "manage", remote.Request{Kind: "delivery_status"})
		var status db.DeliveryLedger
		must(json.Unmarshal(snapshot.Context, &status))
		if len(status.Inventory) != 1 || status.Inventory[0].Running != running || status.Inventory[0].Pending != 1 || status.Releases["rollback"].Phase != "rollback" {
			t.Fatal("CLI inventory differs")
		}
		digest := sha256.Sum256(server.Certificate().RawSubjectPublicKeyInfo)
		input, _ := json.Marshal(map[string]any{"cookie": ownerCookie, "value": browser, "origin": origin, "project": recovered, "spki": base64.StdEncoding.EncodeToString(digest[:]), "running": running})
		probe := exec.CommandContext(ctx, "node", "release_journey.browser.mjs")
		probe.Stdin = bytes.NewReader(input)
		probe.Stderr = os.Stderr
		must(probe.Run())
		t.Log("CLI/Edge matched live release, pending delta, rollback and workspace")
	}
	var sessions int
	must(pool.QueryRow(ctx, "SELECT count(DISTINCT resolved_session_id) FROM agent_grant_audit WHERE workspace_id=$1 AND resolved_session_id IN ($2,$3)", w, a.Session, b.Session).Scan(&sessions))
	if sessions != 2 {
		t.Fatal("missing session audit")
	}
	loseResponse.Store(true)
	create("REVOKE", "pending")
	count(1)
	offlineReport.Store(true)
	if !bytes.Contains(ticketCommand(other, true, "note", view.TicketKey, "offline draft"), []byte("queued")) {
		t.Fatal("missing queued draft")
	}
	offlineReport.Store(false)
	settings, err := grants.Settings(ctx)
	must(err)
	off := false
	must(grants.EditAccess(ctx, owner, db.AccessEdit{Device: enrolled.Device, Session: a.Session, Revision: settings.Revision, Business: &off}))
	count(0)
	restart()
	checkRevokedBusiness()
	command(chat, original, "manage", missingProgress, false)
	checkRevokedFile()
	if previous != "" {
		exe = previous
		run(chat, false, "{}", "--project", original.String(), "status")
		exe = candidate
	}
	if !bytes.Contains(ticketCommand(other, false, "sync"), []byte("conflict")) {
		t.Fatal("revoked offline write was not stopped")
	}
	var leaked bool
	must(pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM remote_progress WHERE execution_id=$1 AND summary='offline draft')", *resumed.Execution).Scan(&leaked))
	if leaked {
		t.Fatal("revoked request persisted despite sync rejection")
	}
	for _, id := range []uuid.UUID{chat, other, uuid.New()} {
		for _, p := range []uuid.UUID{original, added, recovered} {
			if !bytes.Contains(command(id, p, "capabilities", remote.Request{}, false), []byte("credential_inactive")) {
				t.Fatal("revocation not distinguished")
			}
			command(id, p, "manage", labels, false)
			command(id, p, "manage", remote.Request{Kind: "set_labels", Key: uuid.New(), Version: 1, Task: json.RawMessage(`{"Labels":[]}`)}, false)
		}
		command(id, original, "sync-access", remote.Request{}, false)
		if strings.TrimSpace(string(run(id, true, "", "projects", "--access"))) != "[]" {
			t.Fatal("stale authorization still discovered")
		}
	}
	t.Log("revocation blocked old profiles, two existing sessions, a new session and pending recovery")
}
