package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

func TestVaultBusinessJourney(t *testing.T) {
	cli, python := os.Getenv("WUMODE_TEST_VAULT_CLI"), os.Getenv("WUMODE_TEST_VAULT_PYTHON")
	if cli == "" || python == "" {
		t.Skip("requires built CLI and Vault 0.0.8 Python on Windows")
	}
	if !filepath.IsAbs(cli) || !filepath.IsAbs(python) {
		t.Fatal("absolute paths required")
	}
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	pool := migratedTestPool(t)
	w, p, task := uuid.New(), uuid.New(), uuid.New()
	store := db.Owners{Pool: pool, Workspace: w}
	must(store.Bootstrap(ctx, uuid.NewString()))
	browser, err := store.OpenBrowserSession(ctx)
	must(err)
	who, err := store.Resolve(ctx, browser)
	must(err)
	owner := uuid.MustParse(who.SessionID)
	q := db.New(pool)
	_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: "LOCAL", Name: "Local", DefaultTicketType: "general"})
	must(err)
	must(q.RegisterTicket(ctx, db.RegisterTicketParams{WorkspaceID: w, ProjectID: p, ID: task}))
	dir := t.TempDir()
	must(os.WriteFile(filepath.Join(dir, ".vault-test"), nil, 0600))
	native, second := uuid.New(), uuid.New()
	grants := db.Grants{Owners: store, Keys: testKeys{}}
	var raw [32]byte
	rand.Read(raw[:])
	challenge := sha256.Sum256(raw[:])
	must(grants.ApproveDevice(ctx, owner, db.Consent{Business: true, Label: "Vault fixture", Challenge: hex.EncodeToString(challenge[:])}))
	b, err := grants.Connect(ctx, hex.EncodeToString(raw[:]), native, dir, "main")
	must(err)
	if len(b.Vault) != 43 || b.Hub[p] == "" {
		t.Fatal("missing test credentials")
	}
	server := httptest.NewUnstartedServer(nil)
	origin := "https://" + server.Listener.Addr().String()
	h, err := ownerHandler(store, origin, "")
	must(err)
	h.keys = testKeys{}
	h.app = &installedCalendar{project: p}
	server.Config.Handler = h
	server.StartTLS()
	defer server.Close()
	cert := filepath.Join(dir, "fixture.pem")
	must(os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600))
	call := func(cmd *exec.Cmd, id uuid.UUID, input string, want bool) []byte {
		t.Helper()
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "APPDATA="+dir, "LOCALAPPDATA="+dir, "USERPROFILE="+dir, "HOME="+dir, "TEMP="+dir, "TMP="+dir, "CODEX_HOME="+dir, "WUMODE_SESSION_ID="+id.String(), "CODEX_THREAD_ID="+id.String())
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.CombinedOutput()
		if bytes.Contains(out, []byte(b.Vault)) || bytes.Contains(out, []byte(b.Hub[p])) {
			t.Fatal("credential printed")
		}
		if (err == nil) != want {
			t.Fatalf("fixture %v expected success %t: %s", err, want, out)
		}
		return out
	}
	call(exec.CommandContext(ctx, "git", "init", "-q", "checkout"), native, "", true)
	script, err := filepath.Abs("testdata/vault_device.py")
	must(err)
	device := func(stage string, run uuid.UUID) {
		t.Helper()
		message := map[string]any{"stage": stage, "device": b.Device, "project": p, "origin": origin, "run": run}
		if stage == "seed" {
			message["token"] = b.Vault
		}
		data, _ := json.Marshal(message)
		call(exec.CommandContext(ctx, python, "-I", "-B", script), native, string(data), true)
	}
	device("seed", uuid.Nil)
	call(exec.CommandContext(ctx, cli, "config", origin, p.String(), cert), native, "", true)
	login := call(exec.CommandContext(ctx, cli, "login"), native, b.Hub[p], true)
	var session remote.Response
	must(json.Unmarshal(login, &session))
	invoke := func(id uuid.UUID, ok bool, in any, args ...string) []byte {
		t.Helper()
		data, _ := json.Marshal(in)
		return call(exec.CommandContext(ctx, cli, append([]string{"--project", p.String(), "vault"}, args...)...), id, string(data), ok)
	}
	caps := call(exec.CommandContext(ctx, cli, "--project", p.String(), "capabilities"), native, "", true)
	if !bytes.Contains(caps, []byte("manage vault_history")) {
		t.Fatal("missing history route")
	}
	invoke(native, true, nil, "prepare")
	invoke(second, true, nil, "prepare")
	dispatch := func(file, action string) map[string]any {
		return map[string]any{"request_id": uuid.New(), "ticket_id": task, "object_id": uuid.New(), "task": map[string]any{"Device": b.Device, "File": file, "Prompt": "Read inventory", "Action": action}}
	}
	expect := func(request map[string]any, reason string) {
		t.Helper()
		response := invoke(native, false, request, "dispatch")
		if !bytes.Contains(response, []byte(reason)) {
			t.Fatalf("wanted %s, got %s", reason, response)
		}
	}
	expect(dispatch("notes/guide.md", "read"), "not_connected")
	device("attach", uuid.Nil)
	expect(dispatch("../outside.md", "read"), "resource_unavailable")
	expect(dispatch("notes/password.txt", "read"), "resource_unavailable")
	expect(dispatch("notes/guide.md", "write"), "unsupported_action")
	_, err = pool.Exec(ctx, "UPDATE vault_pairs SET seen=now()-interval '30 seconds' WHERE workspace_id=$1 AND device=$2", w, b.Device)
	must(err)
	expect(dispatch("notes/guide.md", "read"), "device_offline")
	_, err = pool.Exec(ctx, "UPDATE vault_pairs SET seen=now() WHERE workspace_id=$1 AND device=$2", w, b.Device)
	must(err)
	t.Log("verified live business access, explicit profile reuse, missing connection, invalid resources, unsupported action and offline heartbeat")
	history := func(run uuid.UUID, want string) {
		t.Helper()
		response := invoke(second, true, nil, "history", task.String(), run.String())
		var result remote.Response
		must(json.Unmarshal(response, &result))
		var report struct {
			Runs []struct {
				ID    uuid.UUID
				State string
			}
		}
		must(json.Unmarshal(result.Context, &report))
		if len(report.Runs) != 1 || report.Runs[0].ID != run || report.Runs[0].State != want || bytes.Contains(response, []byte("Read inventory")) || bytes.Contains(response, []byte("fixture inventory")) {
			t.Fatalf("incorrect %s history: %+v", want, report)
		}
	}
	for _, test := range []struct{ stage, file, state string }{{"read", "notes/guide.md", "finished"}, {"outside", "outside.md", "denied"}, {"sensitive", "notes/example.txt", "denied"}} {
		req := dispatch(test.file, "read")
		run := req["object_id"].(uuid.UUID)
		for range 2 {
			invoke(native, true, req, "dispatch")
		}
		history(run, "queued")
		device(test.stage, run)
		history(run, test.state)
		t.Log("Hub queue and device event verified", test.stage, test.state)
	}
	// Exercise control in a second chat and owner visibility while a device
	// receipt is pending. These simulated events never launch a process.
	controlReq := dispatch("notes/guide.md", "read")
	controlled := controlReq["object_id"].(uuid.UUID)
	invoke(native, true, controlReq, "dispatch")
	var sequence int64
	event := func(state string) []byte {
		sequence++
		t.Helper()
		var events []vaultEvent
		if state != "" {
			events = append(events, vaultEvent{Event: uuid.New(), Sequence: sequence, Execution: controlled, Task: task, Project: p, At: time.Now().Unix(), State: state})
		}
		data, _ := json.Marshal(map[string]any{"device": b.Device, "project": p, "agents": []string{"codex"}, "events": events})
		r := httptest.NewRequest("POST", vaultPath+"sync", bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+b.Vault)
		rec := httptest.NewRecorder()
		h.vaultClient(rec, r)
		if rec.Code != 200 {
			t.Fatalf("device event %s failed: %d", state, rec.Code)
		}
		return rec.Body.Bytes()
	}
	if !bytes.Contains(event(""), []byte(controlled.String())) {
		t.Fatal("missing delivery")
	}
	event("running")
	invoke(second, true, map[string]any{"request_id": uuid.New(), "object_id": controlled, "source": "stop"}, "control")
	history(controlled, "running")
	rec := httptest.NewRecorder()
	h.vaultHistory(rec, httptest.NewRequest("GET", boardPath+"/vault/history/"+task.String(), nil), uuid.MustParse(who.ActorID))
	var logs []struct {
		ID             uuid.UUID
		State, Control string
	}
	must(json.Unmarshal(rec.Body.Bytes(), &logs))
	if len(logs) == 0 || logs[0].ID != controlled || logs[0].Control != "stop" || logs[0].State != "running" || bytes.Contains(rec.Body.Bytes(), []byte("Read inventory")) {
		t.Fatal("the owner cannot distinguish a pending stop from confirmed termination")
	}
	event("stopped")
	history(controlled, "stopped")
	t.Log("cross-chat control pending, owner observation, then device acknowledgement")
	req := dispatch("notes/guide.md", "read")
	run := req["object_id"].(uuid.UUID)
	invoke(native, true, req, "dispatch")
	device("offline", run)
	history(run, "queued")
	settings, err := grants.Settings(ctx)
	must(err)
	off := false
	must(grants.EditAccess(ctx, owner, db.AccessEdit{Session: session.Session, Device: b.Device, Revision: settings.Revision, Business: &off}))
	device("revoked", run)
	invoke(second, false, nil, "history", task.String(), run.String())
	invoke(uuid.New(), false, nil, "prepare")
	var offered bool
	must(pool.QueryRow(ctx, "SELECT offered FROM vault_runs WHERE workspace_id=$1 AND id=$2", w, run).Scan(&offered))
	if offered {
		t.Fatal("offline work offered after revocation")
	}
	t.Log("revocation blocked the previously attached device on reconnect")
}
