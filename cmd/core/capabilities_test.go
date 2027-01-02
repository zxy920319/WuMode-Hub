package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// New UI destinations, board handlers and RPCs must be classified even before
// a CLI implementation exists. Printing gaps makes the backlog inspectable.
func TestCapabilitiesCoverage(t *testing.T) {
	ops := capabilityAccess{}.operations()
	for _, key := range []string{"board.find", "board.wishes", "ideas.idea_recent", "memory.personal.note_titles", "memory.personal.open_note"} {
		if ops[key].Status != "owner_required" || ops[key].Target != "workspace" || ops[key].Entry != "" {
			t.Errorf("%s must remain owner-only", key)
		}
	}
	if ops["board.context-preview"].Status != "owner_required" {
		t.Fatal("Owner preview must not grant an Agent access to the browser's context")
	}
	for name, op := range ops {
		if op.Target != "project" && op.Target != "workspace" || op.Status != "available" && (op.Reason == "" || op.Next == "") {
			t.Errorf("incomplete %s: %+v", name, op)
		}
		switch op.Status {
		case "owner_required", "unsupported":
			if op.Entry != "" {
				t.Errorf("%s advertises nonexistent Agent entry", name)
			}
			if op.Status == "unsupported" {
				t.Error("Agent coverage gap:", name)
			}
		case "available", "conditional", "denied":
			if op.Entry == "" {
				t.Errorf("%s missing entry", name)
			}
		default:
			t.Errorf("%s invalid status", name)
		}
	}
	scan := func(path, pattern string, check func(string) bool) {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		matches := regexp.MustCompile(pattern).FindAllSubmatch(raw, -1)
		if len(matches) == 0 {
			t.Fatalf("no routes found in %s, update coverage check", path)
		}
		for _, m := range matches {
			if !check(string(m[1])) {
				t.Errorf("unclassified operation in %s: %s", path, m[1])
			}
		}
	}
	scan("../../apps/web/src/navigation.tsx", `(?m)^\s*\["([^"]+)",\s*t\(`, func(area string) bool {
		for key := range ops {
			if strings.HasPrefix(key, area+".") {
				return true
			}
		}
		return false
	})
	handlers := map[string]string{
		"/workspace/wishes": "board.wishes",
		"/document-sources": "board.document_sources",
		"/context-preview":  "board.context-preview",
		"/find":             "board.find",
		"/memory":           "memory.capabilities", "/files": "files.list", "/properties": "board.properties", "/ideas": "ideas.idea_search",
		"/automation": "automation.catalog", "/waza": "waza.list", "/launch": "board.launch", "/delivery": "board.delivery",
		"/edit": "board.task", "/workspace": "projects.edit_project", "/vault": "vault.vault_status", "/vault/dispatch": "vault.vault_dispatch",
		"/vault/control": "vault.vault_control", "/activity": "board.activity_snapshot", "/stream": "board.stream",
	}
	scan("owner.go", `boardPath\s*\+\s*"(/[^"]+)"`, func(path string) bool { return ops[handlers[path]].Status != "" })
	scan("waza.go", `in.Kind\s*==\s*"([^"]+)"`, func(kind string) bool { return ops["waza."+kind].Status != "" })
	scan("workspace_panel.go", `c.Action\s*[!=]=\s*"([^"]+)"`, func(action string) bool {
		if action == "document" {
			return ops["spec.spec"].Entry != "" && ops["spec.instruction"].Entry != ""
		}
		return ops["workspace."+action].Status != ""
	})
	scan("../../internal/adapters/postgres/files.go", `in.Kind\s*==\s*"([^"]+)"`, func(kind string) bool { return ops["files."+kind].Entry != "" })
	// Web endpoints dispatch several operations on one URL. Check the actual
	// action lists too, including a new operation with no remote route at all.
	for _, group := range []struct{ path, prefix string }{
		{"automation.go", "automation."}, {"ideas.go", "ideas."}, {"calendar.go", "calendar.personal."},
	} {
		scan(group.path, `(?m)^\s*case ("[a-z_]+"(?:,\s*"[a-z_]+")*):`, func(actions string) bool {
			for _, part := range strings.Split(actions, ",") {
				name := strings.Trim(strings.TrimSpace(part), `"`)
				key := group.prefix + name
				if key == "automation.run" {
					key += ".get"
				}
				if ops[key].Status == "" {
					return false
				}
			}
			return true
		})
	}
	// The setup panel sends several project-specific queries to one owner route.
	for _, source := range []string{"next-work.tsx", "project-health.tsx"} {
		scan("../../apps/web/src/"+source, `inspect(?:Project)?\(project,\s*csrf,\s*"([^"]+)"`, func(action string) bool { return ops["assistant."+action].Status != "" })
	}
	scan("project_health.go", `(?m)^\tcase ("[a-z_]+"(?:,\s*"[a-z_]+")*):`, func(actions string) bool {
		for _, part := range strings.Split(actions, ",") {
			if ops["assistant.projectHealth."+strings.Trim(strings.TrimSpace(part), `"`)].Status == "" {
				return false
			}
		}
		return true
	})
	for action := range remoteScopes {
		if action != "manage" && action != "files" && ops["board."+action].Entry != action {
			t.Errorf("unclassified remote action %s", action)
		}
	}
	scan("remote.go", `in.Kind\s*==\s*"([^"]+)"`, func(kind string) bool {
		switch kind {
		case "move_candidates":
			return ops["board.move_candidates"].Entry == "status move_candidates"
		case "milestone_close", "milestone_review", "milestone_child":
			return ops["board."+kind].Entry == "complete "+kind
		case "milestone_result":
			return ops["board.milestone_result"].Entry == "complete milestone_result"
		case "continue_active", "continue_blocked", "publication", "close_parent":
			return ops["board."+kind].Entry != ""
		}
		for _, op := range ops {
			if op.Entry == "manage "+kind || strings.HasPrefix(op.Entry, "manage "+kind+" ") {
				return true
			}
		}
		return kind == "capabilities" && ops["access.capabilities"].Entry == "capabilities"
	})
}

