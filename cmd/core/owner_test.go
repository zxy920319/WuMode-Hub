package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	"github.com/zxy920319/WuMode-Hub/migrations"
)

func TestOwnerBoundary(t *testing.T) {
	const origin = "https://core.test"
	for _, invalid := range []string{"", "http://core.test", "https://core.test/path", "https://user@core.test", "https://core.test?x", "https://core.test:", "https://core.test:443", "https://core.test:65536", "https://*.test"} {
		if _, err := ownerHandler(db.Owners{}, invalid, ""); err == nil {
			t.Fatal(invalid)
		}
	}
	for _, tc := range []struct {
		name, proxy, peer, host, method, origin, proto, forwardHost string
		tls                                                         bool
		want                                                        int
	}{
		{"localhost is anonymous", "", "127.0.0.1:1234", "core.test", "GET", "", "", "", true, 401},
		{"cleartext", "", "127.0.0.1:1234", "core.test", "GET", "", "", "", false, 403},
		{"foreign host", "", "127.0.0.1:1234", "other.test", "GET", "", "", "", true, 403},
		{"foreign origin", "", "127.0.0.1:1234", "core.test", "POST", "https://other.test", "", "", true, 403},
		{"missing origin", "", "127.0.0.1:1234", "core.test", "POST", "", "", "", true, 403},
		{"forwarded in direct mode", "", "127.0.0.1:1234", "core.test", "GET", "", "https", "core.test", true, 403},
		{"untrusted peer", "127.0.0.2", "127.0.0.1:1234", "core.test", "GET", "", "https", "core.test", false, 403},
		{"wrong proxy host", "127.0.0.2", "127.0.0.2:1234", "core.test", "GET", "", "https", "other.test", false, 403},
		{"wrong scheme", "127.0.0.2", "127.0.0.2:1234", "core.test", "GET", "", "http", "core.test", false, 403},
		{"trusted proxy is anonymous", "127.0.0.2", "127.0.0.2:1234", "core.test", "GET", "", "https", "core.test", false, 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, err := ownerHandler(db.Owners{}, origin, tc.proxy)
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest(tc.method, "/owner/sessions", nil)
			if tc.method == "POST" {
				r.URL.Path = "/owner/login"
			}
			r.Host = tc.host
			r.RemoteAddr = tc.peer
			if tc.tls {
				r.TLS = &tls.ConnectionState{}
			}
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			if tc.proto != "" {
				r.Header.Set("X-Forwarded-Proto", tc.proto)
				r.Header.Set("X-Forwarded-Host", tc.forwardHost)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatal(w.Code)
			}
		})
	}
}

