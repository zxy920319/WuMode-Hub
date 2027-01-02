package main

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/memorydir"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
)

func TestDirectoryKitOffline(t *testing.T) {
	ctx := t.Context()
	w, p := uuid.New(), uuid.New()
	s := ownerServer{store: db.Owners{Pool: migratedTestPool(t), Workspace: w}}
	t.Setenv("PATH", "")
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(s.store.Bootstrap(ctx, uuid.NewString()))
	dir := filepath.Join(t.TempDir(), "library")
	must(memorydir.Install(ctx, dir, nil))
	s.memoryDir = dir
	must(s.reconcileDirectory(ctx, false))
	_, e := db.New(s.store.Pool).CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: "KIT", Name: "kit", DefaultTicketType: "general"})
	must(e)
	must(pgx.BeginFunc(ctx, s.store.Pool, func(tx pgx.Tx) error {
		ok, e := s.prepareKitProjects(ctx, tx)
		if !ok && e == nil {
			t.Fatal("missing intent")
		}
		return e
	}))
	// Simulate exit after intent commit.
	s = ownerServer{store: s.store, memoryDir: dir}
	must(s.pollLocalMemory(ctx))
	must(s.memoryReadiness(ctx, s.libraryIndex()))
	active, e := s.libraryIndex().Active(ctx)
	must(e)
	asset := filepath.Join("data", "projects", p.String(), "测试 1.bin")
	must(os.WriteFile(filepath.Join(dir, asset), []byte{0, 255}, 0600))
	var buf bytes.Buffer
	if memorydir.Pack(ctx, dir, active.CommitSha, &buf) == nil {
		t.Fatal("stale attachment accepted")
	}
	must(s.pollLocalMemory(ctx))
	active, e = s.libraryIndex().Active(ctx)
	must(e)
	must(memorydir.Pack(ctx, dir, active.CommitSha, &buf))
	dest := filepath.Join(t.TempDir(), "library")
	if memorydir.Install(ctx, dest, bytes.NewReader(buf.Bytes()[:25])) == nil {
		t.Fatal("truncated")
	}
	must(memorydir.Install(ctx, dest, bytes.NewReader(buf.Bytes())))
	if memorydir.Install(ctx, dest, nil) == nil {
		t.Fatal("overwritten")
	}
	got, e := os.ReadFile(filepath.Join(dest, asset))
	must(e)
	restored, e := memorydir.Scan(ctx, dest)
	must(e)
	if !bytes.Equal(got, []byte{0, 255}) || restored.Commit() != active.CommitSha {
		t.Fatal("changed")
	}
}

