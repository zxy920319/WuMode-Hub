package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Use the public, already merged pairing fix. Only the disposable project is
// written. The real Hub gate reads GitHub and verifies reachability from main.
func testMergedHandoff(t *testing.T, store db.Owners, actor, p, first, next uuid.UUID,
	read func(uuid.UUID, uuid.UUID, string, remote.Request) remote.Response,
	command func(uuid.UUID, uuid.UUID, string, remote.Request, bool) []byte) {
	t.Helper()
	ctx, w, pool := t.Context(), store.Workspace, store.Pool
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	type fields = map[string]any
	raw := func(v any) json.RawMessage { b, err := json.Marshal(v); must(err); return b }
	sql := func(s string, args ...any) { t.Helper(); _, err := pool.Exec(ctx, s, args...); must(err) }
	const branch = "codex/core-e2e-proof"
	const repo = 1478474222
	const result = "bf6f415edcdbb434194b022f6f3875cf1565de3d"
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(ctx, "git", args...).Output()
		must(err)
		return strings.TrimSpace(string(out))
	}
	base, head := git("rev-parse", result+"^1"), git("rev-parse", result+"^2")
	git("merge-base", "--is-ancestor", result, "HEAD")
	if !strings.Contains(git("show", result+":cmd/core/pairing_test.go"), "var exchangePassed = regexp.MustCompile(`"+exchangePassed.String()+"`)") {
		t.Fatal("pairing verdict differs from merged artifact")
	}
	sql("INSERT INTO repository_bindings(workspace_id,project_id,binding_id,revision,github_id,full_name,canonical_branch,merge_method) VALUES($1,$2,$3,1,$4,'zxy920319/WuMode-Hub','main','merge')", w, p, uuid.New(), repo)
	call := func(who uuid.UUID, op string, in remote.Request) remote.Response {
		t.Helper()
		return read(who, p, op, in)
	}
	view := func(who, id uuid.UUID) remote.Response {
		t.Helper()
		return call(who, "context", remote.Request{Ticket: id})
	}
	reject := func(who uuid.UUID, op string, in remote.Request, status string) {
		t.Helper()
		if out := command(who, p, op, in, false); !bytes.Contains(out, []byte(status)) {
			t.Fatalf("%s expected %s, got %.160s", op, status, out)
		}
	}
	idea, spec, parent, baseline, code := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	const goal = "Prevent false passes in the pairing check"
	call(first, "manage", remote.Request{Kind: "idea_write", Object: idea, Key: uuid.New(), Task: raw(fields{"original": goal})})
	const v1 = "Reject skipped exchanges."
	const v2 = "Reject skipped exchanges and empty selections because both can exit successfully."
	sql("INSERT INTO documents(workspace_id,project_id,id,kind,title,body) VALUES($1,$2,$3,'spec',$4,$5)", w, p, spec, goal, v1)
	publish := func(version int64, note string) {
		_, err := db.New(pool).Publish(ctx, db.PublishParams{WorkspaceID: w, ProjectID: p, ID: spec, RowVersion: version, ActorID: actor, ChangeNote: note})
		must(err)
	}
	publish(1, "initial")
	call(first, "manage", remote.Request{Kind: "idea_write", Object: idea, Version: 1, Key: uuid.New(), Task: raw(fields{"link": db.IdeaLink{Target: spec, Kind: "spec", Label: goal}})})
	add := func(id uuid.UUID, title string, plan fields) {
		body := fields{"Title": title, "Description": title, "Tags": []string{}, "Plan": plan}
		if id != parent {
			body["Goal"] = title
			body["Move"] = true
			body["Parent"] = parent
		} else {
			body["Goal"] = goal
		}
		call(first, "manage", remote.Request{Kind: "task", Object: id, Key: uuid.New(), Task: raw(body)})
	}
	add(parent, "Pairing verdict", fields{"Type": "general", "Prepared": true, "Criteria": []string{goal}})
	add(baseline, "Verify positive control", fields{"Type": "general", "Prepared": true, "Criteria": []string{"Accept the exact passed test"}})
	add(code, "Check the rejection rules", fields{"Type": "code", "Prepared": true, "Criteria": []string{"Reject all cases required by current spec"}, "Specs": []uuid.UUID{spec}, "Dependencies": []uuid.UUID{baseline}, "WorkBranch": branch, "TargetBranch": "main"})
	checkout := fields{"checkout": "isolated"}
	begin := func(id uuid.UUID) remote.Request {
		t.Helper()
		c := view(first, id)
		req := remote.Request{Ticket: id, Version: c.Version, Snapshot: *c.Snapshot, Key: uuid.New()}
		req.Version = call(first, "claim", req).Version
		req.Key, req.Workspace = uuid.New(), raw(checkout)
		start := call(first, "start", req)
		req.Version, req.Execution, req.Key = start.Version, *start.Execution, uuid.New()
		req.Workspace = nil
		return req
	}
	evidence := func(proof string) map[string]string {
		return map[string]string{"AC-1": proof, "goal.status": "achieved", "goal.result": proof, "goal.evidence": proof, "goal.gaps": "none"}
	}
	control := begin(baseline)
	const positive = "--- PASS: TestDeckBrowserExchange (0.01s)"
	if !exchangePassed.MatchString(positive) {
		t.Fatal("positive control failed")
	}
	control.Summary, control.Evidence = positive, evidence(positive)
	t.Log("submitting positive control")
	call(first, "complete", control)
	trace := func(who, id uuid.UUID) db.Trace {
		t.Helper()
		var proof db.Trace
		must(json.Unmarshal(call(who, "evidence", remote.Request{Ticket: id}).Evidence, &proof))
		if proof.Ticket != id || len(proof.Outcomes) != 1 {
			t.Fatal("missing or duplicate outcome", proof.TicketKey)
		}
		return proof
	}
	original := trace(next, baseline).Outcomes[0]
	checkout = fields{"checkout": "isolated", "github_id": repo, "branch": branch, "target_branch": "main", "base_commit": base, "dirty": false}
	req := begin(code)
	t.Log("started dependent code task")
	status := call(first, "manage", remote.Request{Kind: "delivery_status"})
	call(first, "manage", remote.Request{Kind: "delivery", Version: status.Version, Key: uuid.New(), Task: raw(fields{"Action": "plan", "Reason": "test only", "Tickets": []uuid.UUID{code}})})
	if !bytes.Contains(view(first, code).Context, []byte(v1)) || exchangePassed.MatchString("--- SKIP: TestDeckBrowserExchange (0.00s)\nPASS\n") {
		t.Fatal("initial requirement failed")
	}
	req.Summary = "v1 verified: skipped test rejected"
	prior := req.Summary
	req.Version = call(first, "report", req).Version
	sql("UPDATE documents SET body=$1,row_version=row_version+1 WHERE id=$2", v2, spec)
	publish(3, "a successful exit may mean zero tests")
	req.Key = uuid.New()
	reject(first, "report", req, "409")
	c := view(first, code)
	if !c.ContextChanged || *c.Snapshot == req.Snapshot {
		t.Fatal("spec change did not invalidate snapshot")
	}
	req.Key, req.Version, req.Snapshot = uuid.New(), c.Version, *c.Snapshot
	req.Version = call(first, "ack", req).Version
	offer := view(next, code)
	var state struct {
		Specs []struct {
			ID       uuid.UUID
			Revision int
			Body     string
		}
	}
	must(json.Unmarshal(offer.Context, &state))
	if offer.Continuable == nil || *offer.Continuable != req.Execution || offer.LatestProgress != req.Summary || len(state.Specs) != 1 || state.Specs[0].ID != spec || state.Specs[0].Revision != 2 || state.Specs[0].Body != v2 || !bytes.Contains(offer.Context, []byte(goal)) || !bytes.Contains(offer.Context, []byte(baseline.String())) {
		t.Fatal("missing handoff context")
	}
	if !bytes.Contains(call(next, "manage", remote.Request{Kind: "idea_links", Object: idea}).Context, []byte(spec.String())) {
		t.Fatal("lost idea source")
	}
	take := req
	take.Kind, take.Key, take.Workspace, take.Summary = "continue_active", uuid.New(), raw(checkout), "check new empty case"
	started := call(next, "start", take)
	req.Key, req.Version = uuid.New(), started.Version
	reject(first, "report", req, "409")
	if os.Getenv("WUMODE_JOURNEY_MODEL") != "" {
		verdict := journeyAnswer(t, fmt.Sprintf("Prior report: %s. Current revision %d: %s Return JSON integers revision, skipped and empty. For the latter two use 1 if that case is newly required compared to the prior report, 0 if already checked.", offer.LatestProgress, state.Specs[0].Revision, state.Specs[0].Body))
		if skip, ok := verdict["skipped"]; !ok || skip != 0 || verdict["empty"] != 1 || verdict["revision"] != 2 {
			t.Fatalf("incorrect change assessment %v", verdict)
		}
		t.Log("next session selected the additional empty case from revision 2")
	}
	if exchangePassed.MatchString("testing: warning: no tests to run\nPASS\n") {
		t.Fatal("empty run accepted")
	}
	req.Execution, req.Key = *started.Execution, uuid.New()
	req.Summary = "v2 adds empty selection despite exit zero; retained skip and positive results"
	req.Evidence = evidence(req.Summary)
	reject(next, "complete", req, "submit verified merged PRs through main")
	if view(next, parent).State == "done" || view(next, code).State != "in_progress" {
		t.Fatal("premature completion")
	}
	req.Key = uuid.New()
	req.Merges = []remote.Merge{{PR: 547, Head: head, Result: result, Contribution: "Reject false passes in pairing"}}
	call(next, "complete", req)
	t.Log("code gate passed")
	ready := view(next, parent)
	call(next, "complete", remote.Request{Ticket: parent, Version: ready.Version, Snapshot: *ready.Snapshot, Key: uuid.New(), Summary: goal, Evidence: evidence(result)})
	fresh := uuid.New()
	for _, id := range []uuid.UUID{baseline, code, parent} {
		if view(fresh, id).State != "done" {
			t.Fatal("inconsistent closing state")
		}
	}
	controlProof := trace(fresh, baseline).Outcomes[0]
	if controlProof.ID != original.ID || !bytes.Equal(controlProof.Evidence, original.Evidence) || controlProof.Summary != positive {
		t.Fatal("replaced positive control")
	}
	child := trace(fresh, code)
	if len(child.Deliveries) != 1 || child.Deliveries[0].Git.Result != result || child.Deliveries[0].Git.Target != "main" || child.Outcomes[0].Summary != req.Summary {
		t.Fatal("missing verified merge")
	}
	if !bytes.Contains(trace(fresh, parent).Outcomes[0].Evidence, []byte(result)) {
		t.Fatal("parent lost result")
	}
	// Both stale submissions reused the text of the first report. Counting
	// events also catches a rejection that leaked a second write.
	page := call(fresh, "history", remote.Request{HistoryPage: "events", TicketKey: child.TicketKey, Task: raw(fields{"limit": 25, "expand": true})})
	var history struct {
		Events []struct{ Type, Body, ID string }
	}
	must(json.Unmarshal(page.Context, &history))
	var progress, results int
	for _, event := range history.Events {
		switch event.Type {
		case "progress":
			progress++
			if event.Body != prior || !strings.HasPrefix(event.ID, take.Execution.String()+"/") {
				t.Fatal("original report lost")
			}
		case "result":
			results++
			if event.ID != child.Outcomes[0].ID || event.Body != req.Summary {
				t.Fatal("history differs from outcome")
			}
		}
	}
	if progress != 1 || results != 1 {
		t.Fatalf("progress=%d results=%d", progress, results)
	}
	t.Log("verified published decision, takeover, rejected premature delivery and real merged PR #547 on main")
}
