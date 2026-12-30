package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Exercise the actual owner and Agent handlers against the same workspace.
// The callback after revocation retries a previously successful mutation.
func testAgentPrompts(t *testing.T, h *ownerServer, call func(string, string, any, any, ...int), fresh, legacy db.DeviceBundle, p1, p2 uuid.UUID, native string) func() {
	t.Helper()
	const route = remote.Prefix + "manage"
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	req := func(p uuid.UUID, kind string, task promptRequest) remote.Request {
		key := task.Key
		task.Key = uuid.Nil
		raw, err := json.Marshal(task)
		must(err)
		return remote.Request{Native: native, Project: p, Kind: kind, Key: key, Task: raw}
	}
	invoke := func(p uuid.UUID, kind string, task promptRequest, status int) json.RawMessage {
		t.Helper()
		var out remote.Response
		if status != 200 {
			call(route, fresh.Hub[p], req(p, kind, task), nil, status)
			return nil
		}
		call(route, fresh.Hub[p], req(p, kind, task), &out, status)
		if out.Device != fresh.Device || out.Session == uuid.Nil {
			t.Fatal("missing actor context")
		}
		return out.Context
	}
	list := promptRequest{Kind: "list"}
	call(route, legacy.Hub[p1], req(p1, "waza", list), nil, 403)
	call(route, "invalid", req(p1, "waza", list), nil, 401)
	var status remote.Response
	call(route, fresh.Hub[p1], remote.Request{Kind: "capabilities", Native: native, Project: p1}, &status, 200)
	var c capabilityReport
	must(json.Unmarshal(status.Context, &c))
	if c.Operations["waza.list"].Status != "available" || c.Operations["combo.get"].Entry != "manage combo get" {
		t.Fatal("no workspace catalog")
	}
	// Seed an existing prompt through the owner route, then search and reuse its ID.
	a := promptRequest{Kind: "save", ID: uuid.New(), Key: uuid.New(), Title: "First", Body: "保留原文\n  一  "}
	call(boardPath+"/waza", "", a, nil, 200)
	b := promptRequest{Kind: "save", ID: uuid.New(), Key: uuid.New(), Title: "Second", Body: "English\n中文  "}
	saved := req(p1, "waza", b)
	call(route, legacy.Hub[p1], saved, nil, 403)
	invoke(p1, "waza", b, 200)
	invoke(p1, "waza", b, 200)
	invalid := b
	invalid.Body = "reused with changes"
	invoke(p1, "waza", invalid, 409)
	for i := range 25 {
		invoke(p1, "waza", promptRequest{Kind: "save", ID: uuid.New(), Key: uuid.New(), Title: fmt.Sprint("Sample ", i), Body: "Body"}, 200)
	}
	seen := map[uuid.UUID]bool{}
	for _, offset := range []int{0, 25} {
		var page []promptRequest
		must(json.Unmarshal(invoke(p2, "waza", promptRequest{Kind: "list", Offset: offset}, 200), &page))
		if len(page) > 25 {
			t.Fatal("page too large")
		}
		for _, p := range page {
			seen[p.ID] = true
		}
	}
	if len(seen) != 27 || !seen[a.ID] || !seen[b.ID] {
		t.Fatal("incomplete library")
	}
	for _, query := range []string{"FIRST", "保留原文"} {
		var found []promptRequest
		must(json.Unmarshal(invoke(p2, "waza", promptRequest{Kind: "list", Query: query}, 200), &found))
		if len(found) != 1 || found[0].ID != a.ID || found[0].Body != a.Body {
			t.Fatal("search or reuse failed")
		}
	}
	sync := promptRequest{Kind: "sync", Sync: &syncRequest{Workspace: h.store.Workspace}}
	call(route, legacy.Hub[p1], req(p1, "waza", sync), nil, 403)
	invoke(p1, "combo", sync, 400)
	invoke(p1, "waza", promptRequest{Kind: "sync", Sync: &syncRequest{Workspace: uuid.New()}}, 403)
	if c.Operations["waza.sync"].Status != "available" {
		t.Fatal("missing Waza sync capability")
	}
	testSyncPages(t, h.store.Workspace, a, b, func(r promptRequest, code int) json.RawMessage { return invoke(p1, "waza", r, code) })
	combo := promptRequest{Kind: "save", ID: uuid.New(), Key: uuid.New(), Title: "Flow", Steps: []uuid.UUID{a.ID, b.ID}}
	invoke(p2, "combo", combo, 200)
	combo.Version = 1
	combo.Key = uuid.New()
	combo.Steps = []uuid.UUID{b.ID, a.ID}
	invoke(p2, "combo", combo, 200)
	combo.Key = uuid.New()
	invoke(p2, "combo", combo, 409)
	combo.Version = 2
	combo.Key = uuid.New()
	combo.Steps = []uuid.UUID{uuid.New()}
	invoke(p1, "combo", combo, 409)
	b.Version = 1
	b.Key = uuid.New()
	b.Body = "更新正文\n  保留空格  "
	invoke(p1, "waza", b, 200)
	b.Key = uuid.New()
	invoke(p1, "waza", b, 409)
	var web string
	call(boardPath+"/waza", "", promptRequest{Kind: "get", ID: b.ID}, &web, 200)
	if web != b.Body {
		t.Fatal("owner and agent differ")
	}
	lookup := promptRequest{Kind: "get", ID: combo.ID}
	var detail struct {
		ID      uuid.UUID
		Version int
		Steps   []promptRequest
	}
	must(json.Unmarshal(invoke(p1, "combo", lookup, 200), &detail))
	if detail.ID != combo.ID || detail.Version != 2 || len(detail.Steps) != 2 || detail.Steps[0].Body != b.Body || detail.Steps[1].ID != a.ID {
		t.Fatal("stale/wrong combo")
	}
	call(route, legacy.Hub[p1], req(p1, "waza", promptRequest{Kind: "effect_list", Effect: &db.EffectRequest{}}), nil, 403)
	call(route, legacy.Hub[p1], req(p1, "waza", promptRequest{Kind: "effect_delete", Key: uuid.New(), Effect: &db.EffectRequest{ID: uuid.New(), Version: 1}}), nil, 403)
	testEffectAPI(t, h.store.Workspace, func(r promptRequest, code int) json.RawMessage { return invoke(p1, "waza", r, code) })
	var audit bool
	must(h.store.Pool.QueryRow(t.Context(), "SELECT EXISTS(SELECT FROM command_receipts WHERE workspace_id=$1 AND project_id=$2 AND actor_id=$3 AND session_id=$4 AND request_key=$5)", h.store.Workspace, p1, c.Actor, status.Session, saved.Key).Scan(&audit))
	if !audit {
		t.Fatal("missing receipt identity")
	}
	if exe := os.Getenv("WUMODE_TEST_WAZA_EXE"); exe != "" {
		testWazaCLI(t, h, exe, fresh, p1, native, a.ID)
	}
	del := promptRequest{Kind: "delete", ID: a.ID, Key: uuid.New(), Version: 1}
	invoke(p1, "waza", del, 422)
	invoke(p1, "combo", promptRequest{Kind: "delete", ID: combo.ID, Key: uuid.New(), Version: 2}, 200)
	invoke(p2, "combo", lookup, 404)
	invoke(p2, "waza", promptRequest{Kind: "get", ID: a.ID}, 200)
	invoke(p1, "waza", del, 200)
	invoke(p2, "waza", promptRequest{Kind: "get", ID: a.ID}, 404)
	return func() {
		for _, p := range []uuid.UUID{p1, p2} {
			call(route, fresh.Hub[p], req(p, "waza", sync), nil, 401)
			call(route, fresh.Hub[p], req(p, "waza", list), nil, 401)
			call(route, fresh.Hub[p], req(p, "combo", combo), nil, 401)
		}
		call(route, fresh.Hub[p1], saved, nil, 401)
	}
}