func TestTicketReadCatalog(t *testing.T) {
	a := capabilityAccess{}
	a.BoundProjectID = "p"
	a.ProjectScopes = map[string]map[authority.Scope]bool{"p": {authority.Read: true}}
	allowed, denied := a.operations(), (capabilityAccess{}).operations()
	for _, kind := range []string{"milestone_progress", "milestone_results", "delivery_gaps"} {
		if ticketReads[kind] == nil {
			t.Errorf("missing handler for %s", kind)
		}
	}
	for kind, handler := range ticketReads {
		op := allowed["board."+kind]
		if kind == "" || handler == nil || op.Entry != "manage "+kind || op.Status != "conditional" || op.Target != "project" || denied["board."+kind].Status != "denied" || entryScope("manage", kind) != authority.Read {
			t.Errorf("invalid declaration %q: %+v", kind, op)
		}
	}
	if ticketReads["unknown"] != nil || entryScope("manage", "unknown") == authority.Read {
		t.Fatal("unknown operation gained read access")
	}
}

func TestCapabilitiesPrerequisites(t *testing.T) {
	a := capabilityAccess{}
	a.BoundProjectID = "p"
	scopes := map[authority.Scope]bool{authority.Read: true, authority.PlanWrite: true, authority.ProjectManage: true, authority.ProjectCreate: true}
	a.ProjectScopes = map[string]map[authority.Scope]bool{"p": scopes}
	a.management = []string{"publish", "control"}
	ops := a.operations()
	for _, key := range strings.Fields("projects.create_project board.agent_approve board.force_close board.continue_work automation.publish automation.run.retry memory.lessons board.continue_active") {
		if ops[key].Status != "denied" {
			t.Errorf("%s incorrectly allowed %+v", key, ops[key])
		}
	}
	a.management = []string{"edit", "monitor"}
	scopes[authority.ExecutionReport] = true
	scopes[authority.ExecutionComplete] = true
	a.callable = true
	ops = a.operations()
	if ops["automation.catalog"].Status != "available" || ops["automation.publish"].Status != "denied" || ops["automation.run.get"].Status != "conditional" || ops["automation.run.retry"].Status != "denied" || ops["board.agent_approve"].Status != "conditional" || ops["automation.caller.invoke"].Reason == "no_callable_revision" {
		t.Fatal("did not recompute partial rights")
	}
}

