package main

import (
	"bytes"
	"encoding/json"
	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"strings"
	"testing"
)

func testWorkspaceBusiness(t *testing.T, h *ownerServer, call func(string, string, any, any, ...int), fresh, legacy db.DeviceBundle, p uuid.UUID, native string) func() {
	t.Helper()
	const route = remote.Prefix + "manage"
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	run := func(key uuid.UUID, op string, input any, decision uuid.UUID, want int) json.RawMessage {
		t.Helper()

		value, err := json.Marshal(input)
		must(err)
		task, err := json.Marshal(businessTask{Operation: op, Input: value, Decision: decision})
		must(err)
		req := remote.Request{Kind: "business", Project: p, Native: native, Task: task, Key: key}
		if want != 200 {
			call(route, fresh.Hub[p], req, nil, want)
			return nil
		}
		var result remote.Response
		call(route, fresh.Hub[p], req, &result, want)
		if result.Device != fresh.Device || result.Session == uuid.Nil {
			t.Fatal("lost agent identity")
		}
		return result.Context
	}
	testBusinessAssistant(t, h, call, fresh, p, native)
	testBusinessProject(t, h, call, fresh, p, native)
	var chat remote.Response
	call(remote.Prefix+"status", fresh.Hub[p], remote.Request{Project: p, Native: uuid.NewString()}, &chat, 200)
	link := uuid.New()
	ws, ctx := h.store.Workspace, t.Context()
	must(db.New(h.store.Pool).RegisterTicket(ctx, db.RegisterTicketParams{WorkspaceID: ws, ProjectID: p, ID: link}))
	_, linkErr := h.store.Pool.Exec(ctx, "UPDATE ticket_work SET session_id=$1 WHERE id=$2", chat.Session, link)
	must(linkErr)
	run(uuid.Nil, "reviews.get", map[string]any{"Ticket": link}, uuid.Nil, 200)
	run(uuid.Nil, "reviews.get", map[string]any{"Ticket": uuid.New()}, uuid.Nil, 404)
	run(uuid.Nil, "board.launch", map[string]any{"Ticket": link, "Session": uuid.New()}, uuid.Nil, 403)
	if !bytes.Contains(run(uuid.Nil, "board.launch", map[string]any{"Ticket": link, "Session": chat.Session}, uuid.Nil, 200), []byte("witchup-core://ticket/")) {
		t.Fatal("missing launch grant")
	}
	_, linkErr = h.store.Pool.Exec(ctx, "UPDATE ticket_work SET session_id=NULL WHERE id=$1", link)
	must(linkErr)
	empty := map[string]any{}
	read := func(op string) json.RawMessage { t.Helper(); return run(uuid.Nil, op, empty, uuid.Nil, 200) }
	for _, op := range strings.Fields("home.health pending.list board.properties board.stream workspace.project_get workspace.changes workspace.records workspace.timeline workspace.archives workspace.retro_list reviews.list assistant.list assistant.presence assistant.project-summary assistant.projectHealth.record") {
		if !json.Valid(read(op)) {
			t.Fatal(op)
		}
	}
	run(uuid.Nil, "calendar.personal.agenda", map[string]any{"from": "2090-02-01", "days": 7}, uuid.Nil, 200)
	run(uuid.Nil, "board.stream", map[string]any{"After": 9}, uuid.Nil, 400)
	run(uuid.Nil, "assistant.pair", empty, uuid.Nil, 400)
	run(uuid.Nil, "board.properties", map[string]any{"Project": uuid.New()}, uuid.Nil, 400)
	data := map[string]any{"Data": map[string]any{"Labels": []any{}, "Fields": []any{}, "Values": empty}}
	key := uuid.New()
	run(key, "board.save_properties", data, uuid.Nil, 200)
	run(key, "board.save_properties", data, uuid.Nil, 200)
	run(uuid.New(), "board.save_properties", data, uuid.Nil, 409)
	if !bytes.Contains(read("board.properties"), []byte(`"Version":1`)) {
		t.Fatal("replayed change")
	}
	retro := panelCommand{ID: uuid.New(), Title: "Investigate", Body: "Test sources"}
	run(uuid.New(), "workspace.retro", retro, uuid.Nil, 200)
	if !bytes.Contains(read("workspace.retro_list"), []byte("Investigate")) {
		t.Fatal("retro")
	}
	c := panelCommand{ID: uuid.New(), Kind: "candidate", Note: retro.ID.String() + "@1", Title: "Review candidate", Body: "original"}
	run(uuid.New(), "workspace.record", c, uuid.Nil, 200)
	c.Kind = "approved"
	c.Version = 1
	const owner = "/owner/business-decision"
	ask := func(k uuid.UUID) uuid.UUID {
		t.Helper()
		var d struct {
			Decision uuid.UUID
			State    string
		}
		must(json.Unmarshal(run(k, "workspace.record", c, uuid.Nil, 200), &d))
		if d.Decision == uuid.Nil || d.State != "pending" {
			t.Fatal("no decision")
		}
		call(owner, fresh.Hub[p], map[string]any{"id": d.Decision, "approve": true}, nil, 401)
		call(owner, fresh.Hub[p], map[string]any{"id": d.Decision}, nil, 401)
		return d.Decision
	}
	approved := func(id uuid.UUID, ok bool) {
		t.Helper()
		call(owner, "", map[string]any{"id": id, "approve": ok}, nil, 204)
	}
	k := uuid.New()
	denied := ask(k)
	approved(denied, false)
	run(k, "workspace.record", c, denied, 403)
	k = uuid.New()
	expired := ask(k)
	_, err := h.store.Pool.Exec(t.Context(), "UPDATE business_decisions SET expires=now()-interval '1 minute' WHERE id=$1", expired)
	must(err)
	call(owner, "", map[string]any{"id": expired, "approve": true}, nil, 409)
	run(k, "workspace.record", c, expired, 403)
	staleKey := uuid.New()
	stale := ask(staleKey)
	approved(stale, true)
	k = uuid.New()
	id := ask(k)
	if id != ask(k) {
		t.Fatal("duplicate decision")
	}
	run(k, "workspace.record", c, uuid.New(), 403)
	var shown struct {
		RequestID       uuid.UUID `json:"request_id"`
		Active, Applied bool
		ServerTime      string `json:"server_time"`
		Target          struct {
			Title   string
			Version int
		}
	}
	call(owner, "", map[string]any{"id": id}, &shown, 200)
	if shown.Target.Title != c.Title || shown.Target.Version != 1 || shown.RequestID != k || !shown.Active || shown.Applied || shown.ServerTime == "" {
		t.Fatal("unverified decision target")
	}
	approved(id, true)
	call(owner, "", map[string]any{"id": id, "approve": true}, nil, 409)
	call(owner, "", map[string]any{"id": id}, &shown, 200)
	if shown.Applied {
		t.Fatal("approval alone is not execution")
	}
	altered := c
	altered.Title = "another target"
	run(k, "workspace.record", altered, id, 403)
	run(k, "workspace.record", c, id, 200)
	run(k, "workspace.record", c, id, 200)
	call(owner, "", map[string]any{"id": id}, &shown, 200)
	if !shown.Applied {
		t.Fatal("missing execution receipt")
	}
	// A second approval for the previous version must not apply after the
	// first request changed the target, or acquire a false execution receipt.
	run(staleKey, "workspace.record", c, stale, 409)
	call(owner, "", map[string]any{"id": stale}, &shown, 200)
	if shown.Applied {
		t.Fatal("stale target marked as applied")
	}
	if !bytes.Contains(read("workspace.records"), []byte("approved")) {
		t.Fatal("missing decision")
	}
	req := remote.Request{Kind: "business", Project: p, Native: native, Task: json.RawMessage(`{"operation":"workspace.records"}`)}
	for name, rule := range businessRules {
		task, _ := json.Marshal(businessTask{Operation: name})
		req.Task = task
		req.Key = uuid.Nil
		if rule.write {
			req.Key = uuid.New()
		}
		call(route, legacy.Hub[p], req, nil, 403)
	}
	return func() {
		call(owner, "", map[string]any{"id": id}, &shown, 200)
		if shown.Active || !shown.Applied {
			t.Fatal("revocation must disable access and preserve completed results")
		}
		for name, rule := range businessRules {
			req.Task, _ = json.Marshal(businessTask{Operation: name})
			req.Key = uuid.Nil
			if rule.write {
				req.Key = uuid.New()
			}
			call(route, fresh.Hub[p], req, nil, 401)
		}
		run(k, "workspace.record", c, id, 401)
	}
}

func TestBusinessAmbiguousInputs(t *testing.T) {
	for _, raw := range []string{`{"kind":"candidate","Kind":"approved"}`, `{"input":[{"ID":1,"id":2}]}`, `{"input":{"title":"a","title":"b"}}`, `{"kind":1,"Kind":2}`} {
		if uniqueBusinessJSON([]byte(raw)) {
			t.Fatal("accepted ambiguous command", raw)
		}
	}
}
