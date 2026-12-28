package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type mergeFixture struct {
	limited     bool
	before      func()
	rejectChild bool
}

func (f mergeFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	if f.limited {
		h := http.Header{}
		h.Set("X-RateLimit-Remaining", "0")
		h.Set("Retry-After", "37")
		return &http.Response{StatusCode: 403, Header: h, Body: io.NopCloser(strings.NewReader("private provider details"))}, nil
	}
	if f.before != nil {
		f.before()
	}
	var body string
	switch r.URL.Path {
	case "/repos/team/tool", "/repos/team/tool/pulls/31", "/repos/team/tool/git/ref/heads/main":
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			return nil, io.ErrUnexpectedEOF
		}
		switch r.URL.Path {
		case "/repos/team/tool":
			body = `{"id":93,"full_name":"team/tool","default_branch":"main"}`
		case "/repos/team/tool/pulls/31":
			body = `{"number":31,"html_url":"https://github.com/team/tool/pull/31","state":"closed","merged":true,"merged_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","merge_commit_sha":"dddddddddddddddddddddddddddddddddddddddd","base":{"ref":"main","repo":{"id":93,"full_name":"team/tool"}},"head":{"ref":"feature/demo","sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","repo":{"id":93}}}`
		default:
			body = `{"ref":"refs/heads/main","object":{"type":"commit","sha":"dddddddddddddddddddddddddddddddddddddddd"}}`
		}
	case "/repos/team/demo/pulls/7", "/repos/team/demo/pulls/8", "/repos/team/demo/pulls/9", "/repos/team/demo/pulls/10":
		body = `{"number":7,"html_url":"https://github.com/team/demo/pull/7","state":"closed","merged":true,"merged_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","merge_commit_sha":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","base":{"ref":"release","repo":{"id":42,"full_name":"team/demo"}},"head":{"ref":"feature/demo","sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","repo":{"id":42}}}`
		if strings.HasSuffix(r.URL.Path, "/8") {
			body = strings.ReplaceAll(strings.ReplaceAll(body, `"number":7`, `"number":8`), "/pull/7", "/pull/8")
		}
		if strings.HasSuffix(r.URL.Path, "/9") {
			body = strings.NewReplacer(`"number":7`, `"number":9`, "/pull/7", "/pull/9", "feature/demo", "feature/two", strings.Repeat("b", 40), strings.Repeat("d", 40)).Replace(body)
		}
		if strings.HasSuffix(r.URL.Path, "/10") {
			body = strings.NewReplacer(`"number":7`, `"number":10`, "/pull/7", "/pull/10", "feature/demo", "release", "release", "main", strings.Repeat("b", 40), strings.Repeat("f", 40), strings.Repeat("a", 40), strings.Repeat("e", 40)).Replace(body)
		}
	case "/repos/team/demo/git/ref/heads/main":
		body = `{"ref":"refs/heads/main","object":{"type":"commit","sha":"ffffffffffffffffffffffffffffffffffffffff"}}`
	case "/repos/team/demo/git/ref/heads/release":
		body = `{"ref":"refs/heads/release","object":{"type":"commit","sha":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}}`
	default:
		if !strings.HasPrefix(r.URL.Path, "/repos/team/demo/compare/") {
			return nil, io.ErrUnexpectedEOF
		}
		pair := strings.Split(strings.TrimPrefix(r.URL.Path, "/repos/team/demo/compare/"), "...")
		if r.URL.Query().Get("page") != "2" || r.URL.Query().Get("per_page") != "1" {
			return nil, io.ErrUnexpectedEOF
		}
		status := "ahead"
		if f.rejectChild && pair[0] == strings.Repeat("d", 40) {
			status = "diverged"
		}
		body = `{"status":"` + status + `","base_commit":{"sha":"` + pair[0] + `"},"behind_by":0}`
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func planAsPlanner(t *testing.T, send func(string, string, remote.Request, int) remote.Response, token string, id uuid.UUID) {
	t.Helper()
	v := send("manage", token, remote.Request{Kind: "delivery_status"}, 200).Version
	send("manage", token, remote.Request{Kind: "delivery", Version: v, Key: uuid.New(), Task: json.RawMessage(`{"Action":"plan","Reason":"no additional delivery","Tickets":["` + id.String() + `"]}`)}, 200)
}
func testCodeTicket(t *testing.T, ctx context.Context, h *ownerServer, actor, p uuid.UUID, send func(string, string, remote.Request, int) remote.Response, token string, owner uuid.UUID) {
	t.Helper()
	w := h.store.Workspace
	exec := func(sql string, args ...any) {
		if _, err := h.store.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("UPDATE projects SET default_ticket_type='code' WHERE id=$1", p)
	exec("INSERT INTO repository_bindings(workspace_id,project_id,binding_id,revision,github_id,full_name,canonical_branch,merge_method) VALUES($1,$2,$3,1,42,'team/demo','main','merge')", w, p, uuid.New())
	id := uuid.New()
	defer exec("DELETE FROM owner_captures WHERE project_id=$1 AND id=$2", p, id)
	post := func(path string, data any) {
		raw, _ := json.Marshal(data)
		r := httptest.NewRequest("POST", boardPath+path, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		h.board(rr, r, actor)
		if rr.Code != 204 {
			t.Fatalf("board %s %d", path, rr.Code)
		}
	}
	post("", map[string]any{"ID": id, "Project": p, "Title": "Ship code"})
	var kind string
	if err := h.store.Pool.QueryRow(ctx, "SELECT task_type FROM owner_captures WHERE id=$1", id).Scan(&kind); err != nil || kind != "code" {
		t.Fatal(kind, err)
	}
	post("/edit", db.BoardEdit{ID: id, Project: p, Version: 1, Request: uuid.New(), Title: "Ship code", Description: "Verify delivery", Tags: []string{}, Plan: &db.BoardPlan{Type: "code", WorkBranch: "feature/demo", TargetBranch: "main", Prepared: true, Criteria: []string{"Works"}}})
	c := send("context", token, remote.Request{Ticket: id}, 200)
	req := remote.Request{Ticket: id, Snapshot: *c.Snapshot, Version: c.Version, Key: uuid.New()}
	req.Version = send("claim", token, req, 200).Version
	req.Key = uuid.New()
	req.Workspace = json.RawMessage(`{"checkout":"isolated"}`)
	send("start", token, req, 400)
	req.Key = uuid.New()
	req.Workspace = json.RawMessage(`{"checkout":"isolated","github_id":42,"branch":"feature/demo","target_branch":"main","base_commit":"cccccccccccccccccccccccccccccccccccccccc","dirty":false}`)
	run := send("start", token, req, 200)
	req.Execution = *run.Execution
	req.Version = run.Version
	previous := testFactsReports(t, send, token, req)
	sid, _ := registerBoundSession(t, ctx, db.New(h.store.Pool), w, p, "native", "second")
	grants := db.Grants{Owners: h.store, Keys: h.keys}
	grant, other, err := grants.Issue(ctx, owner, db.GrantRequest{Session: sid, Project: p, Scopes: []authority.Scope{authority.Read, authority.ExecutionStart, authority.ExecutionReport, authority.ExecutionComplete, authority.PlanWrite}, Expires: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	req.Recipient = sid
	req.Summary = "transfer work"
	req.Key = uuid.New()
	send("handoff", other, req, 409)
	req.Key = uuid.New()
	req.Version = send("handoff", token, req, 200).Version
	req.Key = uuid.New()
	send("report", token, req, 409)
	planner := token
	token = other
	req.Recipient = uuid.Nil
	req.Execution = uuid.Nil
	req.Key = uuid.New()
	run = send("start", token, req, 200)
	req.Execution = *run.Execution
	req.Version = run.Version
	req.Workspace = nil
	// A07: the new assignment has no report. A late old report and its expansion
	// must not become the new execution's current progress, even for the old reader.
	exec("INSERT INTO remote_progress(workspace_id,project_id,execution_id,request_id,summary) VALUES ($1,$2,$3,$4,'late former report')", w, p, uuid.MustParse(previous.Execution), uuid.New())
	for _, caller := range []string{token, planner} {
		read := remote.Request{Ticket: id, Snapshot: req.Snapshot, Version: req.Version}
		f := readFacts(t, read, send("context-facts", caller, read, 200))
		if f.Execution != req.Execution.String() || f.Progress != nil || f.Revision == previous.Revision {
			t.Fatal("A07: wrong assignment or stale progress after handoff")
		}
		if caller == token {
			testLinkedPreview(t, h, p, id, sid, f)
		}
		read.Kind, read.Object = "report", uuid.MustParse(previous.Progress.ID)
		send("context-facts", caller, read, 409)
	}
	req.Key = uuid.New()
	req.Summary = "switch to feature target"
	req.Target = "release"
	req.Version = send("retarget", token, req, 200).Version
	req.Key = uuid.New()
	req.Target = ""
	send("report", token, req, 409)
	fresh := send("context", token, remote.Request{Ticket: id}, 200)
	if fresh.Execution == nil || *fresh.Execution != req.Execution || !bytes.Contains(fresh.Context, []byte("release")) {
		t.Fatal("retarget")
	}
	req.Snapshot = *fresh.Snapshot
	req.Key = uuid.New()
	send("report", token, req, 409)
	for _, action := range []string{"ack", "block", "resume"} {
		if action == "block" || action == "resume" {
			change := remote.Request{Kind: "task", Object: id, Key: uuid.New(), Version: req.Version, Task: json.RawMessage(`{"Title":"Updated during execution","Description":"Revise while active","Tags":[]}`)}
			saved := send("manage", token, change, 200)
			current := send("context", token, remote.Request{Ticket: id}, 200)
			if current.Execution == nil || *current.Execution != req.Execution || !current.Assigned || current.Version != saved.Version || *current.Snapshot == req.Snapshot {
				t.Fatal("edit changed execution or lost revision")
			}
			req.Version = saved.Version
			req.Key = uuid.New()
			send("report", token, req, 409)
			req.Snapshot = *current.Snapshot
			req.Key = uuid.New()
			req.Version = send("ack", token, req, 200).Version
		}
		req.Key = uuid.New()
		req.Version = send(action, token, req, 200).Version
		if action == "block" {
			read := remote.Request{Ticket: id, Snapshot: req.Snapshot, Version: req.Version}
			blocked := readFacts(t, read, send("context-facts", token, read, 200))
			if blocked.State != "blocked" || blocked.Block == nil || blocked.Block.Summary != req.Summary {
				t.Fatal("current block reason was lost")
			}
			req.Key = uuid.New()
			send("report", token, req, 409)
		}
	}
	req.Key = uuid.New()
	onward := []remote.Hop{{PR: 10, Target: "main", Head: strings.Repeat("e", 40), Result: strings.Repeat("f", 40)}}
	plan := func(ticket uuid.UUID) {
		status := send("manage", planner, remote.Request{Kind: "delivery_status"}, 200)
		send("manage", token, remote.Request{Kind: "delivery", Version: status.Version, Key: uuid.New(), Task: json.RawMessage(`{"Action":"plan","Reason":"no additional delivery","Tickets":["` + ticket.String() + `"]}`)}, 200)
	}
	defer exec("DELETE FROM fulfillment_events WHERE workspace_id=$1 AND project_id=$2", w, p)
	req.Summary = "Code delivery"
	req.Evidence = map[string]string{"AC-1": "verified"}
	send("complete", token, req, 422)
	req.Key = uuid.New()
	plan(id)
	req.Summary = "Production now required. Merge evidence retained. Agent to verify WebDAV return before release."
	send("report", token, req, 200)
	check := remote.Request{Ticket: id, Snapshot: req.Snapshot, Version: req.Version}
	active := readFacts(t, check, send("context-facts", token, check, 200))
	if active.Block != nil || active.Acceptance["AC-1"] != req.Key.String() || !hasFact(active, "criterion", "agent_report", "reported", false) || active.Availability["acceptance"] != "unknown" {
		t.Fatal("resumed execution retained a block or misrepresented a partial check")
	}
	review := send("context", token, remote.Request{Ticket: id}, 200)
	if review.LatestProgress != req.Summary || review.Snapshot == nil || *review.Snapshot != req.Snapshot {
		t.Fatal("progress missing or changed requirements")
	}
	rr := httptest.NewRecorder()
	h.board(rr, httptest.NewRequest("GET", boardPath+"/"+p.String()+"/"+id.String(), nil), actor)
	var cards []boardCard
	if rr.Code != 200 || json.Unmarshal(rr.Body.Bytes(), &cards) != nil || len(cards) != 1 || cards[0].Progress != review.LatestProgress {
		t.Fatal("board and context disagree on delivery impact", rr.Code)
	}
	req.Summary = "Code delivery"
	req.Key = uuid.New()
	send("complete", token, req, 422)
	original := http.DefaultTransport
	defer func() { http.DefaultTransport = original }()
	http.DefaultTransport = mergeFixture{}
	req.Key = uuid.New()
	req.Merges = []remote.Merge{{PR: 7, Head: strings.Repeat("c", 40), Result: strings.Repeat("b", 40)}}
	send("complete", token, req, 422)
	req.Key = uuid.New()
	req.Merges[0].Contribution = "Implement delivery"
	req.Merges[0].Head = strings.Repeat("a", 40)
	send("complete", token, req, 422)
	req.Key = uuid.New()
	req.Merges[0].Onward = onward
	shortGrant, shortToken, err := grants.Issue(ctx, owner, db.GrantRequest{Session: sid, Project: p, Scopes: []authority.Scope{authority.Read, authority.ExecutionComplete}, Expires: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	revoked := false
	http.DefaultTransport = mergeFixture{before: func() {
		if !revoked {
			if err := grants.RevokeGrant(ctx, owner, shortGrant); err != nil {
				t.Fatal(err)
			}
			revoked = true
		}
	}}
	send("complete", shortToken, req, 409)
	if !revoked {
		t.Fatal("did not exercise revocation during verification")
	}
	req.Key = uuid.New()
	calls := 0
	http.DefaultTransport = mergeFixture{before: func() {
		calls++
		if calls != 1 {
			return
		}
		time.Sleep(50 * time.Millisecond)
		if n := h.store.Pool.Stat().AcquiredConns(); n != 0 {
			t.Errorf("provider holds %d connections", n)
		}
		exec("INSERT INTO repository_bindings(workspace_id,project_id,binding_id,revision,github_id,full_name,canonical_branch,merge_method) VALUES($1,$2,$3,2,42,'team/demo','main','merge')", w, p, uuid.New())
	}}
	send("complete", token, req, 409)
	fresh = send("context", token, remote.Request{Ticket: id}, 200)
	if *fresh.Snapshot != req.Snapshot {
		req.Snapshot = *fresh.Snapshot
		req.Key = uuid.New()
		req.Version = send("ack", token, req, 200).Version
	}
	req.Key = uuid.New()
	second := req.Merges[0]
	second.PR = 8
	req.Merges[0].Onward = nil
	req.Merges = append(req.Merges, second)
	status := send("manage", token, remote.Request{Kind: "delivery_status"}, 200)
	if !bytes.Contains(status.Context, []byte("PublicPRHint")) {
		t.Fatal("missing public PR guidance")
	}
	rev := status.Version
	send("manage", token, remote.Request{Kind: "delivery", Version: rev, Key: uuid.New(), Task: json.RawMessage(`{"Action":"plan","Version":"one","Tickets":["` + id.String() + `"],"Targets":{"Cli":{"Kind":"git","FullName":"team/tool","Branch":"feature/demo","Repository":93}}}`)}, 422)
	publicPlan := remote.Request{Kind: "delivery", Version: rev, Key: uuid.New(), Task: json.RawMessage(`{"Action":"plan","Version":"one","RequiredPRs":[7,8],"Tickets":["` + id.String() + `"],"Targets":{"Cli":{"Kind":"git","PublicPR":"https://github.com/team/tool/pull/31"}}}`)}
	send("manage", token, publicPlan, 200)
	send("complete", token, req, 422)
	req.Key = uuid.New()
	hops := []remote.Hop{{PR: 31, Head: strings.Repeat("a", 40), Result: strings.Repeat("b", 40), Target: "main"}}
	req.Merges[1].Additional = map[string][]remote.Hop{"Cli": hops}
	http.DefaultTransport = mergeFixture{}
	send("complete", token, req, 422)
	req.Key = uuid.New()
	hops[0].Result = strings.Repeat("d", 40)
	partial := req
	partial.Key = uuid.New()
	partial.Merges = []remote.Merge{req.Merges[1]}
	partial.Merges[0].PR = 7
	send("complete", token, partial, 422)
	gaps := remote.Request{Kind: "delivery_gaps", Ticket: id, Merges: partial.Merges, Evidence: partial.Evidence}
	before := send("manage", token, gaps, 200)
	if !bytes.Contains(before.Context, []byte("missing_pr:8")) || bytes.Contains(before.Context, []byte("missing_pr:7")) || bytes.Contains(before.Context, []byte("verified_main")) {
		t.Fatal("missing second PR not explained", string(before.Context))
	}
	// No success receipt or mutation on quota exhaustion. Retry the identical request.
	http.DefaultTransport = mergeFixture{limited: true}
	send("complete", token, req, 429)
	if current := send("context", token, remote.Request{Ticket: id}, 200); current.State != "in_progress" || current.Version != req.Version {
		t.Fatal("limited verification changed the ticket")
	}
	calls = 0
	http.DefaultTransport = mergeFixture{before: func() { calls++ }}
	if send("complete", token, req, 200).State != "done" {
		t.Fatal("not done")
	}
	send("complete", token, req, 200)
	after := send("manage", token, gaps, 200)
	if !bytes.Contains(after.Context, []byte("verified_main")) || bytes.Contains(after.Context, []byte("missing_pr:")) || !bytes.Contains(after.Context, []byte(strings.Repeat("b", 40))) {
		t.Fatal("missing merge proof", string(after.Context))
	}
	if calls != 11 {
		t.Fatalf("expected PR, ref and ancestry checks once despite replay, got %d", calls)
	}
	checkTrace := func(ticket uuid.UUID, result string, group bool) {
		t.Helper()
		var trace db.Trace
		raw := send("evidence", token, remote.Request{Ticket: ticket}, 200).Evidence
		if !group {
			rr := httptest.NewRecorder()
			h.board(rr, httptest.NewRequest("GET", boardPath+"/"+p.String()+"/"+ticket.String(), nil), actor)
			var cards []boardCard
			if json.Unmarshal(raw, &trace) != nil || len(trace.Outcomes) != 1 || json.Unmarshal(rr.Body.Bytes(), &cards) != nil ||
				len(cards) != 1 || len(cards[0].Outcomes) != 1 || cards[0].Outcomes[0].ID != trace.Outcomes[0].ID ||
				!bytes.Contains(trace.Outcomes[0].Merges, []byte(result)) || !bytes.Contains(trace.Outcomes[0].Evidence, []byte("AC-1")) {
				t.Fatal("completion replay must yield a single shared receipt with PR and AC evidence")
			}
		}
		if json.Unmarshal(raw, &trace) != nil || len(trace.Deliveries) != 1 || !trace.Deliveries[0].Current || trace.Deliveries[0].Git.Result != result || (trace.Deliveries[0].Execution == "") != group || strings.Join(trace.Missing, ",") != "checks,acceptance,deployment,runtime" {
			t.Fatalf("unexpected delivery %+v missing %v", trace.Deliveries, trace.Missing)
		}
	}
	checkTrace(id, req.Merges[len(req.Merges)-1].Result, false)
	closed := send("context", token, remote.Request{Ticket: id}, 200)
	read := remote.Request{Ticket: id, Snapshot: *closed.Snapshot, Version: closed.Version}
	facts := readFacts(t, read, send("context-facts", token, read, 200))
	if !hasFact(facts, "merge", "provider_verified", "merged", false) || !hasFact(facts, "completion", "receipt", "recorded", false) {
		t.Fatal("verified merge and recorded completion must remain separate")
	}
	for _, row := range facts.Records {
		if row.Kind == "deployment" && row.Outcome != "unknown" {
			t.Fatal("merge implied deployment")
		}
	}
	if !bytes.Contains(send("evidence", token, remote.Request{Ticket: id}, 200).Evidence, []byte(`"Cli"`)) {
		t.Fatal("missing extra PR receipt")
	}
	archived := send("manage", token, remote.Request{Kind: "task", Object: id, Key: uuid.New(), Version: req.Version + 1, Task: json.RawMessage(`{"Archived":true}`)}, 200)
	send("manage", token, remote.Request{Kind: "task", Object: id, Key: uuid.New(), Version: archived.Version, Task: json.RawMessage(`{"Archived":false}`)}, 200)
	proof := send("history", token, remote.Request{Object: id}, 200)
	for _, value := range []string{"Implement delivery", "release", req.Merges[0].Result, id.String()} {
		if !bytes.Contains(proof.Context, []byte(value)) {
			t.Fatal("missing contribution", value)
		}
	}
	t.Run("layered code group", func(t *testing.T) {
		http.DefaultTransport = mergeFixture{}
		parent := uuid.New()
		childIDs := []uuid.UUID{uuid.New(), uuid.New()}
		defer exec("DELETE FROM owner_captures WHERE project_id=$1 AND id=ANY($2)", p, append(childIDs, parent))
		create := func(id uuid.UUID, branch string, parentID *uuid.UUID) {
			task, _ := json.Marshal(db.BoardEdit{Title: branch, Tags: []string{}, Description: "layered delivery", Move: parentID != nil, Parent: parentID, Plan: &db.BoardPlan{Type: "code", WorkBranch: branch, Criteria: []string{"verify"}, Prepared: true}})
			send("manage", planner, remote.Request{Kind: "task", Object: id, Key: uuid.New(), Task: task}, 200)
		}
		// The intermediate general group has no branch. The child inherits
		// release from its grandparent, ahead of the repository default.
		top, mid, leaf := uuid.New(), uuid.New(), uuid.New()
		defer exec("DELETE FROM owner_captures WHERE project_id=$1 AND id=ANY($2)", p, []uuid.UUID{top, mid, leaf})
		create(top, "release", nil)
		middle, _ := json.Marshal(db.BoardEdit{Title: "middle", Tags: []string{}, Move: true, Parent: &top, Plan: &db.BoardPlan{Type: "general", Criteria: []string{"test"}}})
		send("manage", planner, remote.Request{Kind: "task", Object: mid, Key: uuid.New(), Task: middle}, 200)
		create(leaf, "feature/demo", &mid)
		create(parent, "release", nil)
		create(childIDs[0], "feature/demo", &parent)
		create(childIDs[1], "feature/two", &parent)
		rev := send("manage", planner, remote.Request{Kind: "delivery_status"}, 200).Version
		// The parent has no active execution. Record its own requirements as owner.
		_, _, err := db.New(h.store.Pool).ChangeDelivery(ctx, db.Command{WorkspaceID: w, ProjectID: p, ActorID: owner}, rev, json.RawMessage(`{"Action":"plan","Reason":"group integration","Tickets":["`+parent.String()+`"]}`))
		if err != nil {
			t.Fatal(err)
		}
		summary := func(id uuid.UUID) remote.Request {
			c := send("context", planner, remote.Request{Ticket: id}, 200)
			return remote.Request{Ticket: id, Snapshot: *c.Snapshot, Version: c.Version, Key: uuid.New(), Summary: "verified layers", Evidence: map[string]string{"AC-1": "verified"}}
		}
		t.Run("retarget inherited branch", func(t *testing.T) {
			child := summary(leaf)
			child.Version = send("claim", planner, child, 200).Version
			child.Key = uuid.New()
			child.Workspace = json.RawMessage(`{"checkout":"isolated","github_id":42,"branch":"feature/demo","target_branch":"release","base_commit":"cccccccccccccccccccccccccccccccccccccccc","dirty":false}`)
			run := send("start", planner, child, 200)
			child.Execution = *run.Execution
			child.Version = run.Version
			child.Workspace = nil
			child.Key = uuid.New()
			// Removing the grandparent changes context but preserves the running checkout.
			middleVersion := summary(mid).Version
			send("manage", planner, remote.Request{Kind: "task", Object: mid, Version: middleVersion, Key: uuid.New(), Task: json.RawMessage(`{"Move":true,"Parent":null}`)}, 200)
			moved := send("context", planner, remote.Request{Ticket: leaf}, 200)
			if !moved.ContextChanged || moved.Execution == nil || *moved.Execution != child.Execution {
				t.Fatal("missing active context change")
			}
			send("report", planner, child, 409)
			child.Snapshot = *moved.Snapshot
			child.Key = uuid.New()
			child.Version = send("ack", planner, child, 200).Version
			if send("context", planner, remote.Request{Ticket: leaf}, 200).ContextChanged {
				t.Fatal("ack did not clear notice")
			}
			child.Key = uuid.New()
			send("report", planner, child, 200)
			child.Key = uuid.New()
			child.Target = "release"
			send("retarget", planner, child, 400)
			for _, pair := range [][2]string{{"release", "main"}, {"main", "release"}} {
				child.Key = uuid.New()
				child.Target = pair[1]
				child.Version = send("retarget", planner, child, 200).Version
				var previous, target string
				if err := h.store.Pool.QueryRow(ctx, "SELECT previous_target,target FROM run_events WHERE execution_id=$1 AND version=$2", child.Execution, child.Version).Scan(&previous, &target); err != nil || previous != pair[0] || target != pair[1] {
					t.Fatal("wrong retarget history", previous, target, err)
				}
				fresh := summary(leaf)
				if fresh.Snapshot == child.Snapshot {
					t.Fatal("unchanged snapshot")
				}
				fresh.Execution = child.Execution
				send("report", planner, fresh, 409)
				child = fresh
				child.Key = uuid.New()
				child.Version = send("ack", planner, child, 200).Version
				child.Key = uuid.New()
				child.Merges = []remote.Merge{{PR: 7, Head: strings.Repeat("a", 40), Result: strings.Repeat("b", 40)}}
				planAsPlanner(t, send, planner, child.Ticket)
				if pair[1] == "main" {
					send("complete", planner, child, 422)
					child.Merges = nil
				} else {
					child.Merges[0].Onward = onward
					send("complete", planner, child, 200)
				}
			}
		})
		stale := summary(parent)
		parentMerge := []remote.Merge{{PR: 10, Head: strings.Repeat("e", 40), Result: strings.Repeat("f", 40)}}
		stale.Merges = parentMerge
		send("complete", planner, stale, 409)
		for i, branch := range []string{"feature/demo", "feature/two"} {
			child := summary(childIDs[i])
			child.Version = send("claim", planner, child, 200).Version
			child.Key = uuid.New()
			child.Workspace = json.RawMessage(`{"checkout":"isolated","github_id":42,"branch":"` + branch + `","target_branch":"release","base_commit":"cccccccccccccccccccccccccccccccccccccccc","dirty":false}`)
			run := send("start", planner, child, 200)
			child.Workspace = nil
			child.Execution = *run.Execution
			child.Version = run.Version
			child.Key = uuid.New()
			child.Merges = []remote.Merge{{PR: int64(7 + 2*i), Head: strings.Repeat("a", 40), Result: strings.Repeat([]string{"b", "d"}[i], 40)}}
			child.Merges[0].Onward = onward
			planAsPlanner(t, send, planner, child.Ticket)
			send("complete", planner, child, 200)
		}
		stale.Key = uuid.New()
		send("complete", planner, stale, 409)
		closeReq := summary(parent)
		send("complete", planner, closeReq, 422)
		closeReq.Key = uuid.New()
		closeReq.Merges = req.Merges[:1]
		send("complete", planner, closeReq, 422)
		closeReq.Key = uuid.New()
		closeReq.Merges = parentMerge
		http.DefaultTransport = mergeFixture{rejectChild: true}
		send("complete", planner, closeReq, 422)
		closeReq.Key = uuid.New()
		http.DefaultTransport = mergeFixture{}
		for range 2 {
			if send("complete", planner, closeReq, 200).State != "done" {
				t.Fatal("group not closed")
			}
		}
		checkTrace(parent, parentMerge[0].Result, true)
		history := send("history", planner, remote.Request{Object: parent}, 200)
		if bytes.Count(history.Context, []byte(parentMerge[0].Result)) != 2 || !bytes.Contains(history.Context, []byte(childIDs[1].String())) {
			t.Fatal("missing parent delivery or duplicate decision")
		}
	})
	if err := grants.RevokeGrant(ctx, owner, grant); err != nil {
		t.Fatal(err)
	}
	send("complete", token, req, 401)
}
