package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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
	run := func(key uuid.UUID, op string, input any, want int) json.RawMessage {
		t.Helper()

		value, err := json.Marshal(input)
		must(err)
		task, err := json.Marshal(businessTask{Operation: op, Input: value})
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
	run(uuid.Nil, "reviews.get", map[string]any{"Ticket": link}, 200)
	run(uuid.Nil, "reviews.get", map[string]any{"Ticket": uuid.New()}, 404)
	run(uuid.Nil, "board.launch", map[string]any{"Ticket": link, "Session": uuid.New()}, 403)
	if !bytes.Contains(run(uuid.Nil, "board.launch", map[string]any{"Ticket": link, "Session": chat.Session}, 200), []byte("wumode-core://ticket/")) {
		t.Fatal("missing launch grant")
	}
	_, linkErr = h.store.Pool.Exec(ctx, "UPDATE ticket_work SET session_id=NULL WHERE id=$1", link)
	must(linkErr)
	empty := map[string]any{}
	read := func(op string) json.RawMessage { t.Helper(); return run(uuid.Nil, op, empty, 200) }
	for _, op := range strings.Fields("home.health pending.list board.properties board.stream workspace.project_get workspace.changes workspace.records workspace.timeline workspace.archives workspace.retro_list reviews.list assistant.list assistant.presence assistant.project-summary assistant.projectHealth.record") {
		if !json.Valid(read(op)) {
			t.Fatal(op)
		}
	}
	run(uuid.Nil, "calendar.personal.agenda", map[string]any{"from": "2090-02-01", "days": 7}, 200)
	run(uuid.Nil, "board.stream", map[string]any{"After": 9}, 400)
	run(uuid.Nil, "assistant.pair", empty, 400)
	run(uuid.Nil, "board.properties", map[string]any{"Project": uuid.New()}, 400)
	data := map[string]any{"Data": map[string]any{"Labels": []any{}, "Fields": []any{}, "Values": empty}}
	key := uuid.New()
	run(key, "board.save_properties", data, 200)
	run(key, "board.save_properties", data, 200)
	run(uuid.New(), "board.save_properties", data, 409)
	if !bytes.Contains(read("board.properties"), []byte(`"Version":1`)) {
		t.Fatal("replayed change")
	}
	retro := panelCommand{ID: uuid.New(), Title: "Investigate", Body: "Test sources"}
	run(uuid.New(), "workspace.retro", retro, 200)
	if !bytes.Contains(read("workspace.retro_list"), []byte("Investigate")) {
		t.Fatal("retro")
	}
	// The board supports a general project report before linking it to a ticket.
	get := func(input any, code int) []byte {
		return run(uuid.Nil, "workspace.retro_get", input, code)
	}
	get(empty, 400)
	get(map[string]any{"ID": retro.ID, "TicketID": link}, 400)
	get(map[string]any{"ID": uuid.New()}, 404)
	if !bytes.Contains(get(map[string]any{"ID": retro.ID}, 200), []byte("Investigate")) {
		t.Fatal("project report")
	}
	rev := retro
	rev.Version, rev.TicketID, rev.RetroKind = 1, link, "comparison"
	replay := uuid.New()
	run(replay, "workspace.retro", rev, 200)
	run(replay, "workspace.retro", rev, 200)
	run(uuid.New(), "workspace.retro", rev, 409)
	run(uuid.New(), "workspace.retro", retro, 409)
	rev.Version = 2
	run(uuid.New(), "workspace.retro", rev, 200)
	ticketReport := get(map[string]any{"TicketID": link}, 200)
	if !bytes.Contains(ticketReport, []byte("comparison")) || bytes.Contains(ticketReport, []byte("checkout")) {
		t.Fatal("lost association")
	}
	c := panelCommand{ID: uuid.New(), Kind: "candidate", Note: retro.ID.String() + "@1", Title: "Review candidate", Body: "original"}
	run(uuid.New(), "workspace.record", c, 200)
	c.Kind = "approved"
	c.Version = 1
	k := uuid.New()
	for _, field := range []string{"check_decision", "decision"} {
		body, err := json.Marshal(map[string]any{"operation": "workspace.record", "input": c, field: uuid.New()})
		must(err)
		call(route, fresh.Hub[p], remote.Request{Kind: "business", Project: p, Native: native, Task: body, Key: k}, nil, 400)
	}
	altered := c
	altered.Title = "another target"
	run(uuid.New(), "workspace.record", altered, 400)
	for range 2 {
		var got struct {
			OK bool
			ID uuid.UUID
		}
		must(json.Unmarshal(run(k, "workspace.record", c, 200), &got))
		if !got.OK || got.ID != c.ID {
			t.Fatal("missing direct receipt")
		}
	}
	run(uuid.New(), "workspace.record", c, 409)
	if !bytes.Contains(get(map[string]any{"ID": retro.ID, "Revision": 1}, 200), []byte("approved")) ||
		bytes.Contains(get(map[string]any{"ID": retro.ID}, 200), []byte("approved")) {
		t.Fatal("decision must follow original revision")
	}
	// Compare only specific revisions, without disclosing any source text.
	var refs []correctionRef
	for _, once := range []bool{false, true, false} {
		note := correctionNote{Key: "verify-before-use", Scope: "project", Kind: "deterministic", Context: "PRIVATE", Evidence: "case", Expected: "fewer errors", Counterexample: "override", Once: once}
		raw, err := json.Marshal(note)
		must(err)
		report := panelCommand{ID: uuid.New(), Title: "Private example", Body: "wumode-correction/v1\n" + string(raw)}
		run(uuid.New(), "workspace.retro", report, 200)
		refs = append(refs, correctionRef{report.ID, 1})
	}
	compare := func(refs []correctionRef, code int) []byte { return get(map[string]any{"Corrections": refs}, code) }
	if !bytes.Contains(compare(refs[:1], 200), []byte("observe")) {
		t.Fatal("one example must not make a rule")
	}
	redacted := compare(refs, 200)
	if bytes.Contains(redacted, []byte("PRIVATE")) || bytes.Contains(redacted, []byte("verify-before-use")) || !bytes.Contains(redacted, []byte("review_merge")) || !bytes.Contains(redacted, []byte("one_case_only")) {
		t.Fatal("correction grouping", string(redacted))
	}
	compare([]correctionRef{refs[0], refs[0]}, 400)
	compare([]correctionRef{{retro.ID, 1}}, 409)
	compare([]correctionRef{{uuid.New(), 1}}, 404)
	follow := panelCommand{ID: uuid.New(), Kind: "candidate", Note: refs[0].ID.String() + "@1", Title: "Test a guard", Body: "synthetic check", AppliesTo: "project"}
	followKey := uuid.New()
	run(followKey, "workspace.record", follow, 200)
	run(followKey, "workspace.record", follow, 200)
	run(uuid.New(), "workspace.record", follow, 409)
	independent := uuid.New()
	must(db.New(h.store.Pool).RegisterTicket(ctx, db.RegisterTicketParams{WorkspaceID: ws, ProjectID: p, ID: independent}))
	for _, kind := range []string{"approved", "action", "implemented", "unknown", "effective", "unchanged", "regressed"} {
		follow.Version++
		follow.Kind = kind
		switch kind {
		case "approved":
			follow.TargetKind = "Skill"
			follow.TargetRef = "test"
		case "action":
			follow.Note = link.String()
		case "implemented":
			follow.Note = "revision-1"
		default:
			follow.Note = independent.String()
		}
		run(uuid.New(), "workspace.record", follow, 200)
		result := compare(refs, 200)
		if !bytes.Contains(result, []byte(kind)) || bytes.Contains(result, []byte("synthetic check")) {
			t.Fatal("missing record state", kind, string(result))
		}
	}
	if !bytes.Contains(compare(refs, 200), []byte("review_revision_or_retirement")) {
		t.Fatal("regression")
	}
	if !bytes.Contains(read("workspace.records"), []byte("approved")) {
		t.Fatal("missing decision")
	}
	secret := strings.Repeat("a", 64)
	digest := sha256.Sum256([]byte(secret))
	bind := map[string]any{"registration": fresh.Device, "workspace": ws, "fingerprint": hex.EncodeToString(digest[:])}
	key = uuid.New()
	first := run(key, "deck.receiver", bind, 200)
	if !bytes.Equal(first, run(key, "deck.receiver", bind, 200)) || !bytes.Contains(first, []byte(fresh.Device.String())) {
		t.Fatal("lost receiver receipt")
	}
	bind["registration"] = legacy.Device
	run(uuid.New(), "deck.receiver", bind, 403)
	in := assistantInput{ProjectID: p, DeviceID: fresh.Device, InstanceID: uuid.New(), Provider: "local", Version: 1, Ready: true, Model: "test", Capabilities: []string{"ticket.review"}}
	receive := func(op string, want int) {
		t.Helper()
		in.RequestID = uuid.New()
		var reply struct {
			LeaseID    uuid.UUID
			Generation int64
		}
		if want != 200 {
			call("/assistant/v1/"+op, secret, in, nil, want)
			return
		}
		call("/assistant/v1/"+op, secret, in, &reply, want)
		in.LeaseID, in.Generation = reply.LeaseID, reply.Generation
	}
	receive("reconcile", 200)
	receive("register", 200)
	receive("renew", 200)
	if !bytes.Contains(read("assistant.list"), []byte(fresh.Device.String())) {
		t.Fatal("online receiver missing")
	}
	var projects []uuid.UUID
	in.RequestID = uuid.New()
	call("/assistant/v1/projects", secret, in, &projects, 200)
	if len(projects) < 2 {
		t.Fatal("missing other authorized projects")
	}
	bind["registration"] = fresh.Device
	other := sha256.Sum256([]byte(strings.Repeat("b", 64)))
	bind["fingerprint"] = hex.EncodeToString(other[:])
	run(uuid.New(), "deck.receiver", bind, 409)
	if _, err := h.store.Pool.Exec(ctx, "UPDATE assistant_devices SET expires_at=now()-interval '1 day' WHERE device_id=$1", fresh.Device); err != nil {
		t.Fatal(err)
	}
	in.InstanceID = uuid.New()
	receive("renew", 409)
	run(uuid.New(), "deck.receiver", bind, 200)
	receive("reconcile", 403)
	secret = strings.Repeat("b", 64)
	receive("reconcile", 200)
	receive("register", 200)
	for _, child := range projects {
		if child == p {
			continue
		}
		root := in
		in.ProjectID = child
		receive("reconcile", 200)
		receive("register", 200)
		in = root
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
	return func(_ db.DeviceBundle) {
		receive("renew", 403)
		for name, rule := range businessRules {
			req.Task, _ = json.Marshal(businessTask{Operation: name})
			req.Key = uuid.Nil
			if rule.write {
				req.Key = uuid.New()
			}
			call(route, fresh.Hub[p], req, nil, 401)
		}
		run(k, "workspace.record", c, 401)
	}
}

func TestBusinessAmbiguousInputs(t *testing.T) {
	for _, raw := range []string{`{"kind":"candidate","Kind":"approved"}`, `{"input":[{"ID":1,"id":2}]}`, `{"input":{"title":"a","title":"b"}}`, `{"kind":1,"Kind":2}`} {
		if uniqueBusinessJSON([]byte(raw)) {
			t.Fatal("accepted ambiguous command", raw)
		}
	}
}
