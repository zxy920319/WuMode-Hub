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

func testWorkspaceBusiness(t *testing.T, h *ownerServer, call func(string, string, any, any, ...int), fresh, legacy db.DeviceBundle, p uuid.UUID, native string) func(db.DeviceBundle) {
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
	// Old clients can still submit a report without a type or original ticket.
	get := func(input any, code int) []byte {
		return run(uuid.Nil, "workspace.retro_get", input, uuid.Nil, code)
	}
	get(empty, 400)
	get(map[string]any{"ID": retro.ID, "TicketID": link}, 400)
	get(map[string]any{"ID": uuid.New()}, 404)
	if !bytes.Contains(get(map[string]any{"ID": retro.ID}, 200), []byte("Investigate")) {
		t.Fatal("old report")
	}
	rev := retro
	rev.Version, rev.TicketID, rev.RetroKind = 1, link, "comparison"
	replay := uuid.New()
	run(replay, "workspace.retro", rev, uuid.Nil, 200)
	run(replay, "workspace.retro", rev, uuid.Nil, 200)
	run(uuid.New(), "workspace.retro", rev, uuid.Nil, 409)
	run(uuid.New(), "workspace.retro", retro, uuid.Nil, 409)
	rev.Version, rev.TicketID, rev.RetroKind = 2, uuid.Nil, ""
	run(uuid.New(), "workspace.retro", rev, uuid.Nil, 200)
	ticketReport := get(map[string]any{"TicketID": link}, 200)
	if !bytes.Contains(ticketReport, []byte("comparison")) || bytes.Contains(ticketReport, []byte("checkout")) {
		t.Fatal("lost association")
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
	lookup := func(key, id, project uuid.UUID, session string, input any, want int, state string) {
		t.Helper()
		body, err := json.Marshal(map[string]any{"operation": "workspace.record", "input": input, "check_decision": id})
		must(err)
		req := remote.Request{Kind: "business", Project: project, Native: session, Task: body, Key: key}
		var reply remote.Response
		if want != 200 {
			call(route, fresh.Hub[project], req, nil, want)
			return
		}
		call(route, fresh.Hub[project], req, &reply, want)
		var got struct {
			Decision uuid.UUID
			State    string
		}
		must(json.Unmarshal(reply.Context, &got))
		if got.Decision != id || got.State != state {
			t.Fatalf("check returned %s, expected %s", got.State, state)
		}
	}
	k := uuid.New()
	denied := ask(k)
	approved(denied, false)
	lookup(k, denied, p, native, c, 200, "cancelled")
	run(k, "workspace.record", c, denied, 403)
	k = uuid.New()
	expired := ask(k)
	_, err := h.store.Pool.Exec(t.Context(), "UPDATE business_decisions SET expires=now()-interval '1 minute' WHERE id=$1", expired)
	must(err)
	call(owner, "", map[string]any{"id": expired, "approve": true}, nil, 409)
	lookup(k, expired, p, native, c, 200, "expired")
	run(k, "workspace.record", c, expired, 403)
	staleKey := uuid.New()
	stale := ask(staleKey)
	approved(stale, true)
	k = uuid.New()
	id := ask(k)
	lookup(k, id, p, native, c, 200, "pending")
	lookup(k, id, p, uuid.NewString(), c, 403, "")
	lookup(uuid.New(), id, p, native, c, 403, "")
	lookup(k, uuid.New(), p, native, c, 403, "")
	lookup(k, uuid.Nil, p, native, c, 400, "")
	for other := range fresh.Hub {
		if other != p {
			lookup(k, id, other, native, c, 403, "")
			break
		}
	}
	var count int
	must(h.store.Pool.QueryRow(t.Context(), "SELECT count(*) FROM business_decisions WHERE request_key=$1", k).Scan(&count))
	if count != 1 {
		t.Fatal("lookup created an extra confirmation")
	}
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
	both, err := json.Marshal(map[string]any{"operation": "workspace.record", "input": c, "check_decision": id, "decision": id})
	must(err)
	call(route, fresh.Hub[p], remote.Request{Kind: "business", Project: p, Native: native, Task: both, Key: k}, nil, 400)
	lookup(k, id, p, native, c, 200, "approved")
	call(owner, "", map[string]any{"id": id, "approve": true}, nil, 409)
	call(owner, "", map[string]any{"id": id}, &shown, 200)
	if shown.Applied {
		t.Fatal("approval alone is not execution")
	}
	altered := c
	altered.Title = "another target"
	lookup(k, id, p, native, altered, 403, "")
	run(k, "workspace.record", altered, id, 403)
	run(k, "workspace.record", c, id, 200)
	lookup(k, id, p, native, c, 200, "applied")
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
	if !bytes.Contains(get(map[string]any{"ID": retro.ID, "Revision": 1}, 200), []byte("approved")) ||
		bytes.Contains(get(map[string]any{"ID": retro.ID}, 200), []byte("approved")) {
		t.Fatal("decision must follow original revision")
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
	return func(replacement db.DeviceBundle) {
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
		lookup(k, id, p, native, c, 401, "")
		// Even a freshly authorized registration using the same native chat
		// cannot inspect or replay a receipt from the original registration.
		for _, field := range []string{"check_decision", "decision"} {
			body, err := json.Marshal(map[string]any{"operation": "workspace.record", "input": c, field: id})
			must(err)
			call(route, replacement.Hub[p], remote.Request{Kind: "business", Project: p, Native: native, Task: body, Key: k}, nil, 403)
		}
	}
}

func TestBusinessAmbiguousInputs(t *testing.T) {
	for _, raw := range []string{`{"kind":"candidate","Kind":"approved"}`, `{"input":[{"ID":1,"id":2}]}`, `{"input":{"title":"a","title":"b"}}`, `{"kind":1,"Kind":2}`} {
		if uniqueBusinessJSON([]byte(raw)) {
			t.Fatal("accepted ambiguous command", raw)
		}
	}
}
