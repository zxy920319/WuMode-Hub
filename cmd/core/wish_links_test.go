package main

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

func TestWishLinks(t *testing.T) {
	f := newWishFixture(t)
	f.projects(t)
	ctx, ws, pool := t.Context(), f.s.store.Workspace, f.s.store.Pool
	first, second, foreign, foreignWS, ticket := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	q := db.New(pool)
	if err := q.CreateWorkspace(ctx, foreignWS); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: foreignWS, ID: foreign, ProjectKey: "OUT", Name: "OUT", DefaultTicketType: "general"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO ticket_work(workspace_id,project_id,id) VALUES ($1,$2,$3)", ws, f.p, ticket); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{first, second} {
		f.call(t, &wishCommand{ID: id, Request: uuid.New(), Action: "create", Original: "private"}, 204)
	}
	link := wishCommand{ID: first, Request: uuid.New(), Action: "share", Expected: 1, Project: &foreign, wishContribution: wishContribution{Summary: "first", Contribution: "steps", Verification: "daily"}}
	f.call(t, &link, 400)
	link.Project = &f.p
	forged := link
	forged.Action = "prepare"
	f.call(t, &forged, 400)
	outsider := f
	outsider.owner = uuid.New()
	outsider.call(t, &link, 403)
	f.call(t, &link, 204)
	link.Project = &f.other
	link.Expected = 2
	link.Request = uuid.New()
	f.call(t, &link, 204)
	link.Project = &f.p
	link.ID = second
	link.Expected = 1
	link.Request = uuid.New()
	link.Summary = "second"
	f.call(t, &link, 204)
	if strings.Count(f.overview(t, f.p), `"verification"`) != 2 {
		t.Fatal("missing second link")
	}
	f.call(t, &wishCommand{ID: first, Request: uuid.New(), Expected: 3, Action: "revoke", Project: &f.p}, 204)
	a, b := f.overview(t, f.p), f.overview(t, f.other)
	if strings.Contains(a, `"first"`) || !strings.Contains(a, `"second"`) || !strings.Contains(b, `"first"`) || !strings.Contains(f.call(t, nil, 200), `"revoke"`) {
		t.Fatal("unrelated link or history lost")
	}
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT true FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id=$3`, ws, f.p, ticket).Scan(&exists); err != nil || !exists {
		t.Fatal("ticket lost")
	}
}
