package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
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
	draft = send(p, nil, 200)
	draft.Request = uuid.New()
	draft.Items["boundary"] = draftDecision{"", "unknown", "pending"}
	send(p, &draft, 200)
	call := func(in remote.Request, authorized bool, want int) agentDraft {
		t.Helper()
		rec := httptest.NewRecorder()
		s.remoteDraft(rec, httptest.NewRequest("POST", "/", nil), in, remote.Response{Session: uuid.New()}, func(*db.Queries) error {
			if !authorized {
				return pgx.ErrNoRows
			}
			return nil
		})
		if rec.Code != want || bytes.Contains(rec.Body.Bytes(), []byte("private")) || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal(rec.Code, want)
		}
		var out remote.Response
		var view agentDraft
		if want == 200 && (json.Unmarshal(rec.Body.Bytes(), &out) != nil || json.Unmarshal(out.Context, &view) != nil || view.Project != p) {
			t.Fatal("invalid draft view")
		}
		return view
	}
	read := remote.Request{Kind: "foundation_draft", Project: p}
	call(remote.Request{Kind: "foundation_draft", Project: uuid.New()}, true, 404)
	call(read, false, 403)
	before := call(read, true, 200)
	if len(before.Items) != 0 || len(before.Locked) != 6 || before.Version != 3 {
		t.Fatal(before)
	}
	item := draftDecision{"Laundry only", "manual", "accept"}
	payload := func(k string, v draftDecision) json.RawMessage {
		data, _ := json.Marshal(draftPatch{true, map[string]draftDecision{k: v}})
		return data
	}
	write := remote.Request{Kind: "foundation_patch", Project: p, Version: 3, Key: uuid.New(), Task: payload("boundary", item)}
	call(write, false, 403)
	bad := write
	bad.Task = payload("mission", item)
	call(bad, true, 409)
	bad.Task = payload("other", item)
	call(bad, true, 400)
	bad.Task = payload("boundary", draftDecision{"guess", "suggestion", "accept"})
	call(bad, true, 400)
	bad.Task = json.RawMessage(`{"confirmed":false}`)
	call(bad, true, 400)
	for _, op := range []remote.Request{write, write, read} {
		v := call(op, true, 200)
		if len(v.Items) != 1 || v.Items["boundary"] != item || v.Version != 4 || v.Request == nil || *v.Request != write.Key {
			t.Fatal(v)
		}
	}
	bad = write
	bad.Task = payload("boundary", draftDecision{"changed", "manual", "accept"})
	call(bad, true, 409)
	bad.Key = uuid.New()
	call(bad, true, 409)
	raw, err = q.Foundations(ctx, w, p, uuid.Nil)
	if err != nil || bytes.Contains(raw, []byte("Laundry")) {
		t.Fatal("published draft")
	}
	owner := send(p, nil, 200)
	if owner.Items["boundary"] != item || owner.Items["audience"] != draft.Items["audience"] {
		t.Fatal(owner)
	}
	owner.Request = uuid.New()
	owner.Items["review"] = draftDecision{"private edit", "manual", "defer"}
	send(p, &owner, 200)
	if call(read, true, 200).Items["boundary"] != item {
		t.Fatal("unrelated field lost")
	}
	write.Version = 5
	call(write, true, 409)
	owner.Version = 5
	owner.Request = uuid.New()
	owner.Items["boundary"] = draftDecision{"private edit", "manual", "accept"}
	send(p, &owner, 200)
	if v := call(read, true, 200); v.Version != 6 || len(v.Items) != 0 || v.Request != nil {
		t.Fatal(v)
	}
	write.Version = 6
	write.Key = uuid.New()
	call(write, true, 409)
}
