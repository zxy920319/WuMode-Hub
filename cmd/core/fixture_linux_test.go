//go:build linux

package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/secretfiles"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	"github.com/zxy920319/WuMode-Hub/migrations"
)

// TestRemoteFixture serves only a disposable Linux container. The parent test
// exchanges ephemeral credentials over private pipes, never a command line.
func TestRemoteFixture(t *testing.T) {
	origin := os.Getenv("WUMODE_TEST_REMOTE_ORIGIN")
	if !strings.HasPrefix(origin, "https://127.0.0.1:") {
		t.Skip("requires disposable CLI container")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	t.Setenv("WUMODE_FILE_ROOT", root)
	t.Setenv("WUMODE_FILE_VOLUME", "cli")
	must(os.WriteFile(filepath.Join(root, ".wumode-volume"), []byte("cli"), 0600))
	pool, err := pgxpool.New(ctx, "host=/var/run/postgresql user=postgres dbname=postgres sslmode=disable")
	must(err)
	defer pool.Close()
	conn := stdlib.OpenDBFromPool(pool)
	defer conn.Close()
	provider, err := migrations.Provider(conn)
	must(err)
	_, err = provider.Up(ctx)
	must(err)
	w, p, ticket := uuid.New(), uuid.New(), uuid.New()
	store := db.Owners{Pool: pool, Workspace: w}
	pass := uuid.NewString()
	must(store.Bootstrap(ctx, pass))
	cookie, err := store.Login(ctx, pass)
	must(err)
	owner, err := store.Resolve(ctx, cookie)
	must(err)
	h, err := ownerHandler(store, origin, "")
	must(err)
	dir := t.TempDir()
	must(os.Chmod(dir, 0700))
	for _, name := range []string{"signing.key", "verifier.key"} {
		var key [32]byte
		rand.Read(key[:])
		must(os.WriteFile(filepath.Join(dir, name), key[:], 0600))
	}
	h.keys, err = secretfiles.Load(dir)
	must(err)
	q := db.New(pool)
	_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: "TEST", Name: "Remote", DefaultTicketType: "general"})
	must(err)
	raceTicket := uuid.New()
	for _, ticket := range []uuid.UUID{ticket, raceTicket} {
		must(q.RegisterTicket(ctx, db.RegisterTicketParams{WorkspaceID: w, ProjectID: p, ID: ticket}))
		var criteria []string
		for i := 1; i <= 100; i++ {
			criteria = append(criteria, fmt.Sprintf(`{"id":"AC-%d","required":true}`, i))
		}
		data := fmt.Sprintf(`{"ready":true,"leaf":true,"ticket":{"type":"general","completion_gate":"work_completed","definition":{"acceptance":[%s]},"id":"%s"}}`, strings.Join(criteria, ","), ticket)
		must(q.StoreSnapshot(ctx, db.StoreSnapshotParams{WorkspaceID: w, ProjectID: p, TicketID: ticket, ID: uuid.New(), CanonicalJson: data, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(data))), CreatedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true}}))
	}
	s, device := registerBoundSession(t, ctx, q, w, p, os.Getenv("TEST_NATIVE"), os.Getenv("TEST_DIR"))
	grants := db.Grants{Owners: store, Keys: h.keys}
	_, token, err := grants.Issue(ctx, uuid.MustParse(owner.SessionID), db.GrantRequest{CodexDevice: true, Session: s, Project: p, Scopes: []authority.Scope{authority.Read, authority.Claim, authority.ExecutionStart, authority.ExecutionReport, authority.ExecutionComplete, authority.PlanWrite, authority.CalendarRead, authority.CalendarWrite}, Expires: time.Now().Add(time.Hour)})
	must(err)
	peerSession, _ := registerBoundSession(t, ctx, q, w, p, os.Getenv("TEST_NATIVE"), "/opt/isolated-peer")
	_, peerToken, err := grants.Issue(ctx, uuid.MustParse(owner.SessionID), db.GrantRequest{Session: peerSession, Project: p, Scopes: []authority.Scope{authority.Read, authority.Claim}, Expires: time.Now().Add(time.Hour)})
	must(err)
	doc := uuid.New()
	_, err = pool.Exec(ctx, `INSERT INTO documents(workspace_id,project_id,id,kind,title,body) VALUES($1,$2,$3,'spec','Long','draft')`, w, p, doc)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO document_revisions(workspace_id,project_id,document_id,revision,title,body,body_sha256,actor_id,change_note)
 SELECT $1,$2,$3,n,'Long',b,encode(sha256(convert_to(b,'UTF8')),'hex'),a.id,'test'
 FROM (SELECT id FROM actors WHERE workspace_id=$1 LIMIT 1) a,generate_series(1,33) n,
 LATERAL (SELECT rpad(n::text,1048576,'x') b) payload`, w, p, doc)
	must(err)
	// Commit the first report but drop its response before the CLI sees it.
	var dropped, ideaDropped, offline, launched, lostPoll, lostWithdraw, observeNative atomic.Bool
	var nativeOK, nativeDenied atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if observeNative.Load() {
			if r.URL.Path != "/remote/v1/status" {
				t.Error("unexpected native operation")
				w.WriteHeader(403)
				return
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			switch rec.Code {
			case http.StatusOK:
				nativeOK.Add(1)
			case http.StatusUnauthorized, http.StatusForbidden:
				nativeDenied.Add(1)
			default:
				t.Errorf("unexpected native HTTP %d", rec.Code)
			}
			for k, values := range rec.Header() {
				for _, v := range values {
					w.Header().Add(k, v)
				}
			}
			w.WriteHeader(rec.Code)
			_, _ = w.Write(rec.Body.Bytes())
			return
		}
		if offline.Load() {
			if launched.Load() && ((strings.HasSuffix(r.URL.Path, "/desktop/poll") && lostPoll.CompareAndSwap(false, true)) || (strings.HasSuffix(r.URL.Path, "/desktop/withdraw") && lostWithdraw.CompareAndSwap(false, true))) {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			if strings.HasSuffix(r.URL.Path, "/desktop/receipt") {
				raw, e := io.ReadAll(io.LimitReader(r.Body, 8193))
				if e != nil {
					panic(http.ErrAbortHandler)
				}
				r.Body = io.NopCloser(bytes.NewReader(raw))
				if bytes.Contains(raw, []byte(`"event":"launch"`)) {
					launched.Store(true)
				}
			}
		}
		if strings.HasSuffix(r.URL.Path, "/manage") && !ideaDropped.Load() {
			payload, e := io.ReadAll(r.Body)
			if e != nil {
				panic(http.ErrAbortHandler)
			}
			r.Body = io.NopCloser(bytes.NewReader(payload))
			if bytes.Contains(payload, []byte(`"kind":"idea_write"`)) && ideaDropped.CompareAndSwap(false, true) {
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, r)
				if rec.Code != 200 {
					t.Errorf("idea capture status %d", rec.Code)
				}
				panic(http.ErrAbortHandler)
			}
		}
		if strings.HasSuffix(r.URL.Path, "/report") && dropped.CompareAndSwap(false, true) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			if rec.Code != 200 {
				t.Errorf("first report status %d", rec.Code)
			}
			panic(http.ErrAbortHandler)
		}
		h.ServeHTTP(w, r)
	}))
	must(server.Listener.Close())
	server.Listener, err = net.Listen("tcp", ":8443")
	must(err)
	server.StartTLS()
	defer server.Close()
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	must(json.NewEncoder(os.Stdout).Encode(map[string]any{"doc": doc, "race": raceTicket, "peer": peerToken, "project": p, "token": token, "ticket": ticket, "cert": cert}))
	scanner := bufio.NewScanner(os.Stdin)
	if !scanner.Scan() {
		t.Fatal("expected launch session")
	}
	if scanner.Text() == "dsh" || strings.HasPrefix(scanner.Text(), "native-dsh ") {
		// Missing report scope must yield HTTP 403, not the legacy lost-ACK injection.
		dropped.Store(true)
		label := "session-" + uuid.NewString()
		scopes := []authority.Scope{authority.Read, authority.Claim, authority.ExecutionStart}
		if value, native := strings.CutPrefix(scanner.Text(), "native-dsh "); native {
			id, err := uuid.Parse(strings.TrimPrefix(value, "session-"))
			if err != nil || id == uuid.Nil || value != "session-"+id.String() {
				t.Fatal("native id")
			}
			label = value
			scopes = []authority.Scope{authority.Read}
			observeNative.Store(true)
		}
		sid, _ := registerProviderSession(t, ctx, q, w, p, "dsh:"+label, "/opt/local-dsh", "dsh")
		gid, key, err := grants.Issue(ctx, uuid.MustParse(owner.SessionID), db.GrantRequest{Session: sid, Project: p, Scopes: scopes, Expires: time.Now().Add(10 * time.Minute)})
		must(err)
		wrong, _ := registerBoundSession(t, ctx, q, w, p, "dsh:"+label, "/opt/wrong-provider")
		_, other, err := grants.Issue(ctx, uuid.MustParse(owner.SessionID), db.GrantRequest{Session: wrong, Project: p, Scopes: []authority.Scope{authority.Read}, Expires: time.Now().Add(10 * time.Minute)})
		must(err)
		must(json.NewEncoder(os.Stdout).Encode(map[string]any{"label": label, "key": key, "other": other, "session": sid}))
		if !scanner.Scan() || scanner.Text() != "revoke-dsh" {
			t.Fatal("missing DSH revoke")
		}
		if observeNative.Load() && (nativeOK.Load() != 2 || nativeDenied.Load() != 0) {
			t.Fatal("native login and status required")
		}
		must(grants.RevokeGrant(ctx, uuid.MustParse(owner.SessionID), gid))
		fmt.Println("revoked")
		if observeNative.Load() {
			if !scanner.Scan() || scanner.Text() != "native-finished" || nativeOK.Load() != 2 || nativeDenied.Load() != 1 {
				t.Fatal("native refusal missing")
			}
			observeNative.Store(false)
			fmt.Println("verified")
		}
		if !scanner.Scan() || scanner.Text() != "done" {
			t.Fatal("missing DSH finish")
		}
		return
	}
	if scanner.Text() == "desktop-offline" {
		offline.Store(true)
	}
	if scanner.Text() == "desktop" || offline.Load() {
		session, err := q.GetSession(ctx, db.GetSessionParams{WorkspaceID: w, ProjectID: p, ID: s})
		must(err)
		dest, binding := uuid.New(), uuid.New()
		_, err = q.RegisterDevice(ctx, db.RegisterDeviceParams{WorkspaceID: w, ID: dest, Label: "Desktop", PublicID: uuid.New()})
		must(err)
		_, err = q.BindWorkspace(ctx, db.BindWorkspaceParams{WorkspaceID: w, ProjectID: p, DeviceID: dest, ID: binding, LocalPath: "/opt/desktop-fixture", Branch: "main"})
		must(err)
		must(json.NewEncoder(os.Stdout).Encode([]uuid.UUID{w, session.ActorID, dest, binding}))
		for scanner.Scan() {
			op := scanner.Text()
			if op == "done" || strings.HasPrefix(op, "window-") {
				var pairs, dispatches, receipts, reversions, cancellations, reservations int
				must(pool.QueryRow(ctx, `SELECT count(*) FROM desktop_audit WHERE workspace_id=$1 AND action='model-once'`, w).Scan(&reservations))
				var changes int
				must(pool.QueryRow(ctx, `SELECT count(*) FROM desktop_audit WHERE workspace_id=$1 AND action='apply-once'`, w).Scan(&changes))
				if (op == "window-change" && (changes != 1 || reservations != 1)) || (op != "window-change" && changes != 0) {
					t.Fatal("wrong number of write approvals")
				}
				if reservations > 1 || op == "window-success" && reservations != 1 || (op == "window-decline" || op == "done") && reservations != 0 {
					t.Fatal("unexpected model reservations", reservations)
				}
				must(pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE action='pair'),count(*) FILTER(WHERE action='dispatch'),
 count(*) FILTER(WHERE action='receipt'),count(*) FILTER(WHERE action='revoke'),count(*) FILTER(WHERE action='cancel')
 FROM desktop_audit WHERE workspace_id=$1`, w).Scan(&pairs, &dispatches, &receipts, &reversions, &cancellations))
				ok := receipts == 5 && cancellations == 0 || receipts == 0 && cancellations == 1
				switch op {
				case "done":
				case "window-unconfirmed":
					ok = receipts == 4 && cancellations == 0 && reservations == 1
				case "window-change":
					ok = receipts == 7 && cancellations == 0
				case "window-success":
					ok = receipts == 5 && cancellations == 0
				case "window-decline":
					ok = receipts == 0 && cancellations == 0
				case "window-offline":
					ok = receipts == 4 && cancellations == 0 && lostPoll.Load() && lostWithdraw.Load()
				case "window-local":
					ok = receipts == 4 && cancellations == 0
				case "window-remote":
					ok = receipts == 4 && cancellations == 1
				default:
					ok = false
				}
				if pairs != 1 || dispatches != 1 || reversions != 1 || !ok {
					t.Fatal("duplicate or missing desktop audit")
				}
				return
			}
			if op == "restart-desktop" {
				// Replace the handler and the connection pool. No in-memory
				// lease, dispatch or receipt state may be needed after this.
				reopened, err := pgxpool.New(ctx, "host=/var/run/postgresql user=postgres dbname=postgres sslmode=disable")
				must(err)
				defer reopened.Close()
				next, err := ownerHandler(db.Owners{Pool: reopened, Workspace: w}, origin, "")
				must(err)
				next.keys = h.keys
				h = next
				fmt.Println("ready")
				continue
			}
			if (op != "pair" && op != "revoke") || !scanner.Scan() {
				t.Fatal("desktop test command")
			}
			req := httptest.NewRequest("POST", origin+"/owner/desktop/"+op, strings.NewReader(scanner.Text()))
			req.RequestURI = req.URL.RequestURI()
			req.URL.Scheme, req.URL.Host = "", ""
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", origin)
			req.Header.Set("X-CSRF-Token", csrf(cookie))
			req.AddCookie(&http.Cookie{Name: ownerCookie, Value: cookie})
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			fmt.Println(rec.Code)
		}
		t.Fatal("desktop fixture interrupted")
	}
	sid := uuid.MustParse(scanner.Text())
	linked := uuid.New()
	_, err = pool.Exec(ctx, "INSERT INTO ticket_work(workspace_id,project_id,id,session_id) VALUES ($1,$2,$3,$4)", w, p, linked, sid)
	must(err)
	payload, err := json.Marshal(map[string]uuid.UUID{"Project": p, "Ticket": linked, "Session": sid})
	must(err)
	req := httptest.NewRequest("POST", "/", strings.NewReader(string(payload)))
	req.Header.Set("Content-Type", "application/json")
	launch := httptest.NewRecorder()
	h.launchLink(launch, req)
	if launch.Code != 200 {
		t.Fatal("launch rejected")
	}
	_, err = os.Stdout.Write(launch.Body.Bytes())
	must(err)
	if !scanner.Scan() {
		t.Fatal("missing next step")
	}
	if scanner.Text() == "restart" {
		// Recreate the HTTPS server, pool and Hub with the original database and volume.
		handler := server.Config.Handler
		server.Close()
		reopened, e := pgxpool.New(ctx, "host=/var/run/postgresql user=postgres dbname=postgres sslmode=disable")
		must(e)
		defer reopened.Close()
		restored := db.Owners{Pool: reopened, Workspace: w}
		h, err = ownerHandler(restored, origin, "")
		must(err)
		h.keys, err = secretfiles.Load(dir)
		must(err)
		restarted := httptest.NewUnstartedServer(handler)
		must(restarted.Listener.Close())
		restarted.Listener, err = net.Listen("tcp", ":8443")
		must(err)
		restarted.StartTLS()
		defer restarted.Close()
		fmt.Println("ready")
		if !scanner.Scan() {
			t.Fatal("missing revoke")
		}
	}
	if scanner.Text() != "revoke" {
		t.Fatal("missing revoke")
	}
	must(grants.RevokeDevice(ctx, uuid.MustParse(owner.SessionID), device))
	var n int
	must(pool.QueryRow(ctx, "SELECT count(*) FROM remote_progress WHERE workspace_id=$1", w).Scan(&n))
	if n != 1 {
		t.Fatal("unexpected report count", n)
	}
	var proof map[string]string
	var raw []byte
	must(pool.QueryRow(ctx, `SELECT payload->'evidence' FROM execution_results r JOIN executions e ON e.id=r.execution_id AND e.workspace_id=r.workspace_id AND e.project_id=r.project_id WHERE r.workspace_id=$1 AND r.project_id=$2 AND e.ticket_id=$3`, w, p, ticket).Scan(&raw))
	must(json.Unmarshal(raw, &proof))
	for i := 1; i <= 100; i++ {
		if proof[fmt.Sprintf("AC-%d", i)] != strings.Repeat("测", 12) {
			t.Fatal("missing proof", i)
		}
	}
	fmt.Println("revoked")
	if !scanner.Scan() || scanner.Text() != "done" {
		t.Fatal("missing completion")
	}
}