func testWazaCLI(t *testing.T, h *ownerServer, exe string, b db.DeviceBundle, p uuid.UUID, native string, existing uuid.UUID) {
	t.Helper()
	s := httptest.NewUnstartedServer(nil)
	origin := "https://" + s.Listener.Addr().String()
	server, err := ownerHandler(h.store, origin, "")
	if err != nil {
		t.Fatal(err)
	}
	server.keys = testKeys{}
	s.Config.Handler = server
	s.StartTLS()
	defer s.Close()
	dir := t.TempDir()
	cert := filepath.Join(dir, "fixture.pem")
	if err = os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(input string, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), exe, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "APPDATA="+dir, "LOCALAPPDATA="+dir, "XDG_CONFIG_HOME="+dir, "HOME="+dir, "WUMODE_SESSION_ID="+native, "CODEX_THREAD_ID="+native)
		cmd.Stdin = strings.NewReader(input)
		v, err := cmd.CombinedOutput()
		if bytes.Contains(v, []byte(b.Hub[p])) {
			t.Fatal("credential printed")
		}
		if err != nil {
			t.Fatalf("CLI %s %v %s", args[0], err, v)
		}
		return v
	}
	run("", "config", origin, p.String(), cert)
	run(b.Hub[p], "login")
	id, key := uuid.New(), uuid.New()
	save := fmt.Sprintf(`{"kind":"combo","request_id":"%s","task":{"kind":"save","id":"%s","title":"CLI","steps":["%s"]}}`, key, id, existing)
	for range 2 {
		run(save, "manage")
	}
	raw := run(fmt.Sprintf(`{"kind":"combo","task":{"kind":"get","id":"%s"}}`, id), "manage")
	if !bytes.Contains(raw, []byte("保留原文")) {
		t.Fatal("no CLI readback")
	}
	run(fmt.Sprintf(`{"kind":"combo","request_id":"%s","task":{"kind":"delete","id":"%s","version":1}}`, uuid.New(), id), "manage")
	t.Log("CLI over TLS: combo save, replay, get and delete passed")
}