func TestOwnerSessions(t *testing.T) {
	dsn := os.Getenv("WUMODE_TEST_POSTGRES")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx, stop := context.WithTimeout(t.Context(), 180*time.Second)
	defer stop()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid test configuration")
	}
	schema := "owner_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	must(err)
	defer pool.Close()
	_, err = pool.Exec(ctx, "CREATE SCHEMA "+schema)
	must(err)
	defer func() { _, err := pool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); must(err) }()
	sql := stdlib.OpenDBFromPool(pool)
	defer sql.Close()
	provider, err := migrations.Provider(sql)
	must(err)
	_, err = provider.Up(ctx)
	must(err)
	store := db.Owners{Pool: pool, Workspace: uuid.New()}
	password := uuid.NewString()
	if store.Bootstrap(ctx, "short") == nil {
		t.Fatal("short bootstrap password")
	}
	must(store.Bootstrap(ctx, password))
	if store.Bootstrap(ctx, uuid.NewString()) == nil {
		t.Fatal("replaced existing owner")
	}
	const origin = "https://core.test"
	h, err := ownerHandler(store, origin, "")
	must(err)
	call := func(path string, cookie *http.Cookie, body, csrf, auth string, want int) *httptest.ResponseRecorder {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		url := "/owner/" + path
		if strings.HasPrefix(path, "/app/") {
			url = path
		}
		r := httptest.NewRequest(method, url, strings.NewReader(body))
		r.Host = "core.test"
		r.TLS = &tls.ConnectionState{}
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		if csrf != "" {
			r.Header.Set("X-CSRF-Token", csrf)
		}
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d want %d", path, w.Code, want)
		}
		if strings.Contains(w.Body.String(), password) || cookie != nil && strings.Contains(w.Body.String(), cookie.Value) {
			t.Fatal("credential in response")
		}
		return w
	}
	call("bootstrap", nil, "{}", "", "", 404)
	for _, path := range []string{"/api/v1/health/live", "/api/v1/health/ready", "/calendar/data"} {
		r := httptest.NewRequest("GET", path, nil)
		r.Host = "core.test"
		r.TLS = &tls.ConnectionState{}
		response := httptest.NewRecorder()
		h.ServeHTTP(response, r)
		want := 200
		if path == "/calendar/data" {
			want = 404
		}
		if response.Code != want {
			t.Fatalf("%s: %d", path, response.Code)
		}
	}
	call("login", nil, "{}", "", "Bearer fixture", 403)
	call("login", nil, `{"password":"wrong password here"}`, "", "", 401)
	call("sessions", nil, "", "", "Bearer "+uuid.NewString(), 401)
	login := func() *http.Cookie {
		b, _ := json.Marshal(map[string]string{"password": password})
		w := call("login", nil, string(b), "", "", 204)
		cookies := w.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatal("missing session cookie")
		}
		c := cookies[0]
		if c.Name != ownerCookie || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" {
			t.Fatal("unsafe cookie attributes")
		}
		return c
	}
	a, b := login(), login()
	if a.Value == b.Value {
		t.Fatal("shared cookie")
	}
	// Recreate the handler with a fresh pool to prove persistence.
	restarted, err := pgxpool.NewWithConfig(ctx, cfg)
	must(err)
	defer restarted.Close()
	h, err = ownerHandler(db.Owners{Pool: restarted, Workspace: store.Workspace}, origin, "")
	must(err)
	type listing struct {
		Current, CSRF string
		Sessions      []db.BrowserSession
	}
	list := func(c *http.Cookie) listing {
		w := call("sessions", c, "", "", "", 200)
		var data listing
		must(json.Unmarshal(w.Body.Bytes(), &data))
		return data
	}
	first, second := list(a), list(b)
	t.Run("owner file storage", func(t *testing.T) {
		const path = "file-storage"
		call(path, nil, "", "", "", 401)
		call(path, a, `{"action":"test"}`, "invalid", "", 403)
		call(path, a, `{"action":"test","target":"../etc"}`, first.CSRF, "", 403)
		call(path, a, `{"action":"test","target":"custom","path":"/etc"}`, first.CSRF, "", 400)
		root := t.TempDir()
		t.Setenv("WUMODE_FILE_CUSTOM", root)
		t.Setenv("WUMODE_FILE_CUSTOM_VOLUME", "private-marker")
		test := `{"action":"test","target":"custom"}`
		call(path, a, test, first.CSRF, "", 503)
		must(os.WriteFile(filepath.Join(root, ".wumode-volume"), []byte("private-marker"), 0600))
		res := call(path, a, test, first.CSRF, "", 200)
		var f fileSettings
		must(json.Unmarshal(res.Body.Bytes(), &f))
		if f.Proof == "" || strings.Contains(res.Body.String(), "private-marker") || !strings.Contains(res.Header().Get("Cache-Control"), "no-store") {
			t.Fatal("unsafe or missing proof")
		}
		apply := `{"action":"apply","target":"custom","proof":"` + f.Proof + `"}`
		call(path, a, apply, first.CSRF, "", 200)
		call(path, a, apply, first.CSRF, "", 409)
		must(json.Unmarshal(call(path, a, "", "", "", 200).Body.Bytes(), &f))
		if f.Active != "custom" || !f.Available || f.Revision != 1 {
			t.Fatal("storage not saved")
		}
		_, err = pool.Exec(ctx, "DELETE FROM workspace_file_storage")
		must(err)
	})
	t.Run("personal memory without projects", func(t *testing.T) {
		const path = "personal-memory"
		const body = `{"Action":"list"}`
		call(path, nil, body, "", "", 401)
		call(path, a, body, "wrong", "", 403)
		call(path, a, body, first.CSRF, "Bearer fixture", 401)
		call(path, a, `{"Action":"list","Project":"fake"}`, first.CSRF, "", 400)
		testPersonalMemory(t, func(other bool, in personalRequest, status int) string {
			data, err := json.Marshal(in)
			if err != nil {
				t.Fatal(err)
			}
			c, csrf := a, first.CSRF
			if other {
				c, csrf = b, second.CSRF
			}
			out := call(path, c, string(data), csrf, "", status)
			if out.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("cacheable personal memory")
			}
			return out.Body.String()
		})
		testPersonalRace(t, store)
	})
	t.Run("device grants", func(t *testing.T) { testGrants(t, ctx, h, a, first.CSRF, call) })
	t.Run("imported lifecycle", func(t *testing.T) { testImportedFlow(t, ctx, h, uuid.MustParse(first.Current)) })
	t.Run("Waza", func(t *testing.T) {
		var project uuid.UUID
		must(pool.QueryRow(ctx, "SELECT id FROM projects LIMIT 1").Scan(&project))
		old := h.app
		defer func() { h.app = old }()
		h.app = &installedCalendar{project: project}
		const path = "/app/board/waza"
		const automationPath = "/app/board/automation"
		call(automationPath, nil, "{}", "", "", 401)
		call(automationPath, a, "{}", "bad", "", 403)
		draft := `{"kind":"draft","request_id":"` + uuid.NewString() + `","id":"` + uuid.NewString() + `","draft":{"protocol_version":1,"title":"Read","trigger":"invoke","projects":{"` + project.String() + `":{}},"steps":[{"id":"data","kind":"load"}]}}`
		for range 2 {
			call(automationPath, a, draft, first.CSRF, "", 200)
		}
		const list = `{"kind":"list","query":"Test"}`
		call(path, nil, list, "", "", 401)
		call(path, a, list, "bad", "", 403)
		if call(path, a, list, first.CSRF, "", 200).Header().Get("X-WuMode-Workspace") != h.store.Workspace.String() {
			t.Fatal("missing Waza workspace")
		}
		post := func(in promptRequest, status int) string {
			data, _ := json.Marshal(in)
			return call(path, a, string(data), first.CSRF, "", status).Body.String()
		}
		in := promptRequest{Kind: "save", ID: uuid.New(), Key: uuid.New(), Title: "Review", Body: "Test 中文"}
		post(in, 200)
		post(in, 200)
		search := promptRequest{Kind: "list", Query: "test"}
		if strings.Count(post(search, 200), "Test 中文") != 1 {
			t.Fatal("replay or search")
		}
		in.Key = uuid.New()
		in.Version = 1
		in.Body = "Updated"
		post(in, 200)
		in.Key = uuid.New()
		in.Kind = "delete"
		post(in, 409)
		if !strings.Contains(post(promptRequest{Kind: "list"}, 200), "Updated") {
			t.Fatal("lost edit")
		}
		in.Version = 2
		second := promptRequest{Kind: "save", ID: uuid.New(), Key: uuid.New(), Title: "Document", Body: "Write"}
		post(second, 200)
		combo := promptRequest{Kind: "save", Combo: true, ID: uuid.New(), Key: uuid.New(), Title: "Design", Steps: []uuid.UUID{second.ID, in.ID}}
		post(combo, 200)
		post(combo, 200)
		shared := combo
		shared.ID = uuid.New()
		shared.Key = uuid.New()
		shared.Title = "Shared"
		post(shared, 200)
		second.Version = 1
		second.Key = uuid.New()
		second.Body = "Revised"
		post(second, 200)
		if post(promptRequest{Kind: "get", ID: second.ID}, 200) != `"Revised"` || strings.Count(post(promptRequest{Kind: "list", Combo: true}, 200), second.ID.String()) != 2 {
			t.Fatal("shared reference")
		}
		shared.Kind = "delete"
		shared.Version = 1
		shared.Key = uuid.New()
		post(shared, 200)
		post(in, 422)
		combo.Version = 1
		combo.Key = uuid.New()
		combo.Steps = []uuid.UUID{in.ID, second.ID}
		post(combo, 200)
		combo.Key = uuid.New()
		post(combo, 409)
		combo.Version = 2
		combo.Steps = []uuid.UUID{uuid.New()}
		post(combo, 409)
		rows := post(promptRequest{Kind: "list", Combo: true, Query: "design"}, 200)
		if !strings.Contains(rows, in.ID.String()+`","`+second.ID.String()) {
			t.Fatal(rows)
		}
		combo.Kind = "delete"
		combo.Key = uuid.New()
		post(combo, 200)
		if post(promptRequest{Kind: "get", ID: in.ID}, 200) != `"Updated"` || !strings.Contains(post(promptRequest{Kind: "choices"}, 200), "Document") {
			t.Fatal("missing prompt")
		}
		second.Kind = "delete"
		second.Version = 2
		second.Key = uuid.New()
		post(second, 200)
		in.Key = uuid.New()
		post(in, 200)
		post(in, 200)
		if post(promptRequest{Kind: "list"}, 200) != "[]" {
			t.Fatal("delete")
		}
	})
	testWorkspaceDrill(t, schema)
	_, err = pool.Exec(ctx, "TRUNCATE memory_actions,memory_settings,memory_proposals,memory_erasure_roots; UPDATE personal_memory_versions SET context_hint='',origin=''")
	must(err)
	// Verify the new guard before older rollback checks so a newer
	// constraint cannot mask a broken historical downgrade.
	var count int
	must(pool.QueryRow(ctx, "SELECT count(*) FROM personal_memory_versions").Scan(&count))
	if count > 0 {
		if _, err := provider.DownTo(ctx, 85); err == nil || !strings.Contains(err.Error(), "preserve_personal_memories") {
			t.Fatalf("expected personal memory downgrade guard, got %v", err)
		}
		_, err = pool.Exec(ctx, "TRUNCATE personal_memory_versions")
		must(err)
	}
	// Release reservations only in this disposable downgrade fixture.
	_, err = pool.Exec(ctx, "TRUNCATE ticket_numbers")
	must(err)
	if _, err := provider.DownTo(ctx, 55); err == nil {
		t.Fatal("lost charter history")
	}
	_, err = pool.Exec(ctx, "TRUNCATE execution_charters,space_charters")
	must(err)
	if _, err := provider.DownTo(ctx, 45); err == nil {
		t.Fatal("lost group delivery")
	}
	// Clear only the disposable schema before exercising earlier migrations.
	_, err = pool.Exec(ctx, "TRUNCATE group_decisions")
	must(err)
	// Clear only the disposable test schema so older rollback scenarios still run.
	if _, err := provider.DownTo(ctx, 31); err == nil {
		t.Fatal("lost records")
	}
	_, err = pool.Exec(ctx, "TRUNCATE project_records")
	must(err)
	if _, err := provider.DownTo(ctx, 30); err == nil {
		t.Fatal("lost execution history on rollback")
	}
	_, err = pool.Exec(ctx, "TRUNCATE run_events")
	must(err)
	_, err = provider.UpTo(ctx, 49)
	must(err)
	t.Run("parent backfill", func(t *testing.T) {
		testParentBackfill(t, ctx, h, b, provider)
	})
	t.Run("unified device consent", func(t *testing.T) { testUnified(t, h, a, first.CSRF, call) })
	// Release reservations only in this disposable downgrade fixture.
	_, err = pool.Exec(ctx, "TRUNCATE ticket_numbers")
	must(err)
	if _, err = provider.DownTo(ctx, 43); err == nil {
		t.Fatal("lost device consent")
	}
	// A failed downgrade can still remove later migrations. Restore the board schema.
	_, err = provider.Up(ctx)
	must(err)
	// Release only disposable fixture grants before older downgrade tests.
	_, err = pool.Exec(ctx, `UPDATE agent_grants SET revoked_at=clock_timestamp() WHERE id IN (SELECT grant_id FROM consent_projects) AND revoked_at IS NULL;
	TRUNCATE business_pickup,agent_access_pending,consent_projects,device_consents`)
	must(err)
	call("sessions", b, "", "", "Bearer fixture", 401)
	call("sessions", &http.Cookie{Name: ownerCookie, Value: first.Current}, "", "", "", 401)
	other := db.Owners{Pool: pool, Workspace: uuid.New()}
	if _, err := other.Resolve(ctx, b.Value); err == nil {
		t.Fatal("cross-workspace session")
	}

	if first.Current == second.Current || first.CSRF == second.CSRF || len(second.Sessions) != 2 {
		t.Fatal("not independent")
	}
	target := `{"id":"` + first.Current + `"}`
	call("revoke", b, target, "", "", 403)
	call("revoke", b, target, first.CSRF, "", 403)
	call("revoke", b, target, second.CSRF, "", 204)
	call("sessions", a, "", "", "", 401)
	if len(list(b).Sessions) != 1 {
		t.Fatal("wrong session revoked")
	}
	_, err = pool.Exec(ctx, "UPDATE owner_sessions SET created_at=now()-interval '2 days', expires_at=now()-interval '1 day' WHERE id=$1", second.Current)
	must(err)
	call("sessions", b, "", "", "", 401)

	if os.Getenv("WUMODE_TEST_OWNER_BROWSER") == "1" {
		if os.Getenv("WUMODE_TEST_CALENDAR_BROWSER") == "1" {
			t.Run("zero projects", runWorkspaceSetupBrowser)
		}
		t.Run("independent browsers", func(t *testing.T) {
			projectID := uuid.New()
			_, err := db.New(pool).CreateProject(ctx, db.CreateProjectParams{WorkspaceID: store.Workspace, ID: projectID, ProjectKey: "HOME", Name: "Home", DefaultTicketType: "general"})
			if err != nil {
				t.Fatal(err)
			}
			ticketID, snapshotID := uuid.New(), uuid.New()
			_, err = pool.Exec(ctx, "INSERT INTO ticket_work(workspace_id,project_id,id) VALUES ($1,$2,$3)", store.Workspace, projectID, ticketID)
			if err != nil {
				t.Fatal(err)
			}
			raw := `{"ticket":{"id":"` + ticketID.String() + `","title":"Trace fixture"}}`
			_, err = pool.Exec(ctx, `INSERT INTO context_snapshots(workspace_id,project_id,ticket_id,id,canonical_json,digest) VALUES ($1,$2,$3,$4,$5,encode(sha256(convert_to($5,'UTF8')),'hex'))`, store.Workspace, projectID, ticketID, snapshotID, raw)
			if err != nil {
				t.Fatal(err)
			}
			child := uuid.New()
			_, err = pool.Exec(ctx, "INSERT INTO ticket_work(workspace_id,project_id,id,state) VALUES ($1,$2,$3,'cancelled')", store.Workspace, projectID, child)
			if err != nil {
				t.Fatal(err)
			}
			_, err = pool.Exec(ctx, "INSERT INTO legacy_imports VALUES ($1,now(),repeat('0',64),'{}') ON CONFLICT DO NOTHING", store.Workspace)
			if err != nil {
				t.Fatal(err)
			}
			editable := uuid.New()
			_, err = pool.Exec(ctx, "INSERT INTO ticket_work(workspace_id,project_id,id) VALUES ($1,$2,$3)", store.Workspace, projectID, editable)
			must(err)
			for n, id := range []uuid.UUID{ticketID, child, editable} {
				meta := `{"project_id":"` + projectID.String() + `","title":"` + []string{"Parent item", "Child item", "Edit original"}[n] + `","tags":["Design","UI"],"definition":{"description":"Imported details","acceptance":[{"id":"AC-1","text":"Show detail"}]}}`
				_, err = pool.Exec(ctx, `INSERT INTO workspace_evidence VALUES($1,'tickets',$2,$3,$4::text::json,encode(sha256(convert_to($4,'UTF8')),'hex'))`, store.Workspace, n, id.String(), meta)
				if err != nil {
					t.Fatal(err)
				}
			}
			_, err = pool.Exec(ctx, "INSERT INTO board_parent_edges VALUES ($1,$2,$3,$4)", store.Workspace, projectID, child, ticketID)
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewUnstartedServer(nil)
			origin := "https://" + server.Listener.Addr().String()
			handler, err := ownerHandler(store, origin, "")
			if err != nil {
				t.Fatal(err)
			}
			handler.keys = testKeys{}
			if os.Getenv("WUMODE_TEST_CALENDAR_BROWSER") == "1" {
				handler.app = &installedCalendar{root: "../../apps/web/calendar-dist", project: projectID}
				_, snap := seedCharterSpace(t, ctx, handler)
				_, err = pool.Exec(ctx, "INSERT INTO memory_projects VALUES($1,$2,$3,'home','{}')", store.Workspace, snap, projectID)
				must(err)
				_, err = pool.Exec(ctx, "INSERT INTO memory_memberships VALUES($1,$2,$3,'wumode')", store.Workspace, snap, projectID)
				must(err)
			}
			server.Config.Handler = handler
			server.StartTLS()
			defer server.Close()
			root := t.TempDir()
			t.Setenv("WUMODE_FILE_ROOT", root)
			t.Setenv("WUMODE_FILE_VOLUME", "browser-fixture")
			must(os.WriteFile(filepath.Join(root, ".wumode-volume"), []byte("browser-fixture"), 0600))
			for _, kind := range []string{"CUSTOM", "NAS"} {
				dir := t.TempDir()
				t.Setenv("WUMODE_FILE_"+kind, dir)
				t.Setenv("WUMODE_FILE_"+kind+"_VOLUME", "browser-"+kind)
				must(os.WriteFile(filepath.Join(dir, ".wumode-volume"), []byte("browser-"+kind), 0600))
			}
			cmd := exec.CommandContext(ctx, "node", "owner.browser.mjs")
			spki := sha256.Sum256(server.Certificate().RawSubjectPublicKeyInfo)
			cmd.Env = []string{"OWNER_TEST_ORIGIN=" + origin, "OWNER_TEST_SPKI=" + base64.StdEncoding.EncodeToString(spki[:])}
			for _, name := range []string{"WUMODE_LIVE_PR72", "WUMODE_BOARD_SHOTS", "WUMODE_TEST_INSTALL", "WUMODE_TEST_CALENDAR_BROWSER", "WUMODE_TEST_SETTINGS_SHOTS", "PATH", "SystemRoot", "HOME", "USERPROFILE", "LOCALAPPDATA", "ProgramFiles", "ProgramFiles(x86)", "TEMP", "TMP", "COMSPEC", "APPDATA"} {
				if value, ok := os.LookupEnv(name); ok {
					cmd.Env = append(cmd.Env, name+"="+value)
				}
			}
			login := func() uuid.UUID {
				token, err := store.Login(ctx, password)
				must(err)
				ident, err := store.Resolve(ctx, token)
				must(err)
				return uuid.MustParse(ident.SessionID)
			}
			ownerID := login()
			sid, _ := registerBoundSession(t, ctx, db.New(pool), store.Workspace, projectID, "file-fixture", "test")
			g := db.Grants{Owners: store, Keys: handler.keys}
			gid, access, err := g.Issue(ctx, ownerID, db.GrantRequest{Session: sid, Project: projectID, Scopes: []authority.Scope{authority.Read, authority.PlanWrite}, Expires: time.Now().Add(time.Hour)})
			must(err)
			_, err = pool.Exec(ctx, "UPDATE owner_sessions SET created_at=now()-interval '2 days', expires_at=now()-interval '1 day' WHERE id=$1", ownerID)
			must(err)
			input, _ := json.Marshal(map[string]string{"password": password, "access": access, "ticket": ticketID.String()})
			cmd.Stdin = strings.NewReader(string(input))
			cmd.Stderr = os.Stderr
			if err := cmd.Run(); err != nil {
				t.Fatal("browser verification failed", err)
			}
			if os.Getenv("WUMODE_TEST_CALENDAR_BROWSER") == "1" {
				var recovered int
				must(pool.QueryRow(ctx, "SELECT count(*) FROM calendar_items WHERE workspace_id=$1 AND title='Recovered PWA entry'", store.Workspace).Scan(&recovered))
				if recovered != 1 {
					t.Fatalf("expected one recovered PWA event, got %d", recovered)
				}
			}
			must(g.RevokeGrant(ctx, login(), gid))
			// Clear browser-only entries in this disposable schema before downgrade.
			_, err = pool.Exec(ctx, "TRUNCATE personal_memory_versions,memory_actions,memory_settings,memory_proposals,memory_erasure_roots")
			must(err)
			// Clear browser-only Ideas before testing the guarded downgrade.
			_, err = pool.Exec(ctx, "TRUNCATE workspace_file_storage,agent_access_events,idea_artifacts,file_refs,file_versions,project_files,idea_provenance,idea_links,idea_events,ideas")
			must(err)
			// The browser now redeems a real consent in this disposable schema.
			// Verify both revocations before removing its fixture for downgrade tests.
			var verified int
			must(pool.QueryRow(ctx, `SELECT count(*) FROM business_access b JOIN execution_devices d
 ON (d.workspace_id,d.id)=(b.workspace_id,b.device)
 WHERE b.workspace_id=$1 AND d.revoked_at IS NOT NULL AND b.revoked_at IS NOT NULL
 AND NOT EXISTS (SELECT FROM consent_projects c JOIN agent_grants g ON (g.workspace_id,g.id)=(c.workspace_id,c.grant_id)
 WHERE c.workspace_id=b.workspace_id AND c.device=b.device AND g.revoked_at IS NULL)`, store.Workspace).Scan(&verified))
			if verified != 2 {
				t.Fatal("expected revoked first and converted registrations", verified)
			}
			// Remove only the browser fixtures. Keep the receiver FK active so
			// this fails if a dependent registration was unexpectedly created.
			_, err = pool.Exec(ctx, "DELETE FROM business_pickup; DELETE FROM business_access; DELETE FROM agent_access_pending; DELETE FROM consent_projects; DELETE FROM device_consents")
			must(err)
			if handler.app != nil {
				updated, err := db.New(pool).LiveContext(ctx, db.RemoteContextParams{WorkspaceID: store.Workspace, ProjectID: projectID, ID: editable})
				must(err)
				_, err = pool.Exec(ctx, "DELETE FROM fulfillment_events WHERE workspace_id=$1 AND project_id=$2", store.Workspace, projectID)
				must(err)
				// Three distinct edits from v1. Neither replay should increment the version.
				if updated.RowVersion != 4 || !strings.Contains(updated.CanonicalJson, "Revised ticket") || !strings.Contains(updated.CanonicalJson, "Later revision") || !strings.Contains(updated.CanonicalJson, "Board scope") || !strings.Contains(updated.CanonicalJson, "apps/web") || !strings.Contains(updated.CanonicalJson, "Show detail") {
					t.Fatal("owner edit and CLI context differ")
				}
				var original string
				must(pool.QueryRow(ctx, "SELECT record->>'title' FROM workspace_evidence WHERE workspace_id=$1 AND collection='tickets' AND source_id=$2", store.Workspace, editable.String()).Scan(&original))
				if original != "Edit original" {
					t.Fatal("changed imported original")
				}
				// Two type conversions in addition to the previous 10 edits.
				// The rejected writes and replay must not advance the version.
				must(pool.QueryRow(ctx, "SELECT title FROM owner_captures c JOIN ticket_work w USING(workspace_id,project_id,id) WHERE c.project_id=$1 AND c.title='Nested capture' AND w.due_date='2026-12-15' AND w.row_version=13", projectID).Scan(&original))
				var nid uuid.UUID
				must(pool.QueryRow(ctx, "SELECT id FROM owner_captures WHERE project_id=$1 AND title='Nested capture'", projectID).Scan(&nid))
				native, err := db.New(pool).LiveContext(ctx, db.RemoteContextParams{WorkspaceID: store.Workspace, ProjectID: projectID, ID: nid})
				must(err)
				var req db.Requirements
				must(json.Unmarshal([]byte(native.CanonicalJson), &req))
				if req.Ticket.Definition.Goal != "Family can read shared files" || req.Check("Proof", map[string]string{"AC-1": "verified"}) {
					t.Fatal("browser goal lost or completion accepted without goal verification")
				}
				proof := map[string]string{"AC-1": "verified", "goal.status": "achieved", "goal.result": "Family read shared files over WebDAV", "goal.evidence": "File contents matched", "goal.gaps": "none"}
				if !strings.Contains(native.CanonicalJson, "docs/requirements.md") || !strings.Contains(native.CanonicalJson, "Local editor") || !req.Check("Proof", proof) || !strings.Contains(native.CanonicalJson, "First revision") || !strings.Contains(native.CanonicalJson, "Read requirements") {
					t.Fatal("prepared capture missing live requirements")
				}
				_, err = pool.Exec(ctx, "DELETE FROM owner_captures WHERE project_id=$1 AND title='Nested capture'", projectID)
				must(err)
				// Check the browser moves before removing only these disposable captures.
				var closed, cascaded int
				groups := []string{"Finished group", "Finished group member", "Open group", "Open group member"}
				must(pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE c.title='Open group member' AND m.note LIKE 'Owner closed via parent %')
 FROM owner_captures c JOIN ticket_work w USING(workspace_id,project_id,id)
 JOIN owner_board_moves m ON (m.workspace_id,m.project_id,m.ticket_id,m.version)=(w.workspace_id,w.project_id,w.id,w.row_version)
 WHERE c.project_id=$1 AND c.title=ANY($2) AND w.state='done' AND m.state='done' AND m.actor_id=c.owner_id`, projectID, groups).Scan(&closed, &cascaded))
				if closed != len(groups) || cascaded != 1 {
					t.Fatal("group completion or owner audit missing", closed, cascaded)
				}
				// The separate manual promotion leaves its child in To do.
				var promoted, untouched int
				must(pool.QueryRow(ctx, `SELECT
 count(*) FILTER (WHERE c.title='Manual group' AND w.state='in_progress' AND w.session_id IS NULL),
 count(*) FILTER (WHERE c.title='Manual group member' AND w.state='todo' AND w.session_id IS NULL)
 FROM owner_captures c JOIN ticket_work w USING(workspace_id,project_id,id)
 WHERE c.project_id=$1`, projectID).Scan(&promoted, &untouched))
				if promoted != 1 || untouched != 1 {
					t.Fatal("manual promotion changed assignment or child state", promoted, untouched)
				}
				fixtures := append(groups, "Manual group", "Manual group member")
				_, err = pool.Exec(ctx, "DELETE FROM owner_captures WHERE project_id=$1 AND title=ANY($2)", projectID, fixtures)
				must(err)
				// Release reservations only in this disposable downgrade fixture.
				_, err = pool.Exec(ctx, "TRUNCATE ticket_numbers")
				must(err)
				_, err = pool.Exec(ctx, "TRUNCATE execution_charters,space_charters")
				must(err)
				if _, err = provider.DownTo(ctx, 33); err == nil {
					t.Fatal("lost appearance")
				}
				_, err = pool.Exec(ctx, "UPDATE projects SET category='',background='',dimming=0")
				must(err)
				if _, err = provider.DownTo(ctx, 32); err == nil {
					t.Fatal("lost custom preferences")
				}
				_, err = pool.Exec(ctx, "TRUNCATE project_repository_settings,project_records")
				must(err)
				// In the disposable schema, verify rollback cannot drop a populated capture table.
				if _, err := provider.DownTo(ctx, 16); err == nil {
					t.Fatal("downgrade lost captures")
				}
				tag, err := pool.Exec(ctx, "DELETE FROM owner_captures WHERE project_id=$1 AND title='Confirm shipment'", projectID)
				if err != nil || tag.RowsAffected() != 1 {
					t.Fatal("capture replay or downgrade failure", err)
				}
			}
		})
	}
	t.Run("Tailscale owner", func(t *testing.T) { testTailnetSession(t, h) })
	if os.Getenv("WUMODE_TEST_OWNER_BROWSER") != "1" || os.Getenv("WUMODE_TEST_CALENDAR_BROWSER") != "1" {
		_, err = pool.Exec(ctx, "TRUNCATE ticket_numbers")
		must(err)
	}
	_, err = provider.DownTo(ctx, 0)
	must(err)
}
