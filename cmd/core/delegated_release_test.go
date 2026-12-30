package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	f "github.com/zxy920319/WuMode-Hub/internal/core/fulfillment"
)

func TestCompletedReleasePostgres(t *testing.T) {
	pool := migratedTestPool(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	q := db.New(pool)
	w, p, actor, s, id := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	must(q.CreateWorkspace(ctx, w))
	_, err := q.CreateActor(ctx, db.CreateActorParams{WorkspaceID: w, ID: actor, Role: "owner"})
	must(err)
	_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: "TEST", Name: "Hub", DefaultTicketType: "code"})
	must(err)
	_, err = pool.Exec(ctx, "INSERT INTO ticket_work(workspace_id,project_id,id,state) VALUES($1,$2,$3,'done')", w, p, id)
	must(err)
	cmd := db.Command{WorkspaceID: w, ProjectID: p, ActorID: actor, SessionID: &s}
	change := func(c db.Command, rev int64, a f.Change) error {
		raw, e := json.Marshal(a)
		must(e)
		_, _, e = q.ChangeDelivery(ctx, c, rev, raw)
		return e
	}
	owner := cmd
	owner.SessionID = nil
	ids := []string{id.String()}
	must(change(owner, 0, f.Change{Action: "plan", Version: "v1", Tickets: ids, Targets: map[string]f.Target{"Hub": {Kind: "service", Environment: "lab"}}}))
	head, merge := strings.Repeat("a", 40), strings.Repeat("b", 40)
	request := f.Change{Action: "request", Product: "Hub", Release: "r", Tickets: ids, Scope: "deploy", Version: "v1", Commits: []string{head}}
	must(change(cmd, 1, request))
	approve := f.Change{Action: "agent_approve", Stage: "approved", Release: "r", Product: "Hub", Scope: "deploy", Version: "v1", Environment: "lab", Tickets: ids, Evidence: "explicit user delegation", CompletedMerges: map[string]string{id.String(): merge}, Commits: []string{head}}
	if change(cmd, 2, approve) == nil {
		t.Fatal("unverified merge")
	}
	// The merge event is normally written by completion after provider verification.
	_, err = pool.Exec(ctx, "INSERT INTO fulfillment_events(workspace_id,project_id,revision,actor_id,session_id,recorded_at,change) VALUES($1,$2,3,$3,$4,now(),$5)", w, p, actor, s, f.Change{Action: "verified", Tickets: ids, Evidence: `{"Result":"` + merge + `"}`})
	must(err)
	for name, mutate := range map[string]func(*db.Command, *f.Change){
		"legacy":  func(_ *db.Command, c *f.Change) { c.CompletedMerges = nil; c.Commits = nil },
		"session": func(d *db.Command, _ *f.Change) { other := uuid.New(); d.SessionID = &other },
		"actor":   func(d *db.Command, _ *f.Change) { d.ActorID = uuid.New() },
		"head":    func(_ *db.Command, c *f.Change) { c.Commits = []string{merge} },
		"proof":   func(_ *db.Command, c *f.Change) { c.CompletedMerges = map[string]string{id.String(): head} },
		"extra": func(_ *db.Command, c *f.Change) {
			c.CompletedMerges = map[string]string{id.String(): merge, uuid.NewString(): head}
		},
		"environment": func(_ *db.Command, c *f.Change) { c.Environment = "production" },
		"evidence":    func(_ *db.Command, c *f.Change) { c.Evidence = " " },
	} {
		c, d := approve, cmd
		mutate(&d, &c)
		if change(d, 3, c) == nil {
			t.Fatal(name)
		}
	}
	if change(cmd, 2, approve) == nil {
		t.Fatal("stale revision")
	}
	must(change(cmd, 3, approve))
	if change(cmd, 4, approve) == nil {
		t.Fatal("duplicate")
	}
	book, err := q.Fulfillment(ctx, w, p)
	must(err)
	last := book.History[len(book.History)-1]
	if book.Revision != 4 || book.Releases["r"].Decision != "approved" || last.Actor != actor || last.Session == nil || *last.Session != s || last.Change.Evidence != approve.Evidence || last.Change.CompletedMerges[id.String()] != merge {
		t.Fatal("approval audit")
	}
	var state string
	must(pool.QueryRow(ctx, "SELECT state FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id=$3", w, p, id).Scan(&state))
	if state != "done" {
		t.Fatal("reopened")
	}
	request.Release = "r2"
	request.Reason = "new build"
	must(change(cmd, 4, request))
	must(change(owner, 5, f.Change{Action: "decision", Release: "r2", Stage: "paused"}))
	approve.Release = "r2"
	request.Release = "r3"
	if change(cmd, 6, approve) == nil || change(cmd, 6, request) == nil {
		t.Fatal("overrode pause")
	}
}
