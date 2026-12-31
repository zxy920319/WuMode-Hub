package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func testUnified(t *testing.T, h *ownerServer, cookie *http.Cookie, csrf string, call func(string, *http.Cookie, string, string, string, int) *httptest.ResponseRecorder) {
	ctx := t.Context()
	_, private, _ := ed25519.GenerateKey(rand.Reader)
	h.keys = relocationFixture{key: private}
	defer func() { h.keys = testKeys{} }()
	w := h.store.Workspace
	q := db.New(h.store.Pool)
	p1, p2 := uuid.New(), uuid.New()
	if os.Getenv("MI_ACCEPTANCE") != "" {
		p1 = uuid.MustParse("04c5f01d-3d8f-451e-9cb6-70770a243ab6")
	}
	for i, p := range []uuid.UUID{p1, p2} {
		if _, err := q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: []string{"TRUST1", "TRUST2"}[i], Name: "Trust", DefaultTicketType: "general"}); err != nil {
			t.Fatal(err)
		}
	}
	api := func(action, secret string, in any, want int) []byte {
		t.Helper()
		buf, _ := json.Marshal(in)
		r := httptest.NewRequest("POST", remote.Prefix+action, bytes.NewReader(buf))
		r.Host = "core.test"
		r.TLS = &tls.ConnectionState{}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "https://core.test")
		r.Header.Set("WuMode-Version", remote.Version)
		r.Header.Set("Authorization", "Bearer "+secret)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != want {
			t.Fatalf("%s got %d want %d", action, rec.Code, want)
		}
		return rec.Body.Bytes()
	}
	var raw [32]byte
	rand.Read(raw[:])
	hash := sha256.Sum256(raw[:])
	secret := hex.EncodeToString(raw[:])
	consent := db.Consent{Challenge: hex.EncodeToString(hash[:]), Label: "test", Projects: []uuid.UUID{p1, p2}, Scopes: []authority.Scope{authority.Read, authority.VaultManage}, MemoryRead: true, CreateProjects: true}
	approvalBody := func(v db.Consent) []byte {
		b, _ := json.Marshal(map[string]any{"Scope": "projects", "Challenge": v.Challenge, "Label": v.Label, "Projects": v.Projects, "Scopes": v.Scopes, "MemoryRead": v.MemoryRead, "CreateProjects": v.CreateProjects, "Expires": v.Expires})
		return b
	}
	body := approvalBody(consent)
	call("consent", nil, string(body), "", "Bearer fixture", 401)
	call("consent", cookie, string(body), "", "", 403)
	call("consent", cookie, string(body), csrf, "", 204)
	call("consent", cookie, string(body), csrf, "", 400)
	native := uuid.NewString()
	in := map[string]any{"ReceiptVersion": 1, "Native": native, "Path": "/test", "Branch": "main"}
	api("connect", consent.Challenge, in, 404)
	var b db.DeviceBundle
	if err := json.Unmarshal(api("connect", secret, in, 200), &b); err != nil || len(b.Hub) != 2 || len(b.Memory) != 2 || b.Vault == "" {
		t.Fatal("bundle")
	}
	api("connect", secret, map[string]any{"ReceiptVersion": 1, "Native": uuid.New()}, 410)
	api("connect", secret, map[string]any{"ReceiptVersion": 1, "Native": native, "Acknowledge": b.Receipt}, 200)
	api("connect", secret, in, 410)
	status := func(p uuid.UUID, token, native string, want int) remote.Response {
		t.Helper()
		var r remote.Response
		buf := api("status", token, remote.Request{Project: p, Native: native}, want)
		if want == 200 && json.Unmarshal(buf, &r) != nil {
			t.Fatal("invalid status")
		}
		return r
	}
	// An ordinary unified device must not inherit workspace creation.
	rand.Read(raw[:])
	hash = sha256.Sum256(raw[:])
	limited := consent
	limited.Challenge = hex.EncodeToString(hash[:])
	limited.CreateProjects = false
	limited.Label = "limited"
	payload := approvalBody(limited)
	call("consent", cookie, string(payload), csrf, "", 204)
	var restricted db.DeviceBundle
	if err := json.Unmarshal(api("connect", hex.EncodeToString(raw[:]), in, 200), &restricted); err != nil {
		t.Fatal(err)
	}
	api("manage", restricted.Hub[p1], remote.Request{Kind: "create_project", Title: "Denied", Source: "DENIED", Project: p1, Native: native, Key: uuid.New(), Object: uuid.New()}, 403)
	call("devices/revoke", cookie, `{"id":"`+restricted.Device.String()+`"}`, csrf, "", 204)
	api("connect", hex.EncodeToString(raw[:]), in, 410)
	a := status(p1, b.Hub[p1], native, 200)
	var anchor struct {
		Key []byte `json:"instance_key"`
	}
	if json.Unmarshal(a.Context, &anchor) != nil || len(anchor.Key) != ed25519.PublicKeySize {
		t.Fatal("missing instance key")
	}
	moved, moveErr := ownerHandler(h.store, "https://replacement.test:9443", "")
	if moveErr != nil {
		t.Fatal(moveErr)
	}
	moved.keys = h.keys
	probeHub(t, moved, anchor.Key)
	h.moveNotice = &moveNotice{Origins: []string{moved.origin}, Until: time.Now().Add(time.Hour)}
	request := remote.Request{Kind: "move_candidates", Key: uuid.New(), Project: p1, Native: native}
	notice := api("status", b.Hub[p1], request, 200)
	if !bytes.Contains(notice, []byte(moved.origin)) || !bytes.Contains(notice, []byte(request.Key.String())) || bytes.Contains(status(p1, b.Hub[p1], native, 200).Context, []byte(moved.origin)) {
		t.Fatal("discovery isolation")
	}
	api("status", b.Hub[p2], request, 404)
	h.moveNotice = nil
	work := remote.Request{Kind: "memory_read", Project: p1, Native: native, Task: json.RawMessage(`{"Action":"capabilities"}`)}
	api("manage", b.Hub[p1], work, 200)
	work.Task = json.RawMessage(`{"Action":"settings","Mode":"auto"}`)
	api("manage", b.Hub[p1], work, 403)
	work.Task = json.RawMessage(`{"Action":"list","Scope":"personal"}`)
	api("manage", b.Hub[p1], work, 403)
	if !bytes.Contains(a.Context, []byte(`"memory_read":true`)) || !bytes.Contains(a.Context, []byte(`"unified_device":true`)) {
		t.Fatal("undiscoverable consent")
	}
	api("manage", b.Hub[p1], remote.Request{Kind: "create_project", Title: "Consent fixture", Source: "P13NEW", Project: p1, Native: native, Key: uuid.New(), Object: uuid.New()}, 200)
	other := status(p1, b.Hub[p1], uuid.NewString(), 200)
	if a.Device != b.Device || other.Device != b.Device || a.Session == other.Session || status(p2, b.Hub[p2], native, 200).Device != b.Device {
		t.Fatal("wrong session boundary")
	}
	status(p1, b.Hub[p2], native, 404)
	status(p1, b.Memory[p1], native, 401)
	api("manage", b.Hub[p1], remote.Request{Kind: "calendar", Project: p1, Native: native}, 403)
	mem := map[string]uuid.UUID{"Device": b.Device, "Project": p1}
	api("memory-check", b.Memory[p1], mem, 200)
	api("vault-check", b.Vault, mem, 200)
	api("vault-check", b.Memory[p1], mem, 403)
	api("vault-check", b.Vault, map[string]uuid.UUID{"Device": b.Device, "Project": uuid.New()}, 403)
	var seen bool
	if err := h.store.Pool.QueryRow(ctx, "SELECT seen IS NOT NULL FROM vault_pairs WHERE workspace_id=$1 AND device=$2", w, b.Device).Scan(&seen); err != nil || seen {
		t.Fatal("probe created presence", err)
	}
	api("memory-check", b.Memory[p2], mem, 403)
	if linked, e := q.VaultConsent(ctx, w, b.Device, &p1); !linked || e != nil {
		t.Fatal("vault binding", e)
	}
	outside := uuid.New()
	if _, e := q.VaultConsent(ctx, w, b.Device, &outside); e == nil {
		t.Fatal("foreign project")
	}
	sync := func(project uuid.UUID, want int) map[string]any {
		t.Helper()
		buf, _ := json.Marshal(map[string]any{"device": b.Device, "project": project, "agents": []string{"codex"}})
		req := httptest.NewRequest("POST", vaultPath+"sync", bytes.NewReader(buf))
		req.Header.Set("Authorization", "Bearer "+b.Vault)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.vaultClient(rec, req)
		if rec.Code != want {
			t.Fatalf("sync got %d want %d", rec.Code, want)
		}
		var result map[string]any
		if want == 200 && json.Unmarshal(rec.Body.Bytes(), &result) != nil {
			t.Fatal("sync response")
		}
		return result
	}
	sync(outside, 403)
	sync(p1, 200)
	ticket, run := uuid.New(), uuid.New()
	if err := q.RegisterTicket(ctx, db.RegisterTicketParams{WorkspaceID: w, ProjectID: p1, ID: ticket}); err != nil {
		t.Fatal(err)
	}
	task, _ := json.Marshal(map[string]any{"Device": b.Device, "File": "README.md", "Prompt": "read"})
	api("manage", b.Hub[p1], remote.Request{Project: p1, Native: native, Kind: "vault_dispatch", Ticket: ticket, Object: run, Key: uuid.New(), Task: task}, 200)
	if sync(p1, 200)["trusted_execution"] != run.String() {
		t.Fatal("trusted delivery")
	}
	if _, err := h.store.Pool.Exec(ctx, "DELETE FROM vault_runs WHERE workspace_id=$1 AND id=$2", w, run); err != nil {
		t.Fatal(err)
	}
	grants := db.Grants{Owners: h.store, Keys: h.keys}
	verifyMemory := func(p uuid.UUID, want bool) db.MemoryIdentity {
		t.Helper()
		id, err := grants.AuthorizeMemory(ctx, p, b.Memory[p])
		if want && (err != nil || id.Project != p || id.Device != b.Device || id.Grant == uuid.Nil) {
			t.Fatal("unresolved consent", err)
		}
		if !want && (err != db.ErrGrant || id != (db.MemoryIdentity{})) {
			t.Fatal("stale consent", err)
		}
		return id
	}
	verifyMemory(p1, true)
	verifyRead := testMemoryAPI(t, h, p1, p2, b.Memory[p1])
	if dir := os.Getenv("MI_ACCEPTANCE"); dir != "" {
		testMemoryArchive(t, h, p1, b, dir)
	}
	grant2 := verifyMemory(p2, true)
	if _, err := h.store.Pool.Exec(ctx, "UPDATE projects SET archived=true WHERE workspace_id=$1 AND id=$2", w, p2); err != nil {
		t.Fatal(err)
	}
	verifyMemory(p2, false)
	if _, err := h.store.Pool.Exec(ctx, "UPDATE projects SET archived=false WHERE workspace_id=$1 AND id=$2", w, p2); err != nil {
		t.Fatal(err)
	}
	verifyMemory(p2, true)
	if _, err := h.store.Pool.Exec(ctx, "UPDATE agent_grants SET revoked_at=clock_timestamp() WHERE workspace_id=$1 AND id=$2", w, grant2.Grant); err != nil {
		t.Fatal(err)
	}
	verifyMemory(p2, false)
	// A historical expired grant has no revocation timestamp. Exercise the
	// database clock without waiting for a real lease to expire.
	expired := uuid.New()
	_, err := h.store.Pool.Exec(ctx, `WITH old_grant AS (
 INSERT INTO agent_grants(workspace_id,id,project_id,session_id,verifier,scopes,issued_by,issued_at,expires_at,codex_device)
 SELECT workspace_id,$3,project_id,session_id,$4,scopes,issued_by,now()-interval '2 hours',now()-interval '1 hour',true
 FROM agent_grants WHERE workspace_id=$1 AND id=$2 RETURNING id)
 UPDATE consent_projects SET grant_id=(SELECT id FROM old_grant) WHERE workspace_id=$1 AND grant_id=$2`, w, grant2.Grant, expired, hash[:])
	if err != nil {
		t.Fatal(err)
	}
	verifyMemory(p2, false)
	verifyMemory(p1, true)
	call("devices/revoke", cookie, `{"id":"`+b.Device.String()+`"}`, csrf, "", 204)
	sync(p1, 403)
	verifyMemory(p1, false)
	verifyRead()
	for p, token := range b.Hub {
		status(p, token, native, 401)
	}
	api("memory-check", b.Memory[p1], mem, 403)
	api("vault-check", b.Vault, mem, 403)
	if _, e := q.VaultConsent(ctx, w, b.Device, &p1); e == nil {
		t.Fatal("revoked vault")
	}
	rand.Read(raw[:])
	hash = sha256.Sum256(raw[:])
	consent.Challenge = hex.EncodeToString(hash[:])
	consent.Expires = time.Now().Add(-time.Minute)
	body = approvalBody(consent)
	call("consent", cookie, string(body), csrf, "", 400)
}