func testSyncPages(t *testing.T, ws uuid.UUID, a, b promptRequest, invoke func(promptRequest, int) json.RawMessage) {
	t.Helper()
	type entry struct {
		ID          uuid.UUID
		Title, Body *string
		Revision    string
		Version     int
		Effect      json.RawMessage
	}
	type page struct {
		Schema    int
		Workspace uuid.UUID `json:"workspace_id"`
		Items     []entry
		Next      *uuid.UUID
		Snapshot  string
	}
	read := func(s syncRequest) page {
		t.Helper()
		var result page
		if json.Unmarshal(invoke(promptRequest{Kind: "sync", Sync: &s}, 200), &result) != nil || result.Schema != 1 || result.Workspace != ws || len(result.Snapshot) != 64 || len(result.Items) > 25 {
			t.Fatal("invalid sync page")
		}
		return result
	}
	s := syncRequest{Workspace: ws}
	first := read(s)
	if first.Next == nil || len(first.Items) != 25 {
		t.Fatal("missing continuation")
	}
	s.After, s.Snapshot = first.Next, first.Snapshot
	last := read(s)
	if last.Next != nil || len(last.Items) != 2 || first.Snapshot != last.Snapshot {
		t.Fatal("inconsistent page")
	}
	known := map[uuid.UUID]string{}
	for _, v := range append(first.Items, last.Items...) {
		if known[v.ID] != "" || v.Revision == "" || v.Version != 1 || v.Body == nil || v.Title == nil || string(v.Effect) != "null" {
			t.Fatal("duplicate or incomplete prompt")
		}
		if v.ID == a.ID && *v.Body != a.Body || v.ID == b.ID && *v.Body != b.Body {
			t.Fatal("body mismatch")
		}
		known[v.ID] = v.Revision
	}
	if known[a.ID] == "" || known[b.ID] == "" {
		t.Fatal("lost items")
	}
	long := promptRequest{Kind: "save", ID: uuid.New(), Key: uuid.New(), Title: "Long", Body: "\n    " + strings.Repeat("测", 31995)}
	invoke(long, 200)
	invoke(promptRequest{Kind: "sync", Sync: &s}, 409)
	scan := func(want bool) {
		t.Helper()
		s := syncRequest{Workspace: ws, Known: known}
		found := false
		for {
			p := read(s)
			for _, v := range p.Items {
				if v.ID == long.ID {
					if found || v.Body == nil || *v.Body != long.Body || v.Version != int(long.Version+1) {
						t.Fatal("missing update")
					}
					found = true
					known[v.ID] = v.Revision
				} else if v.Body != nil || v.Title != nil || v.Revision != known[v.ID] {
					t.Fatal("unchanged prompt resent")
				}
			}
			if p.Next == nil {
				break
			}
			s.After, s.Snapshot = p.Next, p.Snapshot
		}
		if found != want {
			t.Fatal("add/delete not observed")
		}
	}
	scan(true)
	long.Key, long.Version, long.Body = uuid.New(), 1, "new\n  code  "
	invoke(long, 200)
	scan(true)
	invoke(promptRequest{Kind: "delete", ID: long.ID, Version: 2, Key: uuid.New()}, 200)
	scan(false)
}