func TestCapabilities(t *testing.T) {
	pool := migratedTestPool(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	w, p := uuid.New(), uuid.New()
	store := db.Owners{Pool: pool, Workspace: w}
	must(store.Bootstrap(ctx, uuid.NewString()))
	cookie, err := store.OpenBrowserSession(ctx)
	must(err)
	who, err := store.Resolve(ctx, cookie)
	must(err)
	owner := uuid.MustParse(who.SessionID)
	q := db.New(pool)
	_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: "DEMO", Name: "Demo", DefaultTicketType: "general"})
	must(err)
	dir, native := t.TempDir(), uuid.NewString()
	sid, d := registerBoundSession(t, ctx, q, w, p, native, dir)
	g := db.Grants{Owners: store, Keys: testKeys{}}
	grant, token, err := g.Issue(ctx, owner, db.GrantRequest{Session: sid, Project: p, Scopes: []authority.Scope{
		authority.Read, authority.PlanWrite, authority.Claim, authority.ExecutionStart, authority.ExecutionReport, authority.ExecutionComplete,
		authority.InstructionPublish, authority.SpecPublish, authority.VaultManage, authority.CalendarRead, authority.CalendarWrite, authority.ProjectManage, authority.ReviewWrite, authority.ProjectCreate,
	}, Expires: time.Now().Add(time.Hour)})
	must(err)
	s := httptest.NewUnstartedServer(nil)
	origin := "https://" + s.Listener.Addr().String()
	h, err := ownerHandler(store, origin, "")
	must(err)
	h.keys = testKeys{}
	s.Config.Handler = h
	s.StartTLS()
	defer s.Close()
	call := func(action string, in remote.Request, cred string, want int) []byte {
		t.Helper()
		in.Native = native
		if in.Project == uuid.Nil {
			in.Project = p
		}
		raw, err := json.Marshal(in)
		must(err)
		r := httptest.NewRequest(http.MethodPost, origin+remote.Prefix+action, bytes.NewReader(raw))
		r.URL.Scheme, r.URL.Host = "", ""
		r.Header.Set("Authorization", "Bearer "+cred)
		r.Header.Set("WuMode-Version", remote.Version)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != want {
			t.Fatalf("%s returned %d, want %d", action, rec.Code, want)
		}
		if bytes.Contains(rec.Body.Bytes(), []byte(token)) || bytes.Contains(rec.Body.Bytes(), []byte(native)) {
			t.Fatal("leaked credential or native session")
		}
		return rec.Body.Bytes()
	}
	query := remote.Request{Kind: "capabilities"}
	decode := func(data []byte) map[string]businessOperation {
		t.Helper()
		var out remote.Response
		must(json.Unmarshal(data, &out))
		var report capabilityReport
		must(json.Unmarshal(out.Context, &report))
		if report.Version != 1 || out.Device != d || out.Session != sid || report.Project != p || report.Workspace != w || report.Actor == uuid.Nil {
			t.Fatal("wrong capability report target or caller")
		}
		return report.Operations
	}
	// Empty project: distinguish malformed requests from a missing target.
	reads := []string{"milestone_progress", "milestone_results", "delivery_gaps"}
	for _, kind := range reads {
		req := remote.Request{Kind: kind, Ticket: uuid.New()}
		call("manage", req, "unknown", 401)
		for range 2 {
			call("manage", req, token, 404)
		}
		call("manage", remote.Request{Kind: kind}, token, 400)
		call("manage", remote.Request{Kind: kind, Ticket: req.Ticket, Key: uuid.New()}, token, 400)
		call("manage", remote.Request{Kind: kind, Ticket: req.Ticket, Task: json.RawMessage(`{}`)}, token, 400)
		call("manage", remote.Request{Kind: kind, Project: uuid.New(), Ticket: req.Ticket}, token, 404)
	}
	status := call("status", remote.Request{}, token, 200)
	if !bytes.Contains(status, []byte(`"capabilities_version":1`)) {
		t.Fatal("missing status negotiation")
	}
	ops := decode(call("manage", query, token, 200))
	if ops["waza.list"].Reason != "business_access_required" || ops["combo.save"].Status != "denied" || ops["automation.publish"].Reason != "missing_automation_right" || ops["automation.caller.invoke"].Reason != "no_callable_revision" || ops["projects.create_project"].Target != "workspace" || ops["projects.create_project"].Status == "denied" {
		t.Fatal("scopes incorrectly imply API or manager access")
	}
	catalog := remote.Request{Kind: "automation", Task: json.RawMessage(`{"action":"admin","admin":{"kind":"catalog"}}`)}
	call("manage", catalog, token, 403)
	call("manage", remote.Request{Kind: "capabilities", Task: json.RawMessage(`{}`)}, token, 400)
	call("manage", remote.Request{Kind: "capabilities", Project: uuid.New()}, token, 404)
	if !bytes.Contains(call("manage", query, "unknown", 401), []byte("unauthorized")) {
		t.Fatal("unknown credential")
	}
	if cli := os.Getenv("WUMODE_TEST_CAPABILITIES_EXE"); cli != "" {
		run := func(input string, args ...string) []byte {
			t.Helper()
			cmd := exec.CommandContext(ctx, cli, args...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "APPDATA="+dir, "LOCALAPPDATA="+dir, "XDG_CONFIG_HOME="+dir, "HOME="+dir, "WUMODE_SESSION_ID="+native, "CODEX_THREAD_ID="+native)
			cmd.Stdin = strings.NewReader(input)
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
		must(os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw}), 0600))
		run("", "config", origin, p.String(), cert)
		run(token, "login")
		if decode(run("", "capabilities"))["waza.list"].Status != "denied" {
			t.Fatal("CLI lost legacy grant denial")
		}
	}
	_, _, err = q.SetManager(ctx, db.Command{WorkspaceID: w, ProjectID: p, ActorID: uuid.MustParse(who.ActorID)}, db.DefinitionRequest{}, db.Manager{Session: sid, Rights: []string{"edit", "publish"}})
	must(err)
	call("manage", catalog, token, 200)
	ops = decode(call("manage", query, token, 200))
	if ops["automation.publish"].Status != "conditional" || ops["automation.select"].Status != "denied" {
		t.Fatal("stale or overbroad automation rights")
	}
	// A fresh read-only connection in a second project must not inherit the
	// previous project, workspace create right, or actor's management rights.
	other := uuid.New()
	_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: other, ProjectKey: "NEXT", Name: "Next", DefaultTicketType: "general"})
	must(err)
	otherSession, otherDevice := registerBoundSession(t, ctx, q, w, other, native, t.TempDir())
	_, otherToken, err := g.Issue(ctx, owner, db.GrantRequest{Session: otherSession, Project: other, Scopes: []authority.Scope{authority.Read}, Expires: time.Now().Add(time.Hour)})
	must(err)
	var switched remote.Response
	must(json.Unmarshal(call("manage", remote.Request{Kind: "capabilities", Project: other}, otherToken, 200), &switched))
	var report capabilityReport
	must(json.Unmarshal(switched.Context, &report))
	if switched.Session != otherSession || switched.Device != otherDevice || report.Workspace != w || report.Project != other || report.Operations["automation.publish"].Reason != "missing_scope" || report.Operations["projects.create_project"].Status != "denied" || report.Operations["board.overview"].Status != "available" {
		t.Fatal("capability report leaked state across projects")
	}
	call("manage", remote.Request{Kind: "capabilities", Project: other}, token, 404)
	call("manage", remote.Request{Kind: "automation", Project: other}, otherToken, 403)
	must(g.RevokeGrant(ctx, owner, grant))
	for _, kind := range reads {
		call("manage", remote.Request{Kind: kind, Ticket: uuid.New()}, token, 401)
	}
	for _, action := range []string{"status", "manage"} {
		if !bytes.Contains(call(action, query, token, 401), []byte("credential_inactive")) {
			t.Fatal("revocation not distinguished")
		}
	}
}

