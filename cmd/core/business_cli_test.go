package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Reuse TestBusinessSessionCLI's real TLS Hub, issued credentials and isolated
// DPAPI profile. Older builds still exercise the session journey. Set
// WUMODE_TEST_BUSINESS_PARITY=1 to require this additional journey as well.
func testBusinessCLI(t *testing.T, run func(uuid.UUID, bool, string, ...string) []byte, server *httptest.Server, browser string, project, ticket, chat, other uuid.UUID, guide []byte) func() {
	t.Helper()
	if !bytes.Contains(guide, []byte("business <operation>")) {
		if os.Getenv("WUMODE_TEST_BUSINESS_PARITY") == "1" {
			t.Fatal("expected a CLI with bundled business guidance")
		}
		t.Log("legacy CLI guide detected, skipping business operation checks")
		return func() {}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	encode := func(v any) string {
		t.Helper()
		b, err := json.Marshal(v)
		must(err)
		return string(b)
	}
	call := func(id uuid.UUID, op string, request any, code int) json.RawMessage {
		t.Helper()
		in := ""
		if request != nil {
			in = encode(request)
		}
		raw := run(id, code == 200, in, "--project", project.String(), "business", op)
		if code != 200 {
			if !bytes.Contains(raw, []byte("HTTP "+encode(code))) || bytes.Contains(raw, []byte(`"context"`)) {
				t.Fatalf("%s expected HTTP %d without a receipt", op, code)
			}
			return nil
		}
		var result remote.Response
		must(json.Unmarshal(raw, &result))
		if result.Device == uuid.Nil || result.Session == uuid.Nil || len(result.Context) == 0 {
			t.Fatalf("missing CLI identity or context for %s", op)
		}
		return result.Context
	}
	call(chat, "reviews.get", map[string]any{"input": map[string]any{"Ticket": ticket}}, 200)
	var rows []struct {
		ID      uuid.UUID
		Key     string `json:"ticket_key"`
		State   string
		Version int64 `json:"row_version"`
	}
	must(json.Unmarshal(call(chat, "board.stream", nil, 200), &rows))
	found := false
	for _, row := range rows {
		if row.ID == ticket && row.Key != "" && row.State != "" && row.Version > 0 {
			found = true
		}
	}
	if !found {
		t.Fatal("project snapshot missing the fixture ticket or its version")
	}
	var before, after propertyCommand
	must(json.Unmarshal(call(chat, "board.properties", nil, 200), &before))
	save := map[string]any{"request_id": uuid.New(), "input": map[string]any{
		"Version": before.Version, "Data": map[string]any{"Labels": []any{}, "Fields": []propertyField{{Name: "CLI", Kind: "text"}}, "Values": map[string]any{ticket.String(): map[string]string{"CLI": "saved"}}},
	}}
	call(chat, "board.save_properties", save, 200)
	call(chat, "board.save_properties", save, 200)
	call(chat, "board.save_properties", map[string]any{"request_id": uuid.New(), "input": save["input"]}, 409)
	must(json.Unmarshal(call(other, "board.properties", nil, 200), &after))
	if after.Version != before.Version+1 || after.Data == nil || after.Data.Values[ticket]["CLI"] != "saved" {
		t.Fatal("property replay changed version or lost data")
	}
	t.Log("CLI read the project snapshot, saved properties once, rejected a stale update and verified from another chat")

	if os.Getenv("WUMODE_TEST_REVIEW") == "1" {
		// Redacted #138 comparison: premature close, deployment gap, then
		// runtime evidence. No live report text, IDs or provider data.
		id := uuid.New()
		input := map[string]any{"ID": id, "TicketID": ticket, "Title": "Attachment delivery", "RetroKind": "comparison"}
		get := encode(map[string]any{"input": map[string]any{"TicketID": ticket}})
		review := func(ok bool, action, raw string) []byte {
			t.Helper()
			return run(chat, ok, raw, "--project", project.String(), "review", action)
		}
		for version, body := range []string{"Closed early", "Deployment missing", "Runtime checked"} {
			input["Body"], input["Version"] = body, version
			request := encode(map[string]any{"request_id": uuid.New(), "input": input})
			action := "revise"
			if version == 0 {
				action = "create"
			}
			// Discard the receipt and reconcile from a new process.
			review(true, action, request)
			review(true, "get", get)
			response := review(true, action, request)
			var result struct {
				Context struct {
					ID               uuid.UUID
					Revision         int
					History, Records []json.RawMessage
					Report           struct {
						Kind, Body string
						Ticket     uuid.UUID `json:"ticket_id"`
					}
				}
			}
			must(json.Unmarshal(response, &result))
			d := result.Context
			if d.ID != id || d.Revision != version+1 || len(d.History) != version+1 || d.Records == nil || len(d.Records) != 0 || d.Report.Body != body || d.Report.Ticket != ticket || d.Report.Kind != "comparison" {
				t.Fatal("incorrect revision or duplicated write")
			}
			if !bytes.Contains(review(false, action, encode(map[string]any{"request_id": uuid.New(), "input": input})), []byte("409")) {
				t.Fatal("stale revision accepted")
			}
		}
		t.Log("Headless review #138: three revisions, no automatic actions, stale conflict and lost receipt recovery")
	}
	retro, record := uuid.New(), uuid.New()
	call(chat, "workspace.retro", map[string]any{"request_id": uuid.New(), "input": map[string]any{"ID": retro, "Title": "CLI review", "Body": "Source"}}, 200)
	candidate := map[string]any{"ID": record, "Kind": "candidate", "Note": retro.String() + "@1", "Title": "CLI suggestion", "Body": "Proposal"}
	call(chat, "workspace.record", map[string]any{"request_id": uuid.New(), "input": candidate}, 200)
	candidate["Kind"], candidate["Version"] = "approved", 1
	request := map[string]any{"request_id": uuid.New(), "input": candidate}
	type businessDecisionView struct {
		Decision, Project uuid.UUID
		State, Operation  string
		OwnerPath         string `json:"owner_path"`
		Expires           time.Time
		Input             panelCommand
	}
	var decision businessDecisionView
	check := func(state string) {
		t.Helper()
		previous := decision.Decision
		decision = businessDecisionView{}
		must(json.Unmarshal(call(chat, "workspace.record", request, 200), &decision))
		if decision.State != state || decision.Decision == uuid.Nil || previous != uuid.Nil && decision.Decision != previous ||
			decision.Project != project || decision.Operation != "workspace.record" || decision.Input.ID != record || decision.Input.Version != 1 || decision.Expires.IsZero() || decision.OwnerPath != "/owner/#decision="+decision.Decision.String() {
			t.Fatalf("incorrect %s decision binding", state)
		}
	}
	check("pending")
	check("pending")
	resume := map[string]any{"request_id": request["request_id"], "input": candidate, "decision": decision.Decision}
	lookup := func(thread uuid.UUID, state string) {
		t.Helper()
		if !bytes.Contains(guide, []byte("business <operation> --check")) {
			return // Older Client versions retain the existing request flow.
		}
		raw := run(thread, state != "", encode(resume), "--project", project.String(), "business", "workspace.record", "--check")
		if state == "" {
			if bytes.Contains(raw, []byte(`"context"`)) || bytes.Contains(raw, []byte(decision.Decision.String())) {
				t.Fatal("decision leaked across sessions or after revocation")
			}
			return
		}
		var reply remote.Response
		must(json.Unmarshal(raw, &reply))
		var observed businessDecisionView
		must(json.Unmarshal(reply.Context, &observed))
		if observed.Decision != decision.Decision || observed.State != state {
			t.Fatalf("unexpected decision in read-only check, want %s", state)
		}
	}
	lookup(chat, "pending")
	lookup(other, "")
	call(chat, "workspace.record", resume, 403)

	// The test owner uses an independent browser session. The CLI has no
	// owner credential and cannot sign its own request.
	owner := func(body map[string]any, code int, out any) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), "POST", server.URL+"/owner/business-decision", bytes.NewBufferString(encode(body)))
		must(err)
		req.Header.Set("Origin", server.URL)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf(browser))
		req.AddCookie(&http.Cookie{Name: ownerCookie, Value: browser})
		res, err := server.Client().Do(req)
		must(err)
		defer res.Body.Close()
		if res.StatusCode != code {
			t.Fatalf("owner decision returned %d, want %d", res.StatusCode, code)
		}
		if out != nil {
			must(json.NewDecoder(res.Body).Decode(out))
		}
	}
	var preview struct {
		Project uuid.UUID `json:"project_id"`
		Target  struct {
			ID      uuid.UUID
			Version int64
		}
		Approved *bool
	}
	owner(map[string]any{"id": decision.Decision}, 200, &preview)
	if preview.Project != project || preview.Target.ID != record || preview.Target.Version != 1 || preview.Approved != nil {
		t.Fatal("wrong owner preview or premature decision")
	}
	owner(map[string]any{"id": decision.Decision, "approve": true}, 204, nil)
	check("approved")
	lookup(chat, "approved")
	lookup(other, "")
	call(other, "workspace.record", resume, 403)
	call(chat, "workspace.record", resume, 200)
	lookup(chat, "applied")
	call(chat, "workspace.record", resume, 200)
	check("applied")
	var records struct {
		Items []struct {
			ID      uuid.UUID
			Kind    string
			Version int64
		}
	}
	must(json.Unmarshal(call(other, "workspace.records", nil, 200), &records))
	n := 0
	for _, item := range records.Items {
		if item.ID == record && item.Kind == "approved" && item.Version == 2 {
			n++
		}
	}
	if n != 1 {
		t.Fatal("expected exactly one approved version")
	}
	t.Log("CLI could not apply an undecided request or borrow another session's decision. One owner approval yielded exactly one approved version")
	return func() {
		t.Helper()
		if os.Getenv("WUMODE_TEST_REVIEW") == "1" {
			raw := run(chat, false, encode(map[string]any{"input": map[string]any{"TicketID": ticket}}), "--project", project.String(), "review", "get")
			if bytes.Contains(raw, []byte("Attachment delivery")) {
				t.Fatal("revoked review disclosure")
			}
		}
		call(other, "board.stream", nil, 401)
		call(chat, "board.save_properties", save, 401)
		call(chat, "workspace.record", resume, 401)
		lookup(chat, "")
		t.Log("revocation blocked the second chat and both old write receipts")
	}
}
