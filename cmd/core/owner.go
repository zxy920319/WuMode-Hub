package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/githubapp"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/localgit"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

const ownerCookie = "__Host-wumode-owner"

//go:embed owner.html
var ownerTemplate string

//go:embed hub.css
var hubCSS string

var ownerHTML = []byte(strings.Replace(ownerTemplate, "/* hub-theme */", hubCSS, 1))

//go:embed session-drafts.js
var sessionDraftsJS []byte

//go:embed dialog-dismiss.js
var dialogDismissJS []byte

//go:embed owner.js
var ownerJS []byte

type ownerServer struct {
	ticketViews      db.TicketViews
	certFrom         time.Time
	certUntil        time.Time
	readiness        readinessCache
	homeHealth       db.HomeReader
	monitor          *monitorGateway
	liveTabs         atomic.Int32
	launches         launchStore
	messengerRunning atomic.Bool
	github           *githubapp.App
	milestoneQuota   githubapp.MilestoneQuota
	memoryDir        string
	memorySource     *githubapp.MemorySource
	localMemory      *localgit.Repo
	hookKey          []byte
	tailnet          *tailnetOwner
	app              *installedCalendar
	keys             db.DeviceKeys
	store            db.Owners
	origin, host     string
	moveNotice       *moveNotice
	mobileLinks      recoveryLinks
	proxy            netip.Addr
	loginMu          sync.Mutex
	attempts         int
	reset            time.Time
}

func ownerStore(ctx context.Context) (db.Owners, error) {
	w, err := uuid.Parse(os.Getenv("WUMODE_OWNER_WORKSPACE"))
	dsn := os.Getenv("WUMODE_OWNER_DATABASE")
	if err != nil || w == uuid.Nil || dsn == "" {
		return db.Owners{}, errors.New("invalid owner workspace configuration")
	}
	pool, err := openDatabase(ctx, dsn)
	if err != nil {
		return db.Owners{}, errors.New("invalid owner database configuration")
	}
	return db.Owners{Pool: pool, Workspace: w}, nil
}

func bootstrapOwner(ctx context.Context) error {
	store, err := ownerStore(ctx)
	if err != nil {
		return err
	}
	defer store.Pool.Close()
	if raw, ok := os.LookupEnv("WUMODE_OWNER_TAILSCALE_ID"); ok {
		if _, err := newTailnetOwner(raw); err != nil {
			return err
		}
		// Existing schema requires a verifier row. Never accept or retain an input password.
		return store.Bootstrap(ctx, rand.Text())
	}
	info, err := os.Stdin.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice != 0 {
		return errors.New("provide the initial owner password through redirected standard input")
	}
	input, err := io.ReadAll(io.LimitReader(os.Stdin, 1027))
	if err != nil || len(input) > 1026 {
		return errors.New("invalid owner password input")
	}
	pass := strings.TrimSuffix(strings.TrimSuffix(string(input), "\n"), "\r")
	if strings.ContainsAny(pass, "\r\n") || store.Bootstrap(ctx, pass) != nil {
		return errors.New("owner initialization failed, check database, enrollment and password requirements")
	}
	return nil
}

func validHubOrigin(origin string) error {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || origin != "https://"+u.Host || strings.ContainsAny(u.Host, "%, \t") {
		return errors.New("explicit HTTPS owner origin required")
	}
	if strings.HasSuffix(u.Host, ":") || strings.Contains(u.Host, "*") {
		return errors.New("invalid owner origin")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 || n == 443 || port != strconv.Itoa(int(n)) {
			return errors.New("use a canonical HTTPS origin")
		}
	}
	return nil
}

func ownerHandler(store db.Owners, origin, proxy string) (*ownerServer, error) {
	if err := validHubOrigin(origin); err != nil {
		return nil, err
	}
	var err error
	s := &ownerServer{store: store, origin: origin, host: strings.TrimPrefix(origin, "https://")}
	s.homeHealth = db.NewHomeReader(os.Getenv("WUMODE_HA_ORIGIN"), os.Getenv("WUMODE_HA_TOKEN_FILE"))
	if proxy != "" {
		s.proxy, err = netip.ParseAddr(proxy)
		if err != nil || s.proxy.Zone() != "" || !s.proxy.IsLoopback() {
			return nil, errors.New("configure one loopback proxy address")
		}
	}
	return s, nil
}

