package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/migrations"
)

func TestReconcileParents(t *testing.T) {
	dsn := os.Getenv("WUMODE_TEST_POSTGRES")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx, stop := context.WithTimeout(t.Context(), 90*time.Second)
	defer stop()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid test configuration")
	}
	schema := "owner_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	must(err)
	defer pool.Close()
	_, err = pool.Exec(ctx, "CREATE SCHEMA "+schema)
	must(err)
	defer func() { _, err := pool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); must(err) }()
	sql := stdlib.OpenDBFromPool(pool)
	defer sql.Close()
	provider, err := migrations.Provider(sql)
	must(err)
	_, err = provider.Up(ctx)
	must(err)
	store := db.Owners{Pool: pool, Workspace: uuid.New()}
	w, p := store.Workspace, uuid.New()
	must(store.Bootstrap(ctx, uuid.NewString()))
	q := db.New(pool)
	_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: "REVIEW", Name: "Review", DefaultTicketType: "general"})
	must(err)
	exec := func(sql string, args ...any) { t.Helper(); _, err := pool.Exec(ctx, sql, args...); must(err) }
	exec("INSERT INTO legacy_imports VALUES ($1,now(),repeat('0',64),'{}')", w)
	exec("INSERT INTO documents(workspace_id,project_id,id,kind,title,body) VALUES($1,$2,$2,'instruction','','')", w, p)
	exec(`INSERT INTO document_revisions SELECT $1,$2,$2,1,'','active instructions',encode(sha256(convert_to('active instructions','UTF8')),'hex'),id,'publish',now() FROM actors WHERE workspace_id=$1 AND role='owner'`, w, p)
	exec("UPDATE documents SET published=1 WHERE workspace_id=$1 AND project_id=$2", w, p)
	ordinal := 0
	record := func(kind string, id uuid.UUID, value any) {
		raw, err := json.Marshal(value)
		must(err)
		ordinal++
		exec(`INSERT INTO legacy_records VALUES($1,$2,$3,$4,$5::text::json,encode(sha256(convert_to($5,'UTF8')),'hex'))`, w, kind, ordinal, id.String(), string(raw))
	}
	makeDecision := func() db.ParentDecision {
		parent, child, result := uuid.New(), uuid.New(), uuid.New()
		exec("INSERT INTO ticket_work(workspace_id,project_id,id,state) VALUES($1,$2,$3,'in_progress'),($1,$2,$4,'done')", w, p, parent, child)
		record("tickets", parent, map[string]any{"project_id": p, "id": parent, "type": "general", "archived": false, "completion_gate": "work_completed", "definition": map[string]any{"acceptance": []any{map[string]any{"id": "AC-1", "required": true}}}})
		record("tickets", child, map[string]any{"project_id": p, "id": child, "task_version": 1, "current_completion_id": result, "attention": map[string]string{"kind": "none"}})
		record("completions", result, map[string]any{"ticket_id": child, "task_version": 1})
		exec("INSERT INTO legacy_ticket_links VALUES($1,$2,$3,$4)", w, p, child, parent)
		c, err := q.LiveContext(ctx, db.RemoteContextParams{WorkspaceID: w, ProjectID: p, ID: parent})
		must(err)
		return db.ParentDecision{ID: uuid.New(), Ticket: parent, Version: 1, Snapshot: c.SnapshotID, Source: "operator test", Evidence: map[string]string{"AC-1": "confirmed"}, Children: map[string]string{child.String(): result.String()}}
	}
	a, b := makeDecision(), makeDecision()
	bad := func(d db.ParentDecision) {
		t.Helper()
		if store.ReconcileParents(ctx, p, []db.ParentDecision{a, d}) == nil {
			t.Fatal("accepted invalid decision")
		}
		var count int
		must(pool.QueryRow(ctx, "SELECT count(*) FROM ticket_work WHERE state='in_progress'").Scan(&count))
		if count != 2 {
			t.Fatal("partial update")
		}
	}
	bad(a)
	stale := b
	stale.Version++
	bad(stale)
	stale = b
	stale.Snapshot = a.Snapshot
	bad(stale)
	stale = b
	stale.Children = a.Children
	bad(stale)
	stale = b
	stale.Evidence = nil
	bad(stale)
	stale = b
	stale.Source = ""
	bad(stale)
	exec("UPDATE ticket_work SET state='blocked' WHERE id IN (SELECT ticket_id FROM legacy_ticket_links WHERE parent_ticket_id=$1)", b.Ticket)
	bad(b)
	exec("UPDATE ticket_work SET state='done' WHERE state='blocked'")
	for range 2 {
		must(store.ReconcileParents(ctx, p, []db.ParentDecision{a, b}))
	}
	var n int
	must(pool.QueryRow(ctx, "SELECT count(*) FROM audit_events WHERE action='parent.owner_acceptance_reconciled'").Scan(&n))
	if n != 2 {
		t.Fatal("audit replay")
	}
	must(pool.QueryRow(ctx, "SELECT count(*) FROM ticket_work WHERE state='done' AND row_version=2").Scan(&n))
	if n != 2 {
		t.Fatal("wrong version")
	}
	root := makeDecision()
	exec("INSERT INTO legacy_ticket_links VALUES($1,$2,$3,$4)", w, p, a.Ticket, root.Ticket)
	root.Children[a.Ticket.String()] = a.ID.String()
	cancelled := uuid.New()
	exec("INSERT INTO ticket_work(workspace_id,project_id,id,state) VALUES($1,$2,$3,'cancelled')", w, p, cancelled)
	record("tickets", cancelled, map[string]any{"project_id": p, "id": cancelled, "state": "cancelled"})
	exec("INSERT INTO legacy_ticket_links VALUES($1,$2,$3,$4)", w, p, cancelled, root.Ticket)
	root.Children[cancelled.String()] = "cancelled"
	fresh, err := q.LiveContext(ctx, db.RemoteContextParams{WorkspaceID: w, ProjectID: p, ID: root.Ticket})
	must(err)
	if fresh.SnapshotID == root.Snapshot {
		t.Fatal("child membership missing from root snapshot")
	}
	root.Snapshot = fresh.SnapshotID
	if store.ReconcileParents(ctx, p, []db.ParentDecision{root}) == nil {
		t.Fatal("missing explicit exception")
	}
	root.Exceptions = map[string]string{cancelled.String(): "owner cancelled"}
	must(store.ReconcileParents(ctx, p, []db.ParentDecision{root}))
	a.Source = "changed"
	if store.ReconcileParents(ctx, p, []db.ParentDecision{a}) == nil {
		t.Fatal("changed replay")
	}
	if _, err = pool.Exec(ctx, "DELETE FROM imported_parent_acceptances"); err == nil {
		t.Fatal("deleted decisions")
	}
	if _, err = provider.DownTo(ctx, 17); err == nil {
		t.Fatal("discarded acceptances")
	}
}
