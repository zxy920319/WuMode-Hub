package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	cp "github.com/zxy920319/WuMode-Hub/internal/core/contextpack"
)

func testLinkedPreview(t *testing.T, h *ownerServer, p, id, sid uuid.UUID, f cp.Facts) {
	t.Helper()
	req := previewRequest{Project: p, Ticket: id}
	for _, selected := range []*uuid.UUID{nil, &sid} {
		req.Session = selected
		view, err := h.readPreview(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		if (selected == nil && view.Availability != "multiple") || (selected != nil && (view.Availability == "multiple" || view.Availability == "none")) {
			t.Fatal("wrong session selection")
		}
		body, _ := json.Marshal(view)
		if view.Preview.Basis.FactsRevision != f.Revision || !bytes.Contains(body, []byte(f.Execution)) || bytes.Contains(body, []byte("late former report")) || bytes.Contains(body, []byte(sid.String())) {
			t.Fatal("invalid current facts or session details disclosed")
		}
	}
}

func testOwnerPreview(t *testing.T, h *ownerServer, p, ticket uuid.UUID, cookie string, f cp.Facts) {
	old := h.app
	defer func() { h.app = old }()
	h.app = &installedCalendar{project: p}
	request := func(token, key, body string, want int) ownerPreview {
		t.Helper()
		r := httptest.NewRequest("POST", boardPath+"/context-preview", strings.NewReader(body))
		r.TLS = &tls.ConnectionState{}
		r.Host = "core.test"
		r.Header.Set("Origin", "https://core.test")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", key)
		if token != "" {
			r.AddCookie(&http.Cookie{Name: ownerCookie, Value: token})
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, r)
		if rr.Code != want || bytes.Contains(rr.Body.Bytes(), []byte("private-needle")) {
			t.Fatalf("status %d, want %d, or unauthorized content", rr.Code, want)
		}
		var out ownerPreview
		if want == 200 {
			if rr.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(rr.Body.Bytes(), &out) != nil {
				t.Fatal("cacheable or invalid preview")
			}
		} else if bytes.Contains(rr.Body.Bytes(), []byte("payload")) {
			t.Fatal("denied content")
		}
		return out
	}
	prefix := fmt.Sprintf(`{"Project":"%s","Ticket":"%s"`, p, ticket)
	call := func(s string, n int) ownerPreview { t.Helper(); return request(cookie, csrf(cookie), s+"}", n) }
	request("", "", prefix+"}", 401)
	request(cookie, "bad", prefix+"}", 403)
	call(prefix+`,"Mode":"full"`, 400)
	call(prefix+`,"Session":"`+uuid.NewString()+`"`, 404)
	call(prefix+`,"Ticket":"`+uuid.NewString()+`"`, 400)
	call(prefix+`,"BudgetUnits":512`, 422)
	call(strings.Replace(prefix, p.String(), uuid.NewString(), 1), 404)
	call(prefix+`,"Purpose":"deliver"`, 400)
	out := call(prefix, 200)
	if !reflect.DeepEqual(out.Unknown, []string{"merge", "delivery", "deployment", "checks", "runtime"}) {
		t.Fatal("unobserved dimensions not distinguished")
	}
	if out.Preview.Basis.FactsRevision != f.Revision || out.Availability != "none" || out.Preview.Status != "partial" || out.Generated == "" || out.Pointer.Mode != "pointer" || out.Pointer.Basis.TicketID != "OLD-001" {
		t.Fatal("preview not bound to ticket")
	}
	if again := call(prefix, 200); again.Preview.ContentID != out.Preview.ContentID {
		t.Fatal("unstable preview")
	}
	decode := func(data any) []cp.Block {
		b, _ := json.Marshal(data)
		var blocks []cp.Block
		if json.Unmarshal(b, &blocks) != nil {
			t.Fatal("invalid payload")
		}
		return blocks
	}
	ptr := decode(out.Pointer.Payload)
	if len(ptr) != 1 || ptr[0].Text != p.String()+" · OLD-001 · handoff · 请按自身权限读取当前 context。" {
		t.Fatal("pointer exceeded scope")
	}
	// Apply the shared CLI projector to the independently read, read-only
	// remote response. Compare the entire common subset, including citations.
	input := cp.Input{Basis: cp.Basis{ProjectID: p.String(), TicketID: ticket.String(), RowVersion: f.RowVersion, State: f.State, SnapshotID: f.SnapshotID}}
	if err := cp.ApplyFacts(&input, f); err != nil {
		t.Fatal(err)
	}
	expected := map[string]cp.Block{}
	for _, b := range input.Blocks {
		expected[b.ID] = b
	}
	for _, b := range decode(out.Preview.Payload) {
		if strings.HasPrefix(b.ID, "facts/") {
			if !reflect.DeepEqual(expected[b.ID], b) {
				t.Fatalf("different common block %s", b.ID)
			}
			delete(expected, b.ID)
		}
	}
	if len(expected) != 0 {
		t.Fatal("missing common facts")
	}
	// Quick capture without an execution, a formal edit or a snapshot.
	quick := uuid.New()
	pool := h.store.Pool
	run := func(query string) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), query, h.store.Workspace, p, quick); err != nil {
			t.Fatal(err)
		}
	}
	run("INSERT INTO ticket_numbers(workspace_id,project_id,ticket_id,ticket_key) VALUES($1,$2,$3,'OLD-002')")
	run("INSERT INTO ticket_work(workspace_id,project_id,id) VALUES($1,$2,$3)")
	run("INSERT INTO owner_captures(workspace_id,project_id,id,owner_id,title,task_type) SELECT $1,$2,$3,id,'Captured','general' FROM actors WHERE workspace_id=$1 AND role='owner'")
	quickPreview := call(strings.Replace(prefix, ticket.String(), quick.String(), 1), 200)
	var count int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM context_snapshots WHERE ticket_id=$1", quick).Scan(&count); err != nil || count != 0 || !strings.HasPrefix(quickPreview.Preview.Basis.SnapshotID, "preview:") {
		t.Fatal("preview materialized a snapshot")
	}
}
