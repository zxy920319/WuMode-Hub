package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

func TestFreshOwnerApp(t *testing.T) {
	ctx := t.Context()
	pool := migratedTestPool(t)
	store := db.Owners{Pool: pool, Workspace: uuid.New()}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	pass := uuid.NewString()
	must(store.Bootstrap(ctx, pass))
	token, err := store.Login(ctx, pass)
	must(err)
	root := t.TempDir()
	const origin = "https://fresh.test"
	h, err := ownerHandler(store, origin, "")
	must(err)
	must(h.installApp(root, ""))
	if h.app != nil {
		t.Fatal("missing assets enabled app")
	}
	must(os.WriteFile(filepath.Join(root, "index.html"), []byte("shell"), 0600))
	if h.installApp(root, "invalid") == nil {
		t.Fatal("accepted invalid pin")
	}
	restart := func(pin string) {
		t.Helper()
		var err error
		h, err = ownerHandler(store, origin, "")
		must(err)
		must(h.installApp(root, pin))
	}
	restart("")
	call := func(path, body string, auth bool, want int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		r.URL.Scheme = ""
		r.URL.Host = ""
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		if auth {
			r.AddCookie(&http.Cookie{Name: ownerCookie, Value: token})
			r.Header.Set("X-CSRF-Token", csrf(token))
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d", method, path, w.Code, want)
		}
		return strings.TrimSpace(w.Body.String())
	}
	const calendar = "/app/data/2026-12-01"
	call("/app/", "", false, 200)
	call(boardPath, "", false, 401)
	call(calendar, "", false, 401)
	foreign := db.Owners{Pool: pool, Workspace: uuid.New()}
	must(foreign.Bootstrap(ctx, uuid.NewString()))
	other := uuid.New()
	_, err = pool.Exec(ctx, "INSERT INTO projects(workspace_id,id,project_key,name,default_ticket_type) VALUES($1,$2,'OTHER','Other','general')", foreign.Workspace, other)
	must(err)
	if call(boardPath, "", true, 200) != "[]" || call(calendar, "", true, 200) != "[]" {
		t.Fatal("expected empty workspace")
	}
	call("/app/data", "{}", true, 409)
	project := func(id uuid.UUID, key string) string {
		return `{"Action":"project","Project":"` + id.String() + `","Key":"` + key + `","Name":"Demo","Kind":"general","Version":0}`
	}
	first, second := uuid.New(), uuid.New()
	const edit = boardPath + "/workspace"
	call(edit, project(first, "1"), true, 400)
	call(edit, project(first, "ONE"), true, 204)
	call(edit, project(first, "ONE"), true, 204)
	call(edit, project(second, "TWO"), true, 204)
	call(boardPath, `{"Project":"`+first.String()+`","ID":"`+uuid.NewString()+`","Title":"First task"}`, true, 204)
	check := func(id uuid.UUID) {
		t.Helper()
		got, err := h.defaultProject(ctx)
		must(err)
		if got != id {
			t.Fatalf("default %s want %s", got, id)
		}
	}
	restart("")
	check(first)
	if !strings.Contains(call(boardPath+"/"+first.String(), "", true, 200), "First task") {
		t.Fatal("missing task")
	}
	call(calendar, "", true, 200)
	call(boardPath+"/home/2026-12-01", "", true, 200)
	restart(second.String())
	check(second)
	restart(other.String())
	call(calendar, "", true, 403)
	_, err = pool.Exec(ctx, "UPDATE projects SET archived=true WHERE id=$1", first)
	must(err)
	restart(first.String())
	call(calendar, "", true, 403)
	restart("")
	check(second)
	call(calendar, "", true, 200)
}