func single(r *http.Request, name, want string) bool {
	values := r.Header.Values(name)
	return len(values) == 1 && values[0] == want
}

func (s *ownerServer) trusted(r *http.Request) bool {
	allowQuery := r.Method == "GET" && (timelineQuery(r) || boardIndexQuery(r) || r.URL.Path == boardPath+"/activity" || reviewQuery(r) || strings.HasPrefix(r.URL.Path, memoryPrefix+"documents/") || strings.HasPrefix(r.URL.Path, memoryPrefix+"chunks/"))
	if r.Host != s.host || r.URL.IsAbs() || (r.URL.RawQuery != "" && !allowQuery) {
		return false
	}
	if len(r.Header.Values("Origin")) != 0 || (r.Method != "GET" && r.URL.Path != "/hooks/github" && !vaultNative(r.URL.Path)) {
		if !single(r, "Origin", s.origin) {
			return false
		}
	}
	for k := range r.Header {
		if k == "Forwarded" || strings.HasPrefix(k, "X-Forwarded-") && (!s.proxy.IsValid() || (k != "X-Forwarded-Proto" && k != "X-Forwarded-Host" && k != "X-Forwarded-For")) {
			return false
		}
	}
	if !s.proxy.IsValid() {
		return r.TLS != nil
	}
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	return err == nil && peer.Addr() == s.proxy && single(r, "X-Forwarded-Proto", "https") && single(r, "X-Forwarded-Host", s.host)
}

