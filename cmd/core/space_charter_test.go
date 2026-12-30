package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/githubapp"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"strings"
	"testing"
)

// Exercise a real start between adopting the charter and publishing its successor.
func spaceFixture(t *testing.T, ctx context.Context, h *ownerServer, member uuid.UUID) func(uuid.UUID) {
	t.Helper()
	pool, w := h.store.Pool, h.store.Workspace
	q := db.New(pool)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string, args ...any) { t.Helper(); _, err := pool.Exec(ctx, sql, args...); must(err) }
	var owner uuid.UUID
	must(pool.QueryRow(ctx, "SELECT id FROM actors WHERE workspace_id=$1 AND role='owner'", w).Scan(&owner))
	prev := h.memorySource
	src, snap := seedCharterSpace(t, ctx, h)
	doc := uuid.New()
	ids := []uuid.UUID{member}
	for i := 1; i <= 5; i++ {
		id := uuid.New()
		_, err := q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: id, ProjectKey: fmt.Sprintf("SPACE%d", i), Name: fmt.Sprintf("Space %d", i), DefaultTicketType: "general"})
		must(err)
		ids = append(ids, id)
	}
	join := func(id uuid.UUID) { exec("INSERT INTO memory_memberships VALUES($1,$2,$3,'witchup')", w, snap, id) }
	for i, id := range ids {
		exec("INSERT INTO memory_projects VALUES($1,$2,$3,$4,'{}')", w, snap, id, id.String())
		if i < 5 {
			join(id)
		}
	}
	p := ids[1]
	exec("INSERT INTO documents(workspace_id,project_id,id,kind,title,body) VALUES($1,$2,$3,'spec','Charter','Vault delivery without a ticket')", w, p, doc)
	publish := func(version int64) {
		_, err := q.Publish(ctx, db.PublishParams{WorkspaceID: w, ProjectID: p, ID: doc, RowVersion: version, ActorID: owner, ChangeNote: "clarify"})
		must(err)
	}
	publish(1)
	body, _ := json.Marshal(charterSource{Project: p, Doc: doc, Space: "witchup", Revision: 1})
	cmd := panelCommand{ID: uuid.New(), Project: p, Body: string(body), Note: "All members"}
	must(h.adopt(ctx, owner, cmd))
	must(h.adopt(ctx, owner, cmd))
	cmd.ID = uuid.New()
	must(h.adopt(ctx, owner, cmd))
	var n int
	must(pool.QueryRow(ctx, "SELECT count(*) FROM space_charters WHERE source_id=$1", src).Scan(&n))
	if n != 1 {
		t.Fatal("duplicate binding")
	}
	check := func(id uuid.UUID, want string) {
		o, err := h.overview(ctx, id)
		must(err)
		if !strings.Contains(string(o.Principles), want) {
			t.Fatalf("missing %s", want)
		}
	}
	exec("UPDATE documents SET body='M6 unaffected work continues',row_version=row_version+1 WHERE id=$1", doc)
	for _, id := range ids[:5] {
		check(id, "Vault delivery without a ticket")
	}
	check(ids[5], "[]")
	join(ids[5])
	check(ids[5], "Vault delivery without a ticket")
	return func(run uuid.UUID) {
		_, changed, err := h.spacePrinciples(ctx, member, &run)
		must(err)
		if changed {
			t.Fatal("unexpected initial difference")
		}
		publish(3)
		for _, id := range ids {
			check(id, "M6 unaffected work continues")
		}
		raw, err := h.withSpaceReview(ctx, member, &run, `{"ticket":{"definition":{"acceptance":[{"id":"AC-1"}]}}}`)
		must(err)
		if !strings.Contains(string(raw), `"charter_changed_since_start":true`) || !strings.Contains(string(raw), "preserve explicit human acceptance") {
			t.Fatal("review advice missing")
		}
		if !strings.Contains(string(raw), `"start_revision":1`) || !strings.Contains(string(raw), `"charter_review_candidates":["AC-1"]`) {
			t.Fatal("missing comparison", string(raw))
		}
		must(pool.QueryRow(ctx, "SELECT revision FROM execution_charters WHERE execution_id=$1", run).Scan(&n))
		if n != 1 {
			t.Fatal("start revision changed")
		}
		exec("DELETE FROM memory_memberships WHERE snapshot_id=$1 AND project_id=$2", snap, member)
		check(member, "[]")
		exec("UPDATE memory_source_state SET target_commit=repeat('c',40) WHERE source_id=$1", src)
		check(ids[2], "[]")
		h.memorySource = prev
	}
}

func seedCharterSpace(t *testing.T, ctx context.Context, h *ownerServer) (uuid.UUID, uuid.UUID) {
	w := h.store.Workspace
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.store.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	h.memorySource = &githubapp.MemorySource{RepositoryID: 923, Branch: "main"}
	src := h.store.MemoryIndex(923, "main").Source
	snap := uuid.New()
	exec("INSERT INTO memory_sources VALUES($1,$2,923,'main')", w, src)
	exec(`INSERT INTO memory_snapshots(workspace_id,source_id,id,commit_sha,config_digest,config,completed_at) VALUES($1,$2,$3,repeat('a',40),repeat('b',64),'{}',now())`, w, src, snap)
	exec(`INSERT INTO memory_source_state(workspace_id,source_id,active_snapshot,target_commit,target_config) VALUES($1,$2,$3,repeat('a',40),repeat('b',64))`, w, src, snap)
	exec("INSERT INTO memory_spaces VALUES($1,$2,'witchup','Witchup','')", w, snap)
	return src, snap
}

func TestCharterAdvice(t *testing.T) {
	task := json.RawMessage(`{"definition":{"acceptance":[{"text":"Vault 交付必须建票"},{"text":"M6 全部重新验收"}]}}`)
	doc := json.RawMessage(`[{"title":"产品宪章","revision":4,"body":"允许无票交付，无实质影响时继续工作。"}]`)
	hints := charterHints(task, doc)
	if len(hints) != 2 || !strings.Contains(hints[0], "v4") || !strings.Contains(hints[1], "保留明确人工验收") {
		t.Fatal(hints)
	}
	if len(charterHints(task, json.RawMessage("[]"))) != 0 {
		t.Fatal("unrelated advice")
	}
}
