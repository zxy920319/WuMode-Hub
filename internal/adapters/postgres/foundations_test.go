package postgres

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
	"github.com/zxy920319/WuMode-Hub/migrations"
)

func TestFoundations(t *testing.T) {
	ctx, pool := isolatedPool(t)
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	provider, err := migrations.Provider(sqlDB)
	check(t, err)
	_, err = provider.Up(ctx)
	check(t, err)
	q := New(pool)
	w, owner, p, other, ins, shared := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	check(t, q.CreateWorkspace(ctx, w))
	_, err = q.CreateActor(ctx, CreateActorParams{WorkspaceID: w, ID: owner, Role: "owner"})
	check(t, err)
	for key, id := range map[string]uuid.UUID{"SEARCH": p, "ORG": other} {
		_, err = q.CreateProject(ctx, CreateProjectParams{WorkspaceID: w, ID: id, ProjectKey: key, Name: key, DefaultTicketType: "general"})
		check(t, err)
	}
	read := func(status string) knowledge.Foundations {
		t.Helper()
		raw, err := q.Foundations(ctx, w, p, uuid.Nil)
		check(t, err)
		var f knowledge.Foundations
		check(t, json.Unmarshal(raw, &f))
		if f.Status != status || f.Project != p.String() || strings.Contains(string(raw), "private") {
			t.Fatalf("unexpected view %s", raw)
		}
		return f
	}
	read("unconfigured")
	for _, pair := range [][2]uuid.UUID{{p, ins}, {other, shared}} {
		_, err = q.CreateDocument(ctx, CreateDocumentParams{WorkspaceID: w, ProjectID: pair[0], ID: pair[1], Kind: "instruction", Body: "private legacy text"})
		check(t, err)
	}
	read("unconfigured")
	publish := func(project, doc uuid.UUID, v int64) {
		t.Helper()
		_, err := q.Publish(ctx, PublishParams{WorkspaceID: w, ProjectID: project, ID: doc, ActorID: owner, RowVersion: v, ChangeNote: "reviewed"})
		check(t, err)
	}
	publish(p, ins, 1)
	if f := read("available"); len(f.Review) != 1 || f.Sources[0].Revision != 1 || f.Sources[0].Format != "plain_text" {
		t.Fatal(f)
	}
	draft := func(project, doc uuid.UUID, v int64, body string) error {
		_, err := q.SaveDraft(ctx, SaveDraftParams{WorkspaceID: w, ProjectID: project, ID: doc, RowVersion: v, Body: body})
		return err
	}
	guide := func(scope, value string) string {
		return "private preface\n```wumode-foundations\n" + `{"audience":"editors","rules":[{"scope":"` + scope + `","decision":"release","value":"` + value + `"}]}` + "\n```"
	}
	check(t, draft(p, ins, 2, guide("web", "manual")))
	if err := draft(p, ins, 2, "stale"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal(err)
	}
	if f := read("available"); f.Sources[0].Guide != nil {
		t.Fatal("draft visible")
	}
	publish(p, ins, 3)
	if f := read("available"); f.Sources[0].Revision != 2 || f.Sources[0].Guide.Rules[0].Value != "manual" {
		t.Fatal(f)
	}
	check(t, draft(other, shared, 1, guide("project", "review")))
	publish(other, shared, 2)
	if _, err = q.Foundations(ctx, w, p, shared); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("foreign selection")
	}
	if _, err = q.Foundations(ctx, uuid.New(), p, uuid.Nil); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("foreign workspace")
	}
	_, err = pool.Exec(ctx, `INSERT INTO project_charters(workspace_id,project_id,slot,version,request_id,actor_id,source_project,document_id,revision,reason) VALUES($1,$2,'inherited',1,$3,$4,$5,$6,1,'adopted')`, w, p, uuid.New(), owner, other, shared)
	check(t, err)
	check(t, draft(other, shared, 3, guide("project", "private")))
	publish(other, shared, 4)
	f := read("conflict")
	if len(f.Conflicts) != 1 || f.Conflicts[0].Scope != "web" || f.Conflicts[0].Decision != "release" || len(f.Conflicts[0].Sources) != 2 || f.Sources[0].Revision != 1 || f.Sources[0].Adoption != 1 || f.Sources[0].Project != other.String() {
		t.Fatal(f)
	}
	old, err := q.GetRevision(ctx, GetRevisionParams{WorkspaceID: w, ProjectID: p, DocumentID: ins, Revision: 1})
	check(t, err)
	check(t, draft(p, ins, 4, old.Body))
	publish(p, ins, 5)
	if f = read("available"); f.Sources[1].Revision != 3 || f.Sources[1].Digest != old.BodySha256 {
		t.Fatal(f)
	}
	if _, err = q.GetRevision(ctx, GetRevisionParams{WorkspaceID: w, ProjectID: p, DocumentID: ins, Revision: 2}); err != nil {
		t.Fatal(err)
	}
	stage := func(name string) string {
		return "```wumode-foundations\n" + `{"objective":{"phase":"` + name + `","outcome":"Fewer failed imports"}}` + "\n```"
	}
	check(t, draft(p, ins, 6, stage("pilot")))
	publish(p, ins, 7)
	first := read("available").Sources[1]
	if first.Guide.Objective.Phase != "pilot" {
		t.Fatal(first)
	}
	check(t, draft(p, ins, 8, stage("rollout")))
	if read("available").Sources[1].Guide.Objective.Phase != "pilot" {
		t.Fatal("unpublished phase")
	}
	publish(p, ins, 9)
	if next := read("available").Sources[1]; next.Guide.Objective.Phase != "rollout" || next.Revision != first.Revision+1 {
		t.Fatal(next)
	}
	prev, err := q.GetRevision(ctx, GetRevisionParams{WorkspaceID: w, ProjectID: p, DocumentID: ins, Revision: first.Revision})
	check(t, err)
	if prev.Body != stage("pilot") || prev.BodySha256 != first.Digest {
		t.Fatal("lost prior phase")
	}
}
