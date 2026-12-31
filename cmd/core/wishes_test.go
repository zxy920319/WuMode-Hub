package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

type wishFixture struct {
	s               *ownerServer
	owner, p, other uuid.UUID
}

func newWishFixture(t *testing.T) wishFixture {
	pool := migratedTestPool(t)
	q := db.New(pool)
	ws := uuid.New()
	f := wishFixture{&ownerServer{store: db.Owners{Pool: pool, Workspace: ws}}, uuid.New(), uuid.New(), uuid.New()}
	if err := q.CreateWorkspace(t.Context(), ws); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateActor(t.Context(), db.CreateActorParams{WorkspaceID: ws, ID: f.owner, Role: "owner"}); err != nil {
		t.Fatal(err)
	}
	return f
}
func (f wishFixture) projects(t *testing.T) {
	for id, key := range map[uuid.UUID]string{f.p: "ONE", f.other: "TWO"} {
		if _, err := db.New(f.s.store.Pool).CreateProject(t.Context(), db.CreateProjectParams{WorkspaceID: f.s.store.Workspace, ID: id, ProjectKey: key, Name: key, DefaultTicketType: "general"}); err != nil {
			t.Fatal(err)
		}
	}
}
func (f wishFixture) call(t *testing.T, c *wishCommand, status int) string {
	t.Helper()
	raw, _ := json.Marshal(c)
	method := "POST"
	if c == nil {
		method = "GET"
	}
	r := httptest.NewRequestWithContext(t.Context(), method, boardPath+"/workspace/wishes", bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.s.board(w, r, f.owner)
	if w.Code != status || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("status %d expected %d", w.Code, status)
	}
	return w.Body.String()
}
func (f wishFixture) overview(t *testing.T, p uuid.UUID) string {
	t.Helper()
	o, err := f.s.overview(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(o)
	return string(data)
}
func TestWishPrivacy(t *testing.T) {
	f := newWishFixture(t)
	ctx, ws, pool := t.Context(), f.s.store.Workspace, f.s.store.Pool
	c := wishCommand{ID: uuid.New(), Request: uuid.New(), Action: "create", Original: "private health condition"}
	f.call(t, &c, 204)
	f.call(t, &c, 204)
	if strings.Count(f.call(t, nil, 200), c.Original) != 1 {
		t.Fatal("missing or repeated original")
	}
	stranger := f
	stranger.owner = uuid.New()
	if stranger.call(t, nil, 200) != "[]" {
		t.Fatal("private history disclosed")
	}
	retry := c
	retry.Original = "different"
	f.call(t, &retry, 409)
	f.projects(t)
	query, _ := json.Marshal(map[string]string{"query": c.Original})
	req := httptest.NewRequest("POST", boardPath+"/find", bytes.NewReader(query))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.s.board(rec, req, f.owner)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), c.ID.String()) || strings.Contains(rec.Body.String(), c.Original) {
		t.Fatal("wish in shared search", rec.Code)
	}
	if strings.Contains(f.overview(t, f.p), c.Original) {
		t.Fatal("original leaked")
	}
	idea := uuid.New()
	change := wishCommand{ID: c.ID, Request: uuid.New(), Expected: 1, Action: "revise", Goal: &wishGoal{Vision: "private diagnosis", Idea: &idea, AI: "private suggestion"}, Reason: "private change", Affected: "private threshold"}
	f.call(t, &change, 400)
	if _, err := pool.Exec(ctx, `INSERT INTO ideas(workspace_id,id,version,data) VALUES ($1,$2,1,'{"title":"shared idea"}')`, ws, idea); err != nil {
		t.Fatal(err)
	}
	f.call(t, &change, 204)
	if result, err := pool.Exec(ctx, `UPDATE ideas SET version=2,data='{"status":"Archived"}' WHERE workspace_id=$1 AND id=$2 AND version=1 AND data='{"title":"shared idea"}' RETURNING id`, ws, idea); err != nil || result.RowsAffected() != 1 {
		t.Fatal(err)
	}
	share := wishCommand{ID: c.ID, Action: "share", Expected: 1, Request: uuid.New(), Project: &f.p, wishContribution: wishContribution{Summary: "walk daily", Contribution: "record steps", Verification: "diary"}}
	f.call(t, &share, 409)
	share.Expected = 2
	f.call(t, &share, 204)
	out := f.overview(t, f.p)
	if strings.Contains(out, "private") || strings.Contains(out, c.ID.String()) || !strings.Contains(out, share.Summary) || strings.Contains(f.overview(t, f.other), share.Summary) {
		t.Fatal("projection scope")
	}
	history := f.call(t, nil, 200)
	if !strings.Contains(history, c.Original) || !strings.Contains(history, change.Affected) || !strings.Contains(history, idea.String()) || strings.Contains(history, "shared idea") || !strings.Contains(history, `"Revision": 2`) {
		t.Fatal("goal history or reference")
	}
	revoke := wishCommand{ID: c.ID, Action: "revoke", Expected: 3, Request: uuid.New(), Project: &f.p}
	f.call(t, &revoke, 204)
	f.call(t, &share, 204)
	if strings.Contains(f.overview(t, f.p), share.Summary) {
		t.Fatal("revocation replay")
	}
}
