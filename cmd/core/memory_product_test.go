package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

// Reuse the two projects and disposable Git library from TestMemoryWork.
// Compile the Windows CLI and use its ordinary HTTPS + DPAPI storage paths.
func testBusinessMemoryCLI(t *testing.T, s *ownerServer, project, peer uuid.UUID, root string) {
	if runtime.GOOS != "windows" {
		t.Skip("requires Windows DPAPI")
	}
	if !filepath.IsAbs(root) {
		t.Fatal("absolute CLI checkout required")
	}
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "wumode.exe")
	helper := filepath.Join(dir, "fixture.test.exe")
	for _, args := range [][]string{{"build", "-o", exe, "./cmd/wumode"}, {"test", "-c", "-o", helper, "./cmd/wumode"}} {
		build := exec.CommandContext(ctx, "go", args...)
		build.Dir = root
		build.Stderr = os.Stderr
		must(build.Run())
	}
	server := httptest.NewUnstartedServer(nil)
	origin := "https://" + server.Listener.Addr().String()
	h, err := ownerHandler(s.store, origin, "")
	must(err)
	h.keys, h.memorySource, h.localMemory = s.keys, s.memorySource, s.localMemory
	h.app = &installedCalendar{root: "../../apps/web/calendar-dist", project: project}
	var unavailable atomic.Bool
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if unavailable.Load() && strings.HasPrefix(r.URL.Path, memoryPrefix) {
			memoryError(w, 503)
			return
		}
		h.ServeHTTP(w, r)
	})
	server.StartTLS()
	defer server.Close()
	token, err := s.store.OpenBrowserSession(ctx)
	must(err)
	owner := func(action string, in any, want int) {
		t.Helper()
		data, err := json.Marshal(in)
		must(err)
		r := httptest.NewRequest("POST", "/owner/"+action, bytes.NewReader(data))
		r.Host = server.Listener.Addr().String()
		r.TLS = &tls.ConnectionState{}
		r.AddCookie(&http.Cookie{Name: ownerCookie, Value: token})
		r.Header.Set("X-CSRF-Token", csrf(token))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != want {
			t.Fatalf("%s got %d want %d", action, rec.Code, want)
		}
	}
	var raw [32]byte
	rand.Read(raw[:])
	sum := sha256.Sum256(raw[:])
	owner("consent", map[string]any{"Scope": "workspace", "Label": "memory-test", "Challenge": hex.EncodeToString(sum[:])}, 204)
	grants := db.Grants{Owners: s.store, Keys: s.keys}
	first, second := uuid.New(), uuid.New()
	b, err := grants.Connect(ctx, hex.EncodeToString(raw[:]), first, dir, "main")
	must(err)
	data, err := json.Marshal(map[string]any{"Origin": origin, "Roots": pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), "Bundle": b})
	must(err)
	setup := exec.CommandContext(ctx, helper, "-test.run=^TestMemoryFixtureProfiles$")
	setup.Dir = dir
	setup.Env = append(os.Environ(), "WUMODE_TEST_MEMORY_FIXTURE=1")
	setup.Stdin = bytes.NewReader(data)
	must(setup.Run())
	type fields = map[string]any
	run := func(p, session uuid.UUID, action string, in fields, want string, ok bool) []byte {
		t.Helper()
		body, err := json.Marshal(in)
		must(err)
		cmd := exec.CommandContext(ctx, exe, "--project", p.String(), "memory", action)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "APPDATA="+filepath.Join(dir, "empty-config"), "WUMODE_SESSION_ID="+session.String(), "CODEX_THREAD_ID="+session.String())
		cmd.Stdin = bytes.NewReader(body)
		var log bytes.Buffer
		cmd.Stderr = &log
		out, err := cmd.Output()
		if (err == nil) != ok || ok && (!json.Valid(out) || !bytes.Contains(out, []byte(want))) || !ok && (len(out) > 0 || !strings.Contains(log.String(), want)) {
			t.Fatalf("unexpected CLI result for %s %v (success expected %v, status %v)", action, in["Action"], ok, err)
		}
		return out
	}
	run(project, first, "status", fields{}, `"business_access":true`, true)
	read := fields{"Action": "list", "Scope": "personal", "Query": "retained"}
	save := fields{"Action": "save", "Scope": "personal", "Decision": "explicit", "Category": "note", "ID": uuid.New(), "Title": "Sample", "Body": "retained context", "Origin": "user note", "RequestID": uuid.New()}
	run(project, first, "work", save, "retained context", true)
	run(peer, second, "work", read, "user note", true)
	save["Body"] = "retained edit"
	save["Revision"] = 1
	save["RequestID"] = uuid.New()
	run(peer, second, "work", save, "retained edit", true)
	run(project, first, "work", fields{"Action": "history", "Scope": "personal", "ID": save["ID"]}, "retained context", true)
	run(peer, second, "work", fields{"Action": "settings", "Mode": "auto", "RequestID": uuid.New()}, "403", false)
	run(project, first, "work", fields{"Action": "lessons", "Project": peer}, "400", false)
	run(peer, second, "work", fields{"Action": "save", "ID": uuid.New(), "RequestID": uuid.New(), "Category": "lesson", "Body": "not automatically recorded", "Title": "Auto", "Evidence": "fixture"}, "403", false)
	lesson := fields{"Action": "save", "Decision": "explicit", "ID": uuid.New(), "RequestID": uuid.New(), "Category": "lesson", "Title": "Isolated", "Body": "retained project item", "Evidence": "fixture-463"}
	run(peer, first, "work", lesson, "searchable", true)
	lesson["Revision"] = 1
	otherEdit := fields{}
	for k, v := range lesson {
		otherEdit[k] = v
	}
	otherEdit["Body"] = "first session draft"
	otherEdit["RequestID"] = uuid.New()
	lesson["Note"] = "clarify retry deadline"
	lesson["Body"] = "retained project revision"
	lesson["RequestID"] = uuid.New()
	run(peer, second, "work", lesson, "searchable", true)
	run(peer, first, "work", otherEdit, "409", false)
	versions := run(peer, first, "work", fields{"Action": "history", "ID": lesson["ID"]}, "retained project item", true)
	for _, want := range []string{"retained project revision", "clarify retry deadline", lesson["RequestID"].(uuid.UUID).String()} {
		if !bytes.Contains(versions, []byte(want)) {
			t.Fatalf("missing revision evidence: %s", want)
		}
	}
	if bytes.Contains(versions, []byte("first session draft")) {
		t.Fatal("stale edit published")
	}
	otherEdit["Revision"] = 2
	otherEdit["RequestID"] = uuid.New()
	otherEdit["Body"] = "retained project revision + first session draft"
	run(peer, first, "work", otherEdit, "searchable", true)
	run(peer, second, "work", fields{"Action": "lessons", "ID": lesson["ID"]}, "first session draft", true)
	run(project, first, "work", fields{"Action": "lessons", "ID": lesson["ID"]}, `"Items":[]`, true)
	query := fields{"query": "retained"}
	var search struct {
		Snapshot string
		Hits     []struct {
			ID string `json:"document_id"`
		}
	}
	must(json.Unmarshal(run(peer, first, "search", query, "retained project revision", true), &search))
	if len(search.Hits) == 0 {
		t.Fatal("missing source")
	}
	expand := fields{"document_id": search.Hits[0].ID, "snapshot": search.Snapshot}
	run(peer, second, "document", expand, "fixture-463", true)
	shared := fields{"Action": "propose", "Decision": "explicit", "Scope": "global", "ID": uuid.New(), "RequestID": uuid.New(), "Category": "lesson", "Title": "General advice", "Body": "shared practice", "Evidence": "private origin"}
	var candidate struct{ Proposal uuid.UUID }
	must(json.Unmarshal(run(project, first, "work", shared, "pending", true), &candidate))
	run(project, second, "work", fields{"Action": "pending"}, candidate.Proposal.String(), true)
	accept := fields{"Action": "decide", "Decision": "accept", "Proposal": candidate.Proposal, "ID": shared["ID"], "RequestID": uuid.New(), "Confirm": true}
	run(project, second, "work", accept, "403", false)
	identity, err := s.store.Resolve(ctx, token)
	must(err)
	_, err = s.store.Pool.Exec(ctx, "INSERT INTO owner_memory_reads VALUES ($1,$2,$3) ON CONFLICT DO NOTHING", s.store.Workspace, uuid.MustParse(identity.SessionID), project)
	must(err)
	reviewID := uuid.New()
	ticketKey := reviewFixture(t, s, project, reviewID, 0, uuid.New())
	excerpt := fields{"Action": "publish_review", "Confirm": true, "Project": project, "ID": reviewID, "RequestID": uuid.New(), "Revision": 1, "Title": "Recovery", "Body": "reviewexcerptsample", "Context": "network timeout", "Evidence": "run-42"}
	owner("personal-memory", excerpt, 200)
	owner("personal-memory", excerpt, 200)
	owner("personal-memory", fields{"Project": project, "Action": "lessons", "Query": ticketKey}, 200)
	reviewQuery := fields{"query": "reviewexcerptsample"}
	var response struct {
		Snapshot string
		Hits     []struct {
			ID string `json:"document_id"`
		}
	}
	must(json.Unmarshal(run(project, second, "search", reviewQuery, "reviewexcerptsample", true), &response))
	if len(response.Hits) == 0 {
		t.Fatal("missing review")
	}
	direct := fields{"snapshot": response.Snapshot, "document_id": response.Hits[0].ID}
	doc := run(project, second, "document", direct, ticketKey, true)
	if bytes.Contains(doc, []byte("private-")) {
		t.Fatal("review raw data leaked")
	}
	run(project, first, "work", fields{"Action": "lessons", "Query": ticketKey}, reviewID.String(), true)
	if bytes.Contains(run(peer, second, "search", reviewQuery, "snapshot", true), []byte("reviewexcerptsample")) {
		t.Fatal("wrong project")
	}
	excerpt["Action"] = "withdraw_review"
	excerpt["RequestID"] = uuid.New()
	owner("personal-memory", excerpt, 200)
	run(project, second, "document", direct, "404", false)
	if bytes.Contains(run(project, second, "search", reviewQuery, "snapshot", true), []byte("reviewexcerptsample")) {
		t.Fatal("withdrawal failed")
	}
	if os.Getenv("WUMODE_TEST_REVIEW_BROWSER") == "1" {
		report := uuid.New()
		reviewFixture(t, s, project, report, 0, uuid.Nil)
		input, err := json.Marshal(fields{"url": origin, "project": project, "review": report, "name": ownerCookie, "value": token})
		must(err)
		browser := exec.CommandContext(ctx, "node", "review_memory.browser.mjs")
		browser.Stdin = bytes.NewReader(input)
		browser.Stderr = os.Stderr
		must(browser.Run())
		run(project, second, "work", fields{"Action": "lessons", "Query": "browserreview497"}, report.String(), true)
	}
	accept["Project"] = project
	owner("personal-memory", accept, 200)
	result := run(peer, second, "work", fields{"Action": "lessons", "Shared": true}, "shared practice", true)
	if bytes.Contains(result, []byte("private origin")) {
		t.Fatal("private evidence in shared projection")
	}
	run(peer, second, "document", expand, "409", false)
	testApplyLesson(t, run, peer, project, first, second)
	index := s.store.MemoryIndex(s.memorySource.RepositoryID, s.memorySource.Branch)
	_, err = index.Target(ctx, strings.Repeat("a", 40))
	must(err)
	run(peer, second, "search", query, "index is catching up", false)
	run(peer, second, "work", fields{"Action": "lessons"}, "index is catching up", false)
	unavailable.Store(true)
	run(peer, second, "search", query, "service unavailable", false)
	unavailable.Store(false)
	must(index.Sync(ctx, 42, "main", s.localMemory.Head, s.localMemory.Tree, false))
	must(json.Unmarshal(run(peer, second, "search", query, "retained project revision", true), &search))
	expand["snapshot"] = search.Snapshot
	run(peer, second, "document", expand, "fixture-463", true)
	remove := fields{"Action": "delete", "Decision": "explicit", "Revision": 2, "ID": lesson["ID"], "RequestID": uuid.New()}
	run(peer, first, "work", remove, "409", false)
	remove["Revision"] = 3
	run(peer, first, "work", remove, "searchable", true)
	run(peer, second, "work", fields{"Action": "lessons", "ID": lesson["ID"]}, `"Items":[]`, true)
	if bytes.Contains(run(peer, second, "search", query, "snapshot", true), []byte("retained project revision")) {
		t.Fatal("deleted content in search")
	}
	history := fields{"Action": "history", "ID": lesson["ID"]}
	run(peer, second, "work", history, "first session draft", true)
	run(peer, second, "work", history, remove["RequestID"].(uuid.UUID).String(), true)
	run(project, first, "work", history, "404", false)
	settings, err := grants.Settings(ctx)
	must(err)
	var sid uuid.UUID
	for _, d := range settings.Devices {
		if d.ID == b.Device && d.Project == project && d.Native == first.String() {
			sid = d.Session
		}
	}
	var projectDoc fields
	if os.Getenv("WUMODE_TEST_REVIEW_BROWSER") == "1" {
		must(json.Unmarshal(run(project, second, "search", fields{"query": "browserreview497"}, "browserreview497", true), &response))
		if len(response.Hits) == 0 {
			t.Fatal("missing project excerpt")
		}
		projectDoc = fields{"snapshot": response.Snapshot, "document_id": response.Hits[0].ID}
		run(project, second, "document", projectDoc, "browserreview497", true)
	}
	owner("agent-access", fields{"Device": b.Device, "Session": sid, "Revision": settings.Revision, "Business": false}, 204)
	if projectDoc != nil {
		run(project, second, "document", projectDoc, "401", false)
		run(project, first, "search", fields{"query": "browserreview497"}, "401", false)
		run(project, second, "work", fields{"Action": "lessons", "Query": "browserreview497"}, "401", false)
	}
	run(peer, second, "document", expand, "401", false)
	run(peer, first, "search", query, "401", false)
	run(project, second, "work", read, "401", false)
	run(project, first, "work", save, "401", false)
	run(peer, second, "work", lesson, "401", false)
	run(peer, first, "work", remove, "401", false)
	t.Log("Windows CLI + isolated Hub: 2 projects, 2 chats, explicit personal/project revisions, approved shared candidate, stale link, index lag and recovery, revoked reads and retries")
}