func drillTransition(t *testing.T, old *ownerServer, caller workCaller, read memoryCommand, history []byte, bare, state string, projects ...uuid.UUID) {
	ctx := t.Context()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	w := old.store.Workspace
	schema := old.store.Pool.Config().ConnConfig.RuntimeParams["search_path"]
	if !strings.HasPrefix(schema, "core_test_") {
		t.Fatal("requires disposable schema")
	}
	dir := filepath.Join(t.TempDir(), "library")
	check := func() knowledge.Manifest {
		p, e := old.localProgress(ctx)
		must(e)
		st, e := old.libraryIndex().Status(ctx)
		must(e)
		if p.Writable || p.Pending != "" || p.Head != p.GitHead || st.Active != p.Head || st.Status != "succeeded" {
			t.Fatal(p, st)
		}
		tree, e := old.localMemory.ExportTree(ctx, p.Head)
		must(e)
		return tree
	}
	before, e := old.localProgress(ctx)
	must(e)
	status, e := old.libraryIndex().Status(ctx)
	must(e)
	preview, e := old.localMemory.ExportTree(ctx, before.Head)
	must(e)
	preflight, e := memorydir.Inspect(ctx, preview, dir)
	must(e)
	t.Logf("read-only preview source=%s target=%s active=%s writable=%t pending=%q bytes=%d/134217728 diff=%v", bare, dir, status.Active, before.Writable, before.Pending, preflight.Bytes, preflight.Changes)
	if before.Pending != "" || before.Head != before.GitHead || before.Head != status.Active {
		t.Fatal("unsettled source")
	}
	must(old.localAdmin(ctx, "memory-local-freeze"))
	tree := check()
	if tree.Commit() != preview.Commit() {
		t.Fatal("preflight stale")
	}
	report, e := memorydir.Inspect(ctx, tree, dir)
	must(e)
	t.Logf("frozen source=%s target=%s archive=%s managed bytes=%d paths=%d pending=0", bare, dir, report.Archive, report.Bytes, len(report.Source))
	backup := t.TempDir()
	must(os.CopyFS(filepath.Join(backup, "archive.git"), os.DirFS(bare)))
	must(os.CopyFS(filepath.Join(backup, "erasures"), os.DirFS(state)))
	must(os.WriteFile(filepath.Join(backup, "settings"), []byte("repository=42\nbranch=main\nworkspace="+w.String()+"\n"), 0600))
	tables := []string{"memory_actions", "memory_settings", "memory_writes", "memory_events", "memory_erasure_roots", "memory_local_refs", "personal_memory_versions"}
	testRestoreTables(t, schema, tables)
	stop, cancel := context.WithCancel(ctx)
	cancel()
	if memorydir.Export(stop, tree, dir) == nil {
		t.Fatal("ignored interruption")
	}
	must(memorydir.Export(ctx, check(), dir))
	must(memorydir.Export(ctx, check(), dir))
	after, e := memorydir.Inspect(ctx, tree, dir)
	must(e)
	if !maps.Equal(report.Source, after.Current) || len(after.Changes) > 0 {
		t.Fatal("raw mismatch")
	}
	next := ownerServer{store: old.store, memoryDir: dir}
	must(next.reconcileDirectory(ctx, false))
	active, e := next.libraryIndex().Active(ctx)
	must(e)
	for range 2 {
		must(pgx.BeginFunc(ctx, old.store.Pool, func(tx pgx.Tx) error {
			result, e := tx.Exec(ctx, "UPDATE memory_snapshots SET archive_commit=$3 WHERE workspace_id=$1 AND id=$2 AND (archive_commit IS NULL OR archive_commit=$3)", w, active.ID, tree.Commit())
			if e != nil {
				return e
			}
			if result.RowsAffected() != 1 {
				return errors.New("archive mapping changed")
			}
			type ref struct{ Commit, Path string }
			refs, e := db.QueryRows(ctx, tx, pgx.RowToStructByPos[ref], `SELECT w.commit_sha,w.path FROM memory_writes w JOIN memory_actions a ON (a.workspace_id,a.scope_id,a.actor,a.request_id)=(w.workspace_id,w.project_id,w.actor,w.request_id)
 WHERE w.workspace_id=$1 AND w.state='indexed' AND w.lesson_record IS NULL AND w.path LIKE '%/lessons/%.md' AND a.result->>'Operation' NOT IN ('archive','delete','withdraw_review')`, w)
			if e != nil {
				return e
			}
			for _, r := range refs {
				ver, e := old.localMemory.Tree(ctx, r.Commit)
				if e != nil {
					return e
				}
				b, e := ver.Read(ctx, r.Path, 128<<10)
				if e != nil {
					return e
				}
				if _, e = tx.Exec(ctx, "UPDATE memory_writes SET lesson_record=$3 WHERE workspace_id=$1 AND commit_sha=$2 AND lesson_record IS NULL", w, r.Commit, string(b)); e != nil {
					return e
				}
			}
			return nil
		}))
	}
	for _, p := range projects {
		for _, shared := range []bool{false, true} {
			view := func(s *ownerServer) map[string]string {
				v, e := s.libraryIndex().View(ctx, db.MemoryIdentity{Project: p}, shared)
				must(e)
				out := map[string]string{}
				for id, d := range v.Documents {
					out[id] = d.Path
				}
				return out
			}
			a, b := view(old), view(&next)
			if !maps.Equal(a, b) {
				t.Fatal("visibility changed", a, b)
			}
		}
	}
	got, e := next.runMemory(ctx, read, caller)
	must(e)
	if !bytes.Equal(got, history) {
		t.Fatal("revision history mismatch")
	}
	// Pre-write rollback: reuse the frozen binding, no database restoration.
	must(old.localAdmin(ctx, "memory-local-enable"))
	must(old.memoryReadiness(ctx, old.libraryIndex()))
	// Rehearse post-write reconciliation on a separate, disconnected copy.
	delta := filepath.Join(t.TempDir(), "stopped")
	must(os.CopyFS(delta, os.DirFS(dir)))
	path := filepath.Join(delta, "data", "projects", "demo")
	must(os.WriteFile(filepath.Join(path, "新增.md"), []byte("# 新增"), 0600))
	must(os.WriteFile(filepath.Join(path, "说明.md"), []byte("# 修改"), 0600))
	must(os.Remove(filepath.Join(path, "图 1.bin")))
	must(os.CopyFS(filepath.Join(backup, "delta"), os.DirFS(delta)))
	diff, e := memorydir.Inspect(ctx, tree, delta)
	must(e)
	if !errors.Is(memorydir.Export(ctx, tree, delta), memorydir.ErrConflict) || !maps.Equal(diff.Changes, map[string]string{"data/projects/demo/新增.md": "added", "data/projects/demo/说明.md": "modified", "data/projects/demo/图 1.bin": "missing"}) {
		t.Fatal(diff.Changes)
	}
	saved, e := memorydir.Inspect(ctx, tree, filepath.Join(backup, "delta"))
	must(e)
	if !maps.Equal(saved.Current, diff.Current) {
		t.Fatal("post-write delta lost")
	}
}
