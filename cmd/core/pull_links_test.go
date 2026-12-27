package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/githubapp"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

type syntheticStatuses []string

func (s *syntheticStatuses) Publish(_ context.Context, _ repository.Remote, head, state string) error {
	*s = append(*s, state+":"+head[:7])
	return nil
}

func testPullLinks(t *testing.T, h *ownerServer, f *businessProjectTransport, p, actor uuid.UUID, run func(uuid.UUID, string, any, uuid.UUID, int) json.RawMessage, elsewhere func(string, panelCommand)) {
	t.Helper()
	ctx, w, pool := t.Context(), h.store.Workspace, h.store.Pool
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO project_collaboration_policies(workspace_id,project_id,revision,request_id,actor_id,ticket,delivery)
 SELECT $1,$2,coalesce(max(revision),0)+1,$3,$4,'required','pull_request' FROM project_collaboration_policies WHERE project_id=$2`, w, p, uuid.New(), actor)
	ticket := func(ready, archive bool, target string) uuid.UUID {
		id := uuid.New()
		doc := fmt.Sprintf(`{"ticket":{"id":"%s","type":"code","prepared":%t,"board_archive":%t,"target_branch":"%s"}}`, id, ready, archive, target)
		exec("INSERT INTO ticket_work(workspace_id,project_id,id) VALUES($1,$2,$3)", w, p, id)
		exec(`INSERT INTO context_snapshots(workspace_id,project_id,ticket_id,id,canonical_json,digest) VALUES($1,$2,$3,$4,$5,encode(sha256(convert_to($5,'UTF8')),'hex'))`, w, p, id, uuid.New(), doc)
		return id
	}
	for n, pr := range f.pulls {
		pr.ID = n + 100
		pr.State = "open"
		pr.Merged = false
		pr.MergedAt = nil
		pr.Head.Repo = f.repo
		pr.Head.SHA = strings.Repeat("a", 40)
		pr.Base.Ref = "main"
		f.pulls[n] = pr
	}
	a, b := ticket(true, false, "main"), ticket(true, false, "main")
	link := panelCommand{ID: uuid.New(), TicketID: a, Body: f.pulls[7].URL}
	elsewhere("link_pull", link)
	run(uuid.New(), "link_pull", link, uuid.Nil, 409)
	link.Note = "work predates tracking"
	for _, id := range []uuid.UUID{uuid.New(), ticket(false, false, "main"), ticket(true, true, "main"), ticket(true, false, "release")} {
		bad := link
		bad.TicketID = id
		run(uuid.New(), "link_pull", bad, uuid.Nil, 409)
	}
	bad := link
	bad.Body = "https://github.com/elsewhere/workspace/pull/7"
	run(uuid.New(), "link_pull", bad, uuid.Nil, 400)
	key := uuid.New()
	run(key, "link_pull", link, uuid.Nil, 200)
	count := f.calls
	run(key, "link_pull", link, uuid.Nil, 200)
	if count != f.calls {
		t.Fatal("replayed provider read")
	}
	read := func() string { return string(run(uuid.Nil, "pull_links", struct{}{}, uuid.Nil, 200)) }
	if raw := read(); strings.Count(raw, link.Note) != 1 || !strings.Contains(raw, a.String()) || !strings.Contains(raw, "linked_at") {
		t.Fatal(raw)
	}
	f.open = []githubapp.Pull{f.pulls[7]}
	f.limited = true
	key = uuid.New()
	run(key, "recheck_pulls", struct{}{}, uuid.Nil, 503)
	f.limited = false
	run(key, "recheck_pulls", struct{}{}, uuid.Nil, 200)
	if raw := read(); !strings.Contains(raw, `"decision":"success"`) || !strings.Contains(raw, `"published":null`) || !strings.Contains(raw, `"enforced":false`) {
		t.Fatal(raw)
	}
	var statuses syntheticStatuses
	check := func(want string) {
		t.Helper()
		if err := h.checkPulls(ctx, pool, p, &statuses); err != nil {
			t.Fatal(err)
		}
		if strings.Join(statuses, ",") != want {
			t.Fatal(statuses, want)
		}
	}
	check("success:aaaaaaa")
	check("success:aaaaaaa")
	f.open = append(f.open, f.pulls[8])
	check("success:aaaaaaa,failure:aaaaaaa")
	for _, pair := range []struct {
		id uuid.UUID
		n  int64
	}{{a, 8}, {b, 8}, {b, 7}} {
		link.ID = uuid.New()
		link.TicketID = pair.id
		link.Body = f.pulls[pair.n].URL
		run(uuid.New(), "link_pull", link, uuid.Nil, 200)
	}
	if strings.Count(read(), link.Note) != 4 {
		t.Fatal("lost association")
	}
	check("success:aaaaaaa,failure:aaaaaaa,success:aaaaaaa")
	exec("UPDATE ticket_work SET state='cancelled' WHERE id=$1", b)
	check("success:aaaaaaa,failure:aaaaaaa,success:aaaaaaa,failure:aaaaaaa")
	pr := f.pulls[7]
	pr.Head.SHA = strings.Repeat("b", 40)
	f.open = []githubapp.Pull{pr}
	if err := h.checkPulls(ctx, pool, p, &statuses); err == nil || len(statuses) != 4 {
		t.Fatal("stale live head")
	}
	f.pulls[7] = pr
	check("success:aaaaaaa,failure:aaaaaaa,success:aaaaaaa,failure:aaaaaaa,failure:bbbbbbb")
	link.ID, link.TicketID, link.Body = uuid.New(), a, pr.URL
	run(uuid.New(), "link_pull", link, uuid.Nil, 200)
	check("success:aaaaaaa,failure:aaaaaaa,success:aaaaaaa,failure:aaaaaaa,failure:bbbbbbb,success:bbbbbbb")
	exec(`INSERT INTO project_collaboration_policies(workspace_id,project_id,revision,request_id,actor_id,ticket,delivery)
 SELECT $1,$2,max(revision)+1,$3,$4,'required','pull_request' FROM project_collaboration_policies WHERE project_id=$2`, w, p, uuid.New(), actor)
	check("success:aaaaaaa,failure:aaaaaaa,success:aaaaaaa,failure:aaaaaaa,failure:bbbbbbb,success:bbbbbbb,failure:bbbbbbb")
	pr.Draft = true
	f.pulls[7] = pr
	link.ID = uuid.New()
	run(uuid.New(), "link_pull", link, uuid.Nil, 400)
}
