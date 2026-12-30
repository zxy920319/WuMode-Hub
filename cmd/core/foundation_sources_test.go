package main

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/compat"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
)

func TestSharedCharterAlias(t *testing.T) {
	v := &db.MemoryView{Documents: map[string]knowledge.Document{compat.LegacyCharterDocument: {SpaceID: compat.LegacyCharterSpace, Scope: "space"}}}
	if sharedCharter(v).Document != compat.CharterDocument {
		t.Fatal("lost old identity")
	}
	v.Documents[compat.LegacyCharterDocument] = knowledge.Document{Scope: "project"}
	if sharedCharter(v).Status != "unconfigured" {
		t.Fatal("private doc passed as shared")
	}
}

func TestProjectFoundationsLifecycle(t *testing.T) {
	ctx, w := context.Background(), uuid.New()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	h := &ownerServer{store: db.Owners{Pool: migratedTestPool(t), Workspace: w}}
	must(h.store.Bootstrap(ctx, uuid.NewString()))
	src, snap := seedCharterSpace(t, ctx, h)
	pool := h.store.Pool
	q := db.New(pool)
	exec := func(sql string, args ...any) { t.Helper(); _, err := pool.Exec(ctx, sql, args...); must(err) }
	var owner uuid.UUID
	must(pool.QueryRow(ctx, "SELECT id FROM actors WHERE workspace_id=$1 AND role='owner'", w).Scan(&owner))
	a, b, pin, missing, doc := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for i, id := range []uuid.UUID{a, b, pin, missing} {
		_, err := q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: id, ProjectKey: fmt.Sprintf("PF%d", i), Name: fmt.Sprintf("Sample %d", i), DefaultTicketType: "general"})
		must(err)
		exec("INSERT INTO memory_projects VALUES($1,$2,$3,$4,'{}')", w, snap, id, id.String())
		if i < 2 {
			exec("INSERT INTO memory_memberships VALUES($1,$2,$3,'witchup')", w, snap, id)
		}
	}
	rule := func(val string) string {
		return "```wumode-foundations\n" + `{"rules":[{"decision":"handoff","scope":"project","value":"` + val + `"}]}` + "\n```"
	}
	exec("INSERT INTO documents(workspace_id,project_id,id,kind,title,body) VALUES($1,$2,$3,'spec','Charter',$4)", w, a, doc, rule("manual"))
	publish := func(id uuid.UUID, version int64) {
		_, err := q.Publish(ctx, db.PublishParams{WorkspaceID: w, ProjectID: a, ID: id, RowVersion: version, ActorID: owner, ChangeNote: "isolated"})
		must(err)
	}
	publish(doc, 1)
	body, _ := json.Marshal(charterSource{Project: a, Doc: doc, Space: "witchup", Revision: 1})
	must(h.adopt(ctx, owner, panelCommand{ID: uuid.New(), Project: a, Body: string(body), Note: "All members"}))
	exec("INSERT INTO project_charters(workspace_id,project_id,slot,version,request_id,actor_id,source_project,document_id,revision,reason) VALUES($1,$2,'inherited',1,$3,$4,$5,$6,1,'fixed')", w, pin, uuid.New(), owner, a, doc)
	read := func(p uuid.UUID) knowledge.Foundations {
		spec := uuid.Nil
		if p == a {
			spec = doc
		}
		raw, err := q.ProjectFoundations(ctx, w, p, spec, uuid.Nil, src, nil)
		must(err)
		var f knowledge.Foundations
		must(json.Unmarshal(raw, &f))
		return f
	}
	check := func(rev int64, value string) {
		for _, id := range []uuid.UUID{a, b, pin, missing} {
			f := read(id)
			if id == missing {
				if len(f.Sources) != 0 {
					t.Fatal("cross-project leak")
				}
				continue
			}
			if len(f.Sources) != 1 {
				t.Fatalf("source count %s %+v", id, f)
			}
			s := f.Sources[0]
			if id == pin {
				if !s.Fixed || s.Revision != 1 || s.Guide.Rules[0].Value != "manual" {
					t.Fatal("pin moved")
				}
				continue
			}
			if s.Fixed || len(s.Spaces) != 1 || s.Revision != rev || s.Guide.Rules[0].Value != value {
				t.Fatalf("follow %+v", s)
			}
		}
	}
	check(1, "manual")
	edit := func(value string) {
		exec("UPDATE documents SET body=$1,row_version=row_version+1 WHERE id=$2", rule(value), doc)
	}
	edit("preview")
	check(1, "manual")
	publish(doc, 3)
	check(2, "preview")
	edit("manual")
	publish(doc, 5)
	check(3, "manual")
	local := uuid.New()
	_, err := q.CreateDocument(ctx, db.CreateDocumentParams{WorkspaceID: w, ProjectID: a, ID: local, Kind: "instruction", Body: rule("automatic")})
	must(err)
	publish(local, 1)
	if f := read(a); f.Status != "conflict" || len(f.Sources) != 2 || len(read(b).Sources) != 1 {
		t.Fatal("lost local difference", f)
	}
	// Membership alone must not grant an unadopted rule.
	exec("INSERT INTO memory_spaces VALUES($1,$2,'second','Second','')", w, snap)
	for _, id := range []uuid.UUID{a, b} {
		exec("INSERT INTO memory_memberships VALUES($1,$2,$3,'second')", w, snap, id)
	}
	if len(read(b).Sources) != 1 {
		t.Fatal("membership adopted a rule")
	}
	second := uuid.New()
	exec("INSERT INTO documents(workspace_id,project_id,id,kind,title,body) VALUES($1,$2,$3,'spec','Second',$4)", w, a, second, rule("review"))
	publish(second, 1)
	secondBody, _ := json.Marshal(charterSource{Project: a, Doc: second, Space: "second", Revision: 1})
	must(h.adopt(ctx, owner, panelCommand{ID: uuid.New(), Project: a, Body: string(secondBody), Note: "Review only"}))
	if f := read(b); len(f.Sources) != 2 || len(f.Conflicts) != 1 || f.Conflicts[0].Decision != "handoff" {
		t.Fatal(f)
	}
	exec("DELETE FROM memory_memberships WHERE snapshot_id=$1 AND project_id=$2", snap, b)
	if len(read(b).Sources) != 0 {
		t.Fatal("stale membership")
	}
}
