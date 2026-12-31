package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

func TestBusinessAccess(t *testing.T) {
	ctx := t.Context()
	pool := migratedTestPool(t)
	w, p1, p2, p3 := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	store := db.Owners{Pool: pool, Workspace: w}
	password := uuid.NewString()
	must(store.Bootstrap(ctx, password))
	browser, err := store.Login(ctx, password)
	must(err)
	q := db.New(pool)
	for project, key := range map[uuid.UUID]string{p1: "FIRST", p2: "SECOND"} {
		_, err := q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: project, ProjectKey: key, Name: key, DefaultTicketType: "general"})
		must(err)
	}
	start := func(workspace uuid.UUID) *ownerServer {
		h, err := ownerHandler(db.Owners{Pool: pool, Workspace: workspace}, "https://core.test", "")
		must(err)
		h.keys = testKeys{}
		h.app = &installedCalendar{project: p1}
		return h
	}
	h := start(w)
	call := func(path, token string, in, out any, want ...int) {
		t.Helper()
		method := http.MethodPost
		if in == nil {
			method = http.MethodGet
		}
		body, err := json.Marshal(in)
		must(err)
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		r.Host = "core.test"
		r.TLS = &tls.ConnectionState{}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "https://core.test")
		r.Header.Set("WuMode-Version", remote.Version)
		if token == "" && (strings.HasPrefix(path, "/owner/") || path == boardPath+"/waza") {
			r.AddCookie(&http.Cookie{Name: ownerCookie, Value: browser})
			r.Header.Set("X-CSRF-Token", csrf(browser))
		} else {
			if token == "" {
				t.Fatal("missing test credential")
			}
			r.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if !slices.Contains(want, rec.Code) {
			t.Fatalf("%s got %d want %v", path, rec.Code, want)
		}
		if out != nil {
			must(json.Unmarshal(rec.Body.Bytes(), out))
		}
	}

	call(boardPath+"/stream", "invalid", nil, nil, 401)
	_, err = pool.Exec(ctx, "UPDATE projects SET archived=true WHERE workspace_id=$1", w)
	must(err)
	call("/owner/consent", "", map[string]any{"Challenge": strings.Repeat("a", 64), "Label": "empty", "Scope": "workspace"}, nil, 422)
	_, err = pool.Exec(ctx, "UPDATE projects SET archived=false WHERE workspace_id=$1", w)
	must(err)
	native, chat := uuid.NewString(), uuid.NewString()
	login := map[string]any{"ReceiptVersion": 1, "Native": native, "Path": "/test", "Branch": "main"}
	expires := time.Now().UTC().Truncate(time.Second).Add(time.Hour)
	enroll := func(business bool) (db.DeviceBundle, string) {
		t.Helper()
		var raw [32]byte
		rand.Read(raw[:])
		challenge := sha256.Sum256(raw[:])
		secret := hex.EncodeToString(raw[:])
		input := map[string]any{"Challenge": hex.EncodeToString(challenge[:]), "Label": "same label"}
		limited := map[string]any{"Projects": []uuid.UUID{p1}, "Scopes": []authority.Scope{authority.Read}, "Expires": expires}
		if business {
			input["Scope"] = "workspace"
			for key, value := range map[string]any{"Projects": limited["Projects"], "Scopes": limited["Scopes"], "Expires": expires, "MemoryRead": true, "CreateProjects": true} {
				input[key] = value
				call("/owner/consent", "", input, nil, 400)
				delete(input, key)
			}
		} else {
			input["Scope"] = "projects"
			for key, value := range limited {
				input[key] = value
			}
		}
		call("/owner/consent", "", input, nil, 204)
		receipt := map[string]any{"Challenge": input["Challenge"], "Label": input["Label"]}
		var recorded struct{ Recorded bool }
		call("/owner/consent/status", "", receipt, &recorded, 200)
		if recorded.Recorded != business {
			t.Fatal("receipt did not distinguish legacy and business decisions")
		}
		receipt["Label"] = "different device"
		call("/owner/consent/status", "", receipt, &recorded, 200)
		if recorded.Recorded {
			t.Fatal("receipt for another device label")
		}
		call("/owner/consent/status", "invalid", receipt, nil, 401)
		_, err = pool.Exec(ctx, "UPDATE device_consents SET approved_at=now()-interval '1 day' WHERE workspace_id=$1 AND challenge=$2", w, input["Challenge"])
		must(err)
		var bundle db.DeviceBundle
		call(remote.Prefix+"connect", secret, login, &bundle, 200)
		var again db.DeviceBundle
		call(remote.Prefix+"connect", secret, login, &again, 200)
		if again.Device != bundle.Device || again.Hub[p1] != bundle.Hub[p1] || again.Receipt != bundle.Receipt || again.Receipt == uuid.Nil {
			t.Fatal("receipt mismatch")
		}
		ack := map[string]any{"Native": native, "ReceiptVersion": 1, "Acknowledge": bundle.Receipt}
		call(remote.Prefix+"connect", secret, ack, nil, 200)
		call(remote.Prefix+"connect", secret, ack, nil, 200)
		call(remote.Prefix+"connect", secret, login, nil, 410)
		if bundle.Device == uuid.Nil || bundle.Hub[p1] == "" {
			t.Fatal("missing device or project credential")
		}
		return bundle, secret
	}
	type state struct {
		Business *bool     `json:"business_access"`
		Pending  bool      `json:"access_pending"`
		Grant    uuid.UUID `json:"grant_id"`
		Expires  time.Time `json:"expires_at"`
	}
	status := func(b db.DeviceBundle, p uuid.UUID, thread string, business bool) (uuid.UUID, state) {
		t.Helper()
		var response remote.Response
		call(remote.Prefix+"status", b.Hub[p], remote.Request{Project: p, Native: thread}, &response, 200)
		var s state
		must(json.Unmarshal(response.Context, &s))
		if response.Device != b.Device || response.Session == uuid.Nil || s.Business == nil || *s.Business != business || s.Grant == uuid.Nil {
			t.Fatalf("unexpected identity or missing business_access=%t for %s", business, p)
		}
		return response.Session, s
	}
	edit := func(device, session uuid.UUID, business bool) map[string]any {
		t.Helper()
		var settings struct {
			Revision int64
			Devices  []struct {
				ID       uuid.UUID
				Session  uuid.UUID `json:"session_id"`
				Business *bool     `json:"business_access"`
			}
		}
		call("/owner/devices", "", nil, &settings, 200)
		for _, d := range settings.Devices {
			if d.ID == device && d.Session == session {
				if d.Business == nil || *d.Business == business {
					t.Fatal("owner settings do not reflect current authority")
				}
				return map[string]any{"Device": device, "Session": session, "Revision": settings.Revision, "Business": business}
			}
		}
		t.Fatal("missing device session")
		return nil
	}
	idea := func(project uuid.UUID) remote.Request {
		return remote.Request{Project: project, Native: native, Kind: "idea_write", Object: uuid.New(), Key: uuid.New(), Task: json.RawMessage(`{"original":"Business test"}`)}
	}
	manage := remote.Prefix + "manage"
	writeRead := func(token string, req remote.Request) {
		t.Helper()
		call(manage, token, req, nil, 200)
		var response remote.Response
		call(manage, token, remote.Request{Project: req.Project, Native: chat, Kind: "idea_get", Object: req.Object}, &response, 200)
		if !bytes.Contains(response.Context, []byte("Business test")) {
			t.Fatal("cannot read committed idea from new chat")
		}
	}

	// Same native thread and display label must not merge two agents' grants.
	legacy, _ := enroll(false)
	oldSession, old := status(legacy, p1, native, false)
	if !old.Expires.Equal(expires) || old.Pending || legacy.Hub[p2] != "" {
		t.Fatal("legacy consent expanded")
	}
	oldGrant := db.GrantRequest{Session: oldSession, Project: p1, Scopes: []authority.Scope{authority.Read}, Expires: expires}
	var separate struct{ Token string }
	call("/owner/grants", "", oldGrant, &separate, 201)
	call(remote.Prefix+"status", separate.Token, remote.Request{Project: p1, Native: native}, nil, 200)
	fresh, secret := enroll(true)
	sid, initial := status(fresh, p1, native, true)
	// Web subscriptions are owner-only, even for an active business credential.
	call(boardPath+"/stream", fresh.Hub[p1], nil, nil, 401)
	if initial.Pending || fresh.Memory[p1] == "" || fresh.Vault == "" {
		t.Fatal("incomplete business enrollment")
	}
	// A second agent on the same physical device has its own read-only session.
	actor, profile, binding, peerSession := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	_, err = q.CreateActor(ctx, db.CreateActorParams{WorkspaceID: w, ID: actor, Role: "agent"})
	must(err)
	_, err = q.RegisterAgentInstance(ctx, db.RegisterAgentInstanceParams{WorkspaceID: w, DeviceID: fresh.Device, ID: profile, ActorID: actor, Provider: "codex", ProfileLabel: "peer"})
	must(err)
	_, err = q.BindWorkspace(ctx, db.BindWorkspaceParams{WorkspaceID: w, ProjectID: p1, DeviceID: fresh.Device, ID: binding, LocalPath: "/test", Branch: "main"})
	must(err)
	_, err = q.RegisterSession(ctx, db.RegisterSessionParams{WorkspaceID: w, ProjectID: p1, DeviceID: fresh.Device, ProfileID: profile, BindingID: binding, ID: peerSession, ActorID: actor, NativeID: native})
	must(err)
	var peerKey struct{ Token string }
	peerGrant := oldGrant
	peerGrant.Session = peerSession
	call("/owner/grants", "", peerGrant, &peerKey, 201)
	peer := db.DeviceBundle{Device: fresh.Device, Hub: map[uuid.UUID]string{p1: peerKey.Token}}
	status(peer, p1, native, false)
	call(manage, peerKey.Token, idea(p1), nil, 403)
	saved := idea(p1)
	writeRead(fresh.Hub[p1], saved)
	call(manage, fresh.Hub[p1], saved, nil, 200)
	writeRead(fresh.Hub[p2], idea(p2))
	call(manage, legacy.Hub[p1], idea(p1), nil, 403)
	call(manage, "invalid", idea(p1), nil, 401)
	call(remote.Prefix+"status", fresh.Hub[p1], remote.Request{Project: p2, Native: native}, nil, 404)
	foreign := uuid.New()
	_, err = pool.Exec(ctx, "INSERT INTO workspaces(id) VALUES ($1)", foreign)
	must(err)
	h = start(foreign)
	call(remote.Prefix+"status", fresh.Hub[p1], remote.Request{Project: p1, Native: native}, nil, 401)
	h = start(w)
	other, _ := status(fresh, p1, chat, true)
	if sid == other {
		t.Fatal("new native thread reused the previous session")
	}

	call(manage, fresh.Hub[p1], remote.Request{Project: p1, Native: chat, Kind: "create_project", Title: "Later", Source: "LATER", Key: uuid.New(), Object: p3}, nil, 200)
	if _, s := status(legacy, p1, native, false); s.Pending {
		t.Fatal("legacy grant can claim future projects")
	}
	syncProjects := func(b db.DeviceBundle, projects ...uuid.UUID) {
		t.Helper()
		if _, s := status(b, p1, native, true); !s.Pending {
			t.Fatal("missing project delta")
		}
		var delta db.DeviceBundle
		call(remote.Prefix+"sync-access", b.Hub[p1], map[string]any{"Device": b.Device, "Project": p1}, nil, 400)
		request := map[string]any{"Device": b.Device, "Project": p1, "Native": native, "ReceiptVersion": 1}
		call(remote.Prefix+"sync-access", b.Hub[p1], request, &delta, 200)
		if delta.Receipt == uuid.Nil {
			t.Fatal("missing receipt")
		}
		request["Acknowledge"] = delta.Receipt
		call(remote.Prefix+"sync-access", b.Hub[p1], request, &db.DeviceBundle{}, 200)
		if delta.Device != b.Device {
			t.Fatal("delta for another device")
		}
		for _, p := range projects {
			writeRead(delta.Hub[p], idea(p))
			b.Hub[p] = delta.Hub[p]
			status(b, p, chat, true)
		}
		if _, s := status(b, p1, native, true); s.Pending {
			t.Fatal("delivered delta still pending")
		}
	}
	syncProjects(fresh, p3)
	// Deck uses the workspace registration, without a separate receiver grant.
	summaryTask, err := json.Marshal(businessTask{Operation: "assistant.project-summary", Input: json.RawMessage("{}")})
	must(err)
	summaryRequest := remote.Request{Kind: "business", Project: p3, Native: native, Task: summaryTask}
	var reply remote.Response
	call(manage, fresh.Hub[p3], summaryRequest, &reply, 200)
	var summary struct {
		Project uuid.UUID `json:"project_id"`
		Name    string    `json:"name"`
	}
	must(json.Unmarshal(reply.Context, &summary))
	if reply.Device != fresh.Device || reply.Session == uuid.Nil || summary.Project != p3 || summary.Name != "Later" {
		t.Fatal("new project summary not bound to the workspace device")
	}
	call(manage, fresh.Hub[p1], summaryRequest, nil, 404)
	revokedNotebook := notebookDevice(t, p1, native, func(in remote.Request, out *remote.Response, status int) {
		if out == nil {
			call(manage, fresh.Hub[p1], in, nil, status)
		} else {
			call(manage, fresh.Hub[p1], in, out, status)
		}
	})
	revokedBusiness := testWorkspaceBusiness(t, h, call, fresh, legacy, p1, native)
	revokedPrompts := testAgentPrompts(t, h, call, fresh, legacy, p1, p2, native)
	enable := edit(legacy.Device, oldSession, true)
	call("/owner/agent-access", fresh.Hub[p1], enable, nil, 401)
	enable["Session"] = sid
	call("/owner/agent-access", "", enable, nil, 400, 404)
	enable["Session"] = oldSession
	call("/owner/agent-access", "", enable, nil, 204)
	writeRead(legacy.Hub[p1], idea(p1))
	syncProjects(legacy, p2, p3)
	call(remote.Prefix+"status", separate.Token, remote.Request{Project: p1, Native: native}, nil, 401)
	call("/owner/agent-access", "", edit(legacy.Device, oldSession, false), nil, 204)
	call("/owner/agent-access", "", enable, nil, 400, 404)
	call("/owner/grants", "", oldGrant, nil, 400, 404)
	call(remote.Prefix+"status", separate.Token, remote.Request{Project: p1, Native: native}, nil, 401)
	for p, token := range legacy.Hub {
		call(remote.Prefix+"status", token, remote.Request{Project: p, Native: chat}, nil, 401)
	}

	// Recheck the already-authorized session at the write boundary after revocation.
	status(fresh, p1, chat, true)
	grants := db.Grants{Owners: store, Keys: h.keys}
	check := func(extra ...authority.Scope) error {
		op := authority.Operation{WorkspaceID: w.String(), ProjectID: p1.String(), Scope: authority.PlanWrite}
		return grants.RecheckRemoteWrite(ctx, q, fresh.Hub[p1], op, initial.Grant, p1, other, extra...)
	}
	must(check())
	must(check(authority.Read))
	if check(authority.Read, authority.OwnerOnly) == nil {
		t.Fatal("an allowed scope masked a denied scope")
	}
	call("/owner/agent-access", "", edit(fresh.Device, sid, false), nil, 204)
	if check() == nil || check(authority.Read) == nil {
		t.Fatal("in-flight request still authorized")
	}
	revoked := func() {
		t.Helper()
		call(manage, fresh.Hub[p3], summaryRequest, nil, 401)
		for p, token := range fresh.Hub {
			for _, thread := range []string{native, chat} {
				call(remote.Prefix+"status", token, remote.Request{Project: p, Native: thread}, nil, 401)
			}
		}
		call(boardPath+"/stream", fresh.Hub[p1], nil, nil, 401)
		call(manage, fresh.Hub[p1], saved, nil, 401)
		call(remote.Prefix+"connect", secret, login, nil, 410)
		anchor := map[string]any{"Device": fresh.Device, "Project": p1, "Native": native, "ReceiptVersion": 1}
		call(remote.Prefix+"sync-access", fresh.Hub[p1], anchor, nil, 403)
		call(remote.Prefix+"memory-check", fresh.Memory[p1], map[string]uuid.UUID{"Device": fresh.Device, "Project": p1}, nil, 403)
		if _, err := q.VaultConsent(ctx, w, fresh.Device, &p1); err == nil {
			t.Fatal("vault access survived revocation")
		}
	}
	revoked()
	revokedPrompts()
	revokedNotebook()
	status(peer, p1, native, false)
	replacement, _ := enroll(true)
	status(replacement, p1, native, true)
	revokedBusiness(replacement)
	revoked()
	var count int
	must(pool.QueryRow(ctx, "SELECT count(*) FROM idea_events WHERE idea_id=$1", saved.Object).Scan(&count))
	if count != 1 {
		t.Fatalf("expected one durable write, got %d", count)
	}
	var audited bool
	must(pool.QueryRow(ctx, `SELECT EXISTS (
        SELECT FROM idea_events e JOIN collaboration_sessions s
          ON (e.workspace_id,e.session_id,e.actor_id)=(s.workspace_id,s.id,s.actor_id)
        JOIN agent_grant_audit a ON a.workspace_id=e.workspace_id AND a.resolved_session_id=s.id
        WHERE e.workspace_id=$1 AND e.idea_id=$2 AND s.device_id=$3 AND s.id=$4
          AND a.grant_id=$5 AND a.scope='plan:write' AND a.decision='ALLOWED')`,
		w, saved.Object, fresh.Device, sid, initial.Grant).Scan(&audited))
	if !audited {
		t.Fatal("write cannot be traced to authorizing device and session")
	}
	var settings json.RawMessage
	call("/owner/devices", "", nil, &settings, 200)
	for _, credential := range []string{browser, secret, fresh.Hub[p1], fresh.Memory[p1], fresh.Vault, separate.Token, peerKey.Token} {
		if bytes.Contains(settings, []byte(credential)) {
			t.Fatal("credential in access activity")
		}
	}
}