// The published operation matrix doubles as the regression index. Each group
// links success, refusal and recovery to test functions compiled by this suite.
func TestBusinessEvidence(t *testing.T) {
	raw, err := os.ReadFile("../../api/business-operations.md")
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]any{
		"testWorkspaceBusiness": testWorkspaceBusiness,
		"testBusinessAssistant": testBusinessAssistant,
		"testBusinessProject":   testBusinessProject,
		"testBusinessCLI":       testBusinessCLI,
		"TestBusinessCalendar":  TestBusinessCalendar,
	}
	covered := map[string]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		cols := strings.Split(line, "|")
		if len(cols) != 7 || !strings.Contains(cols[1], ".") {
			continue
		}
		for _, col := range cols[2:5] {
			if tests[strings.TrimSpace(col)] == nil {
				t.Errorf("missing success, refusal or recovery test for %s", cols[1])
			}
		}
		for _, name := range strings.Fields(cols[1]) {
			if _, ok := businessRules[name]; !ok || covered[name] {
				t.Errorf("stale or duplicate operation %s", name)
			}
			covered[name] = true
		}
	}
	for name := range businessRules {
		if !covered[name] {
			t.Errorf("add input and success/refusal/recovery evidence for %s", name)
		}
	}
}

func TestMemoryCapabilitiesByRegistration(t *testing.T) {
	a := capabilityAccess{memory: true}
	a.BoundProjectID = "memory"
	a.ProjectScopes = map[string]map[authority.Scope]bool{"memory": {authority.Read: true, authority.PlanWrite: true}}
	old := a.operations()
	a.business = true
	current := a.operations()
	for _, key := range []string{"memory.personal.list", "memory.pending", "memory.activity", "memory.import"} {
		if old[key].Status != "denied" || current[key].Status != "conditional" {
			t.Error(key, old[key], current[key])
		}
	}
	for _, key := range []string{"memory.search", "memory.personal.save", "memory.events", "memory.document", "memory.review"} {
		if current[key].Status != "conditional" {
			t.Error(key, current[key])
		}
	}
	for _, key := range []string{"memory.settings", "memory.decide", "memory.personal.forget"} {
		if current[key].Status != "owner_required" {
			t.Error(key, current[key])
		}
	}
	a.memory = false
	if a.operations()["memory.search"].Status != "denied" {
		t.Fatal("product check skipped")
	}
}