func csrf(token string) string {
	h := hmac.New(sha256.New, []byte(token))
	h.Write([]byte("wumode/owner/csrf/v1"))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

func setOwnerCookie(w http.ResponseWriter, token string) {
	c := &http.Cookie{Name: ownerCookie, MaxAge: 365 * 86400, Value: token, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode}
	if token == "" {
		// Remember sign-out even on a trusted network. Explicit login replaces this marker.
		c.Value = "signed-out"
	}
	http.SetCookie(w, c)
}

func readBody(w http.ResponseWriter, r *http.Request, value any) bool {
	return readLimited(w, r, value, 4096)
}
func readLimited(w http.ResponseWriter, r *http.Request, value any, limit int64) bool {
	if !single(r, "Content-Type", "application/json") {
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	return dec.Decode(value) == nil && dec.Decode(new(any)) == io.EOF
}

// A single owner has a single login budget. Never use forwarded client IPs
// to partition it. This also bounds simultaneous password derivations.
func (s *ownerServer) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password string `json:"password"`
	}
	if !readBody(w, r, &body) {
		w.WriteHeader(400)
		return
	}
	if !s.loginMu.TryLock() {
		w.WriteHeader(429)
		return
	}
	defer s.loginMu.Unlock()
	now := time.Now()
	if !now.Before(s.reset) {
		s.attempts = 0
		s.reset = now.Add(time.Minute)
	}
	if s.attempts >= 6 {
		w.WriteHeader(429)
		return
	}
	s.attempts++
	token, err := s.store.Login(r.Context(), body.Password)
	if errors.Is(err, authority.ErrUnknownCredential) {
		w.WriteHeader(401)
		return
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	s.attempts = 0
	setOwnerCookie(w, token)
	w.WriteHeader(204)
}

type ownerAudit struct{}

func (ownerAudit) Record(_ context.Context, e authority.AuditEvent) error {
	slog.Info("owner authorization", "workspace", e.WorkspaceID, "decision", e.Decision)
	return nil
}

func (s *ownerServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; connect-src 'self'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if !s.trusted(r) || len(r.Header.Values("Authorization")) != 0 && r.URL.Path == "/owner/login" {
		w.WriteHeader(403)
		return
	}
	if r.URL.Path == "/feeds/calendar.ics" || r.URL.Path == "/feeds/agenda" {
		s.feed(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/assistant/v1/") {
		s.assistant(w, r, uuid.Nil)
		return
	}
	if strings.HasPrefix(r.URL.Path, remote.Prefix+"desktop/") {
		s.desktopAPI(w, r, uuid.Nil)
		return
	}
	if strings.HasPrefix(r.URL.Path, remote.Prefix) {
		s.remote(w, r)
		return
	}
	if s.tailnet != nil && !s.tailnet.allows(r) {
		w.WriteHeader(403)
		return
	}
	if strings.HasPrefix(r.URL.Path, memoryPrefix) {
		s.memoryAPI(w, r)
		return
	}
	if r.URL.Path == "/hooks/github" {
		s.githubEvent(w, r)
		return
	}
	if s.app != nil && vaultNative(r.URL.Path) {
		s.vaultClient(w, r)
		return
	}
	if s.shell(w, r) {
		return
	}
	boardRead := s.app != nil && r.Method == "GET" && (r.URL.Path == boardPath || strings.HasPrefix(r.URL.Path, boardPath+"/"))
	boardWrite := s.app != nil && r.Method == "POST" && (r.URL.Path == boardPath+"/document-sources" || r.URL.Path == boardPath+"/find" || r.URL.Path == boardPath+"/context-preview" || r.URL.Path == boardPath+"/memory" || r.URL.Path == boardPath || r.URL.Path == boardPath+"/files" || r.URL.Path == boardPath+"/properties" || r.URL.Path == boardPath+"/ideas" || r.URL.Path == boardPath+"/automation" || r.URL.Path == boardPath+"/waza" || r.URL.Path == boardPath+"/launch" || r.URL.Path == boardPath+"/delivery" || r.URL.Path == boardPath+"/edit" || r.URL.Path == boardPath+"/workspace" || r.URL.Path == boardPath+"/workspace/wishes" || r.URL.Path == boardPath+"/vault" || r.URL.Path == boardPath+"/vault/dispatch" || r.URL.Path == boardPath+"/vault/control")
	appRead := s.app != nil && r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/app/data/")
	appWrite := s.app != nil && r.Method == "POST" && r.URL.Path == "/app/data"
	route := r.Method + " " + r.URL.Path
	switch route {
	case "GET /api/v1/health/live", "GET /api/v1/health/ready":
		core.Handler(s.store.Pool).ServeHTTP(w, r)
		return
	case "GET /owner/":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if s.tailnet != nil {
			_, _ = w.Write(s.tailnetPage())
			return
		}
		_, _ = w.Write(ownerHTML)
		return
	case "GET /owner/app.js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(sessionDraftsJS)
		_, _ = w.Write(dialogDismissJS)
		_, _ = w.Write(ownerJS)
		return
	case "POST /owner/resume":
		// The verified tailnet identity may explicitly start a new session
		// after sign-out. No background query can replace a revoked cookie.
		if s.tailnet == nil || !single(r, "Sec-Fetch-Site", "same-origin") || !single(r, "Origin", s.origin) || len(r.Header.Values("Authorization")) != 0 || !readBody(w, r, &struct{}{}) {
			w.WriteHeader(403)
			return
		}
		token, err := s.store.OpenBrowserSession(r.Context())
		if err != nil {
			w.WriteHeader(503)
			return
		}
		setOwnerCookie(w, token)
		w.WriteHeader(204)
		return
	case "POST /owner/login":
		if s.tailnet != nil {
			w.WriteHeader(404)
			return
		}
		s.login(w, r)
		return
	case "GET /owner/setup", "POST /owner/setup", "GET /owner/file-storage", "POST /owner/file-storage", "GET /owner/maintenance":
	case "POST /owner/mobile-recovery":
	case "POST /owner/personal-memory":
	case "POST /owner/assistant", "POST /owner/consent", "POST /owner/consent/status", "POST /owner/desktop/pair", "POST /owner/desktop/revoke":
	case "POST /owner/agent-access", "POST /owner/access", "POST /owner/feeds", "POST /owner/evidence", "GET /owner/devices", "POST /owner/devices", "GET /owner/sessions", "POST /owner/revoke", "POST /owner/grants", "POST /owner/grants/revoke", "POST /owner/devices/revoke":
	default:
		if !(s.app != nil && (messengerRoute(r) || (r.Method == "GET" && r.URL.Path == messengerPath+"stream"))) && !appRead && !appWrite && !boardRead && !boardWrite {
			w.WriteHeader(404)
			return
		}
	}
	cookies := r.CookiesNamed(ownerCookie)
	auto := s.tailnet != nil && route == "GET /owner/sessions" && single(r, "Sec-Fetch-Site", "same-origin") && single(r, "Sec-Fetch-Dest", "empty")
	if len(cookies) > 1 || len(cookies) == 0 && !auto || len(r.Header.Values("Authorization")) != 0 {
		w.WriteHeader(401)
		return
	}
	var token string
	if len(cookies) == 1 {
		token = cookies[0].Value
	}
	ctx := r.Context()
	event, err := authority.CheckEvent(ctx, s.store, ownerAudit{}, token, authority.Operation{WorkspaceID: s.store.Workspace.String(), Scope: authority.OwnerOnly}, time.Now())
	if err != nil {
		w.WriteHeader(503)
		return
	}
	if auto && len(cookies) == 0 && event.Decision != authority.Allowed {
		token, err = s.store.OpenBrowserSession(ctx)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		event, err = authority.CheckEvent(ctx, s.store, ownerAudit{}, token, authority.Operation{WorkspaceID: s.store.Workspace.String(), Scope: authority.OwnerOnly}, time.Now())
		if err != nil || event.Decision != authority.Allowed {
			w.WriteHeader(503)
			return
		}
	}
	if event.Decision != authority.Allowed {
		w.WriteHeader(401)
		return
	}
	if route == "GET /owner/sessions" {
		setOwnerCookie(w, token)
	}
	if r.Method == "GET" {
		if r.URL.Path == "/owner/maintenance" {
			s.maintenance(w, r)
			return
		}
		if r.URL.Path == "/owner/file-storage" {
			s.storageSettings(w, r)
			return
		}
		if r.URL.Path == "/owner/setup" {
			s.workspaceSetup(w, r)
			return
		}
		if r.URL.Path == messengerPath+"stream" {
			s.noticeStream(w, r, token)
			return
		}
		if messengerRoute(r) {
			serveMessenger(w, r)
			return
		}
		if boardRead && r.URL.Path == boardPath+"/stream" {
			s.hubStream(w, r, token)
			return
		}
		if boardRead {
			s.board(w, r, uuid.MustParse(event.ActorID))
			return
		}
		if appRead {
			s.appData(w, r, uuid.MustParse(event.ActorID))
			return
		}
		if r.URL.Path == "/owner/devices" {
			settings, err := (db.Grants{Owners: s.store, Keys: s.keys}).Settings(ctx)
			if err != nil {
				w.WriteHeader(503)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(settings)
			return
		}
		sessions, err := s.store.Sessions(ctx)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"notebook": notebookMode(), "calendar": s.app != nil, "current": event.SessionID, "sessions": sessions, "csrf": csrf(token)})
		return
	}
	if len(r.Header.Values("X-CSRF-Token")) != 1 || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(csrf(token))) != 1 {
		w.WriteHeader(403)
		return
	}
	if r.URL.Path == "/owner/mobile-recovery" {
		s.mobileRecovery(w, r)
		return
	}
	if r.URL.Path == "/owner/file-storage" {
		s.storageSettings(w, r)
		return
	}
	if r.URL.Path == "/owner/setup" {
		s.workspaceSetup(w, r)
		return
	}
	if messengerRoute(r) {
		serveMessenger(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/owner/desktop/") {
		s.desktopAPI(w, r, uuid.MustParse(event.SessionID))
		return
	}
	if r.URL.Path == "/owner/personal-memory" {
		s.personalMemory(w, r, uuid.MustParse(event.SessionID))
		return
	}
	if r.URL.Path == "/owner/assistant" {
		s.assistant(w, r, uuid.MustParse(event.ActorID))
		return
	}
	if boardWrite && r.URL.Path == boardPath+"/document-sources" {
		s.browserSources(w, r, event.SessionID)
		return
	}
	if boardWrite && r.URL.Path == boardPath+"/memory" {
		s.browserMemory(w, r, event.SessionID)
		return
	}
	if boardWrite {
		s.board(w, r, uuid.MustParse(event.ActorID))
		return
	}
	if appWrite {
		s.appData(w, r, uuid.MustParse(event.ActorID))
		return
	}
	if r.URL.Path == "/owner/feeds" {
		s.manageFeed(w, r, uuid.MustParse(event.ActorID))
		return
	}
	if r.URL.Path == "/owner/evidence" {
		s.trace(w, r)
		return
	}
	if r.URL.Path != "/owner/revoke" {
		s.changeGrant(w, r, uuid.MustParse(event.SessionID))
		return
	}
	var input struct {
		ID uuid.UUID `json:"id"`
	}
	if !readBody(w, r, &input) || input.ID == uuid.Nil {
		w.WriteHeader(400)
		return
	}
	current, err := uuid.Parse(event.SessionID)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	err = s.store.Revoke(ctx, current, input.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		w.WriteHeader(404)
		return
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	if input.ID == current {
		w.Header().Set("Clear-Site-Data", `"cache"`)
		setOwnerCookie(w, "")
	}
	w.WriteHeader(204)
}

func (s *ownerServer) changeGrant(w http.ResponseWriter, r *http.Request, owner uuid.UUID) {
	g := db.Grants{Owners: s.store, Keys: s.keys}
	var err error
	if r.URL.Path == "/owner/consent/status" {
		var input struct{ Challenge, Label string }
		if !readBody(w, r, &input) || len(input.Challenge) != 64 || input.Label == "" {
			w.WriteHeader(400)
			return
		}
		// Reconcile an interrupted first decision without ever replaying it.
		// Return a historical receipt, never credentials or current authority.
		var recorded bool
		err = s.store.Pool.QueryRow(r.Context(), `SELECT EXISTS (
          SELECT FROM device_consents c WHERE c.workspace_id=$1 AND c.challenge=$2
          AND c.selection->>'Label'=$3 AND c.selection->>'Business'='true')`, s.store.Workspace, input.Challenge, input.Label).Scan(&recorded)
		if err == nil {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]bool{"recorded": recorded})
			return
		}
	} else if r.URL.Path == "/owner/agent-access" {
		var input db.AccessEdit
		if !readLimited(w, r, &input, 256<<10) {
			w.WriteHeader(400)
			return
		}
		err = g.EditAccess(r.Context(), owner, input)
	} else if r.URL.Path == "/owner/consent" {
		var input struct {
			Scope, Challenge, Label    string
			Projects                   []uuid.UUID
			Scopes                     []authority.Scope
			MemoryRead, CreateProjects bool
			Expires                    time.Time
		}
		if !readBody(w, r, &input) {
			w.WriteHeader(400)
			return
		}
		if input.Scope != "projects" && input.Scope != "workspace" {
			w.WriteHeader(400)
			return
		}
		err = g.ApproveDevice(r.Context(), owner, db.Consent{Business: input.Scope == "workspace", Challenge: input.Challenge, Label: input.Label, Projects: input.Projects, Scopes: input.Scopes, MemoryRead: input.MemoryRead, CreateProjects: input.CreateProjects, Expires: input.Expires})
		if errors.Is(err, db.ErrEmptyWorkspace) {
			w.WriteHeader(422)
			return
		}
	} else if r.URL.Path == "/owner/access" {
		var input struct {
			ID       uuid.UUID
			Decision string
		}
		if !readBody(w, r, &input) || input.ID == uuid.Nil {
			w.WriteHeader(400)
			return
		}
		var result any
		result, err = g.ReviewAccess(r.Context(), owner, input.ID, input.Decision)
		if err == nil {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(result)
			return
		}
	} else if r.URL.Path == "/owner/devices" {
		var in db.Enrollment
		if !readBody(w, r, &in) {
			w.WriteHeader(400)
			return
		}
		var device uuid.UUID
		device, err = g.EnrollCodex(r.Context(), owner, in)
		if err == nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(map[string]uuid.UUID{"id": device})
			return
		}
	} else if r.URL.Path == "/owner/grants" {
		if s.keys == nil {
			w.WriteHeader(503)
			return
		}
		var input db.GrantRequest
		if !readBody(w, r, &input) {
			w.WriteHeader(400)
			return
		}
		var id uuid.UUID
		var token string
		id, token, err = g.Issue(r.Context(), owner, input)
		if err == nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "token": token})
			return
		}
	} else {
		var input struct {
			ID uuid.UUID `json:"id"`
		}
		if !readBody(w, r, &input) || input.ID == uuid.Nil {
			w.WriteHeader(400)
			return
		}
		if r.URL.Path == "/owner/devices/revoke" {
			err = g.RevokeDevice(r.Context(), owner, input.ID)
		} else {
			err = g.RevokeGrant(r.Context(), owner, input.ID)
		}
	}
	switch {
	case err == nil:
		w.WriteHeader(204)
	case errors.Is(err, db.ErrGrant):
		w.WriteHeader(400)
	case errors.Is(err, pgx.ErrNoRows):
		w.WriteHeader(404)
	default:
		w.WriteHeader(503)
	}
}
