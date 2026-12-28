package postgres

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
	"github.com/zxy920319/WuMode-Hub/migrations"
)

type automationFixture struct {
	ctx                               context.Context
	pool                              *pgxpool.Pool
	q                                 *Queries
	w, owner, p, b, prompt, combo, id uuid.UUID
	recipe                            a.Recipe
}

func setupAutomation(t *testing.T) automationFixture {
	ctx, pool := isolatedPool(t)
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	provider, err := migrations.Provider(sqlDB)
	check(t, err)
	_, err = provider.Up(ctx)
	check(t, err)
	q := New(pool)
	f := automationFixture{ctx: ctx, pool: pool, q: q, w: uuid.New(), owner: uuid.New(), p: uuid.New(), b: uuid.New(), prompt: uuid.New(), combo: uuid.New(), id: uuid.New()}
	check(t, q.CreateWorkspace(ctx, f.w))
	_, err = q.CreateActor(ctx, CreateActorParams{WorkspaceID: f.w, ID: f.owner, Role: "owner"})
	check(t, err)
	for key, id := range map[string]uuid.UUID{"ONE": f.p, "TWO": f.b} {
		_, err = q.CreateProject(ctx, CreateProjectParams{WorkspaceID: f.w, ID: id, ProjectKey: key, Name: key, DefaultTicketType: "general"})
		check(t, err)
		_, err = pool.Exec(ctx, `INSERT INTO board_properties(workspace_id,project_id,version,data) VALUES($1,$2,1,'{"Labels":[{"Name":"Done"},{"Name":"Planned"}],"Fields":[],"Values":{}}')`, f.w, id)
		check(t, err)
	}
	_, _, err = q.ChangePrompt(ctx, f.w, f.prompt, 0, "title", "original", false)
	check(t, err)
	_, _, err = q.ChangeCombo(ctx, f.w, f.combo, 0, "combo", []uuid.UUID{f.prompt}, false)
	check(t, err)
	f.recipe = a.Recipe{Title: "triage", Protocol: 1, Trigger: "invoke", DefaultLabel: "Done", Projects: map[string]a.Mapping{f.p.String(): {}, f.b.String(): {Label: "Planned"}}, Steps: []a.Operation{{Kind: "load", ID: "data"}, {Kind: "analyze", Input: "data", ID: "judge", Combo: f.combo}, {Kind: "label", ID: "mark", Input: "data", When: "judge"}}}
	return f
}
func (f automationFixture) definition(t *testing.T, kind string, v int64, id uuid.UUID, preview string) DefinitionView {
	t.Helper()
	in := DefinitionRequest{Kind: kind, ID: f.id, Version: v, Revision: id, Preview: preview}
	if kind == "draft" {
		in.Draft = &f.recipe
	}
	out, err := f.q.Definition(f.ctx, f.w, f.owner, in)
	check(t, err)
	return out
}
func (f automationFixture) publish(t *testing.T, v int64) DefinitionView {
	view := f.definition(t, "simulate", 0, uuid.Nil, "")
	return f.definition(t, "publish", v, uuid.Nil, view.Preview)
}
func (f automationFixture) activate(t *testing.T, id uuid.UUID) DefinitionView {
	view := f.definition(t, "simulate", 0, id, "")
	return f.definition(t, "select", view.Version, id, view.Preview)
}

func TestAutomationDefinition(t *testing.T) {
	f := setupAutomation(t)
	f.definition(t, "draft", 0, uuid.Nil, "")
	impact, err := f.q.Definition(f.ctx, f.w, f.owner, DefinitionRequest{Kind: "impact", ID: f.prompt})
	check(t, err)
	if len(impact.Impacts) != 1 || impact.Impacts[0] != f.id {
		t.Fatal(impact)
	}
	sim := f.definition(t, "simulate", 0, uuid.Nil, "")
	if sim.Parameters[f.p.String()].Label != "Done" || sim.Parameters[f.b.String()].Label != "Planned" {
		t.Fatal(sim)
	}
	v1 := f.publish(t, 1)
	if v1.Active != nil {
		t.Fatal("auto activation")
	}
	f.activate(t, v1.Revision)
	stale := f.definition(t, "simulate", 0, uuid.Nil, "")
	_, _, err = f.q.ChangePrompt(f.ctx, f.w, f.prompt, 1, "title", "edited", false)
	check(t, err)
	_, err = f.q.Definition(f.ctx, f.w, f.owner, DefinitionRequest{ID: f.id, Kind: "publish", Preview: stale.Preview, Version: 3})
	if DefinitionStatus(err) != 409 {
		t.Fatal("preview not invalidated", err)
	}
	v2 := f.publish(t, 3)
	f.activate(t, v2.Revision)
	for id, want := range map[uuid.UUID]string{v1.Revision: "original", v2.Revision: "edited"} {
		view := f.definition(t, "get", 0, id, "")
		if view.Snapshot.Sources["judge"].Prompts[0].Body != want || *view.Active != v2.Revision {
			t.Fatal(view)
		}
	}
	if *f.activate(t, v1.Revision).Active != v1.Revision {
		t.Fatal("rollback")
	}
	_, err = f.q.Definition(f.ctx, f.w, uuid.New(), DefinitionRequest{Kind: "get", ID: f.id, Revision: v1.Revision})
	if err == nil {
		t.Fatal("unprivileged read")
	}
	f.recipe.DefaultLabel = "missing"
	f.definition(t, "draft", 6, uuid.Nil, "")
	_, err = f.q.Definition(f.ctx, f.w, f.owner, DefinitionRequest{Kind: "simulate", ID: f.id})
	if DefinitionStatus(err) != 422 {
		t.Fatal("missing mapping", err)
	}
	if f.q.AutomationLabel(f.ctx, f.w, f.p, "missing") == nil {
		t.Fatal("created missing label")
	}
}
