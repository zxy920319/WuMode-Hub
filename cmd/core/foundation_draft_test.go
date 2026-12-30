package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

func TestFoundationDraft(t *testing.T) {
	pool := migratedTestPool(t)
	ctx := t.Context()
	w, p := uuid.New(), uuid.New()
	s := ownerServer{store: db.Owners{Workspace: w, Pool: pool}}
	q := db.New(pool)
	if err := q.CreateWorkspace(ctx, w); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: "DEMO", Name: "Demo", DefaultTicketType: "general"}); err != nil {
		t.Fatal(err)
	}
	send := func(project uuid.UUID, d *foundationDraft, want int) foundationDraft {
		t.Helper()
		method := "GET"
		var buf bytes.Buffer
		if d != nil {
			method = "POST"
			json.NewEncoder(&buf).Encode(d)
		}
		r := httptest.NewRequest(method, foundationPath+project.String(), &buf)
		r.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.workspacePanel(rec, r, uuid.New())
		if rec.Code != want || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("got %d want %d", rec.Code, want)
		}
		var result foundationDraft
		if want == 200 && json.Unmarshal(rec.Body.Bytes(), &result) != nil {
			t.Fatal("draft")
		}
		return result
	}
	send(uuid.New(), nil, 404)
	draft := send(p, nil, 200)
	draft.Request = uuid.New()
	send(p, &draft, 400)
	for _, key := range []string{"mission", "audience", "outcome", "tradeoff", "boundary", "verification", "review"} {
		draft.Items[key] = draftDecision{"private " + key, "manual", "defer"}
	}
	saved := send(p, &draft, 200)
	if replay := send(p, &draft, 200); saved.Version != 1 || replay.Version != 1 || replay.Request != draft.Request {
		t.Fatal("lost save receipt")
	}
	draft.Items["mission"] = draftDecision{"new", "manual", "accept"}
	send(p, &draft, 409)
	draft.Request = uuid.New()
	send(p, &draft, 409)
	draft.Version = 1
	send(p, &draft, 200)
	if got := send(p, nil, 200); got.Version != 2 || got.Items["mission"].Text != "new" || got.Items["audience"].State != "defer" {
		t.Fatal(got)
	}
	raw, err := q.Foundations(ctx, w, p, uuid.Nil)
	if err != nil || bytes.Contains(raw, []byte("private")) || !bytes.Contains(raw, []byte("unconfigured")) {
		t.Fatal("draft entered published context", err)
	}
}
