package main

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/githubapp"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/localgit"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/memorydir"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

func (s *ownerServer) configureLibrary() (*githubapp.MemorySource, error) {
	dir, id, branch := os.Getenv("WUMODE_MEMORY_GIT_DIR"), os.Getenv("WUMODE_MEMORY_REPOSITORY_ID"), os.Getenv("WUMODE_MEMORY_BRANCH")
	if root := os.Getenv("WUMODE_MEMORY_DIR"); root != "" {
		if dir != "" || id != "" || branch != "" || !filepath.IsAbs(root) || filepath.Dir(root) == root {
			return nil, errors.New("configure one absolute Memory directory without Git settings")
		}
		s.memoryDir = filepath.Clean(root)
		return nil, nil
	}
	if dir == "" {
		return configuredMemory(s.github, id, branch)
	}
	var repo int64
	if id != "" {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil || n <= 0 {
			return nil, localgit.ErrSource
		}
		repo = n
	}
	if branch == "" {
		branch = "main"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r, err := localgit.Open(ctx, dir, branch)
	if err != nil {
		return nil, err
	}
	s.localMemory = r
	return &githubapp.MemorySource{RepositoryID: repo, Branch: branch}, nil
}

var errMemoryLag = errors.New("memory index pending")

// Distinguish a known newer source from an unavailable source. Neither is
// an identity failure and neither may serve an old copy as the current head.
func (s *ownerServer) memoryReadiness(ctx context.Context, index db.MemoryIndex) error {
	if s.memoryDir != "" {
		var pending bool
		if e := index.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM memory_actions WHERE workspace_id=$1 AND file_intent IS NOT NULL)", index.Workspace).Scan(&pending); e != nil || pending {
			return errMemoryLag
		}
		tree, e := memorydir.Scan(ctx, s.memoryDir)
		if e != nil {
			return db.ErrMemoryUnavailable
		}
		active, e := index.Active(ctx)
		if e != nil || active.CommitSha != tree.Commit() {
			return errMemoryLag
		}
		return nil
	}
	var head string
	err := index.Pool.QueryRow(ctx, "SELECT head FROM memory_local_refs WHERE workspace_id=$1 AND source_id=$2", index.Workspace, index.Source).Scan(&head)
	if s.localMemory == nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return db.ErrMemoryUnavailable
		}
	} else {
		if err != nil {
			return db.ErrMemoryUnavailable
		}
		tip, err := s.localMemory.Head(ctx)
		if err != nil {
			return db.ErrMemoryUnavailable
		}
		if tip != head {
			return errMemoryLag
		}
	}
	active, err := db.New(index.Pool).MemoryActiveSnapshot(ctx, db.MemoryActiveSnapshotParams{WorkspaceID: index.Workspace, SourceID: index.Source})
	if errors.Is(err, pgx.ErrNoRows) {
		var target bool
		if err = index.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM memory_source_state WHERE workspace_id=$1 AND source_id=$2)", index.Workspace, index.Source).Scan(&target); err == nil && target {
			return errMemoryLag
		}
		return db.ErrMemoryUnavailable
	}
	if err != nil {
		return db.ErrMemoryUnavailable
	}
	if head != "" && active.CommitSha != head {
		return errMemoryLag
	}
	return nil
}

// Only recover an existing binding. Startup never selects a new source or
// unfreezes one. Re-read the managed ref under the same lock as normal writes.
func (s *ownerServer) resumeLocalMemory(parent context.Context) error {
	if s.memoryDir != "" {
		return s.pollLocalMemory(parent)
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	var bound bool
	if err := s.store.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM memory_local_refs WHERE workspace_id=$1)", s.store.Workspace).Scan(&bound); err != nil || !bound {
		return err
	}
	return s.finishMemory(ctx)
}

func (s *ownerServer) finishMemory(ctx context.Context) error { return s.localAdmin(ctx, "reconcile") }
func (s *ownerServer) localAdmin(ctx context.Context, action string) error {
	repo, src := s.localMemory, s.memorySource
	if repo == nil || src == nil {
		return localgit.ErrSource
	}
	if action == "memory-status" {
		return nil
	}
	idx := s.store.MemoryIndex(src.RepositoryID, src.Branch)
	w := s.store.Workspace
	return pgx.BeginFunc(ctx, s.store.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 451))", w.String()); err != nil {
			return err
		}
		tip, err := repo.Head(ctx)
		if err != nil {
			return err
		}
		var base, head string
		var writable bool
		var bound uuid.UUID
		err = tx.QueryRow(ctx, "SELECT baseline,head,source_id,writable FROM memory_local_refs WHERE workspace_id=$1", w).Scan(&base, &head, &bound, &writable)
		fresh := errors.Is(err, pgx.ErrNoRows)
		if !fresh && err != nil {
			return err
		}
		if !fresh && bound != idx.Source {
			return localgit.ErrSource
		}
		if action == "memory-kit-bind" {
			if !kitStorage() || (!fresh && !writable) {
				return localgit.ErrSource
			}
			action = "reconcile"
			if fresh {
				// Do not re-enable a deliberately rolled-back binding.
				var used bool
				if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM memory_source_state WHERE workspace_id=$1 AND active_snapshot IS NOT NULL)", w).Scan(&used); err != nil || used {
					return localgit.ErrSource
				}
				action = "memory-local-enable"
			}
		}
		if fresh {
			if action != "memory-local-enable" {
				return localgit.ErrSource
			}
			// A migrated repository must first match the currently published source.
			if src.RepositoryID > 0 {
				active, e := idx.Active(ctx)
				if e != nil || active.CommitSha != tip {
					return localgit.ErrSource
				}
			}
			head = tip
			base = tip
		}
		var pending, parent string
		err = tx.QueryRow(ctx, "SELECT parent,commit_sha FROM memory_writes WHERE workspace_id=$1 AND state='pending'", w).Scan(&parent, &pending)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if pending != "" {
			if fresh || head != parent {
				return localgit.ErrSource
			}
			if err = repo.Publish(ctx, parent, pending); err != nil {
				return err
			}
			head = pending
		} else if tip != head {
			// A local edit has no pending lesson receipt. Only reconcile a
			// fast-forward of an existing writable binding, under the writer lock.
			if !writable || (action != "memory-sync" && action != "reconcile") {
				return localgit.ErrSource
			}
			if err = repo.CheckAdvance(ctx, head, tip); err != nil {
				return err
			}
			head = tip
		}
		// Never advance past a pending receipt until it has been indexed.
		if writable && pending == "" && action == "reconcile" && kitStorage() {
			missing, checkErr := s.kitMissing(ctx, idx)
			if checkErr == nil && missing {
				head, err = s.kitAdvance(ctx, tx, head)
				if err != nil {
					return err
				}
			}
		}
		active, e := idx.Active(ctx)
		if e != nil || active.CommitSha != head || action == "memory-rebuild" || action == "memory-sync" || fresh {
			if err = idx.Sync(ctx, src.RepositoryID, src.Branch, func(ctx context.Context) (string, error) {
				actual, e := repo.Head(ctx)
				if e != nil || actual != head {
					return "", localgit.ErrSource
				}
				return actual, nil
			}, repo.Tree, action == "memory-rebuild"); err != nil {
				return err
			}
		}
		if actual, e := repo.Head(ctx); e != nil || actual != head {
			return localgit.ErrSource
		}
		if pending != "" {
			if _, err = tx.Exec(ctx, "UPDATE memory_writes SET state='indexed' WHERE workspace_id=$1 AND commit_sha=$2", w, pending); err != nil {
				return err
			}
		}
		switch action {
		case "memory-local-rollback":
			if head != base {
				// Keep the entire chain readable in the restored local copy. Never put
				// the older remote back in service when it cannot supply the new head.
				_, err = tx.Exec(ctx, "UPDATE memory_local_refs SET writable=false,head=$2 WHERE workspace_id=$1", w, head)
				return err
			}
			_, err = tx.Exec(ctx, "DELETE FROM memory_local_refs WHERE workspace_id=$1", w)
		case "memory-local-enable", "memory-local-freeze":
			_, err = tx.Exec(ctx, `INSERT INTO memory_local_refs(workspace_id,source_id,baseline,head,writable) VALUES($1,$2,$3,$4,$5)
     ON CONFLICT(workspace_id) DO UPDATE SET head=$4,writable=$5`, w, idx.Source, base, head, action == "memory-local-enable")
		default:
			_, err = tx.Exec(ctx, "UPDATE memory_local_refs SET head=$2 WHERE workspace_id=$1", w, head)
		}
		return err
	})
}
func (m *workSession) validateCommit(sha string) error {
	if m.memoryDir != "" {
		if m.intent == nil || m.intent.Target != sha {
			return conflictMemory
		}
		return nil
	}
	tree, err := m.localMemory.Tree(m.ctx, sha)
	if err != nil {
		return err
	}
	ids, err := db.QueryRows(m.ctx, m.tx, pgx.RowTo[string], "SELECT id::text FROM projects WHERE workspace_id=$1", m.ws)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, id := range ids {
		known[id] = true
	}
	_, err = knowledge.LoadCorpus(m.ctx, tree, func(id string) bool { return known[id] }, knowledge.CorpusLimit)
	return err
}

// Avoid a full sync (and a new generation) when the branch is unchanged.
func (s *ownerServer) pollLocalMemory(ctx context.Context) error {
	if s.memoryDir != "" {
		return s.reconcileDirectory(ctx, false)
	}
	progress, err := s.localProgress(ctx)
	if err != nil {
		return err
	}
	if !progress.Writable {
		return nil
	}
	if progress.Head == progress.GitHead && progress.Pending == "" {
		if !kitStorage() {
			return nil
		}
		missing, e := s.kitMissing(ctx, s.store.MemoryIndex(0, "main"))
		if e == nil && !missing {
			return nil
		}
	}
	return s.finishMemory(ctx)
}

func (s *ownerServer) watchLocalMemory(ctx context.Context) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	warned := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			attempt, cancel := context.WithTimeout(ctx, 10*time.Minute)
			err := s.pollLocalMemory(attempt)
			cancel()
			if err != nil && !warned {
				slog.Warn("local Memory not reconciled; inspect memory-status and run memory-sync")
			}
			warned = err != nil
		}
	}
}

func (s *ownerServer) hasLibrary() bool { return s.memoryDir != "" || s.memorySource != nil }
func (s *ownerServer) libraryIndex() db.MemoryIndex {
	if s.memoryDir != "" {
		return s.store.DirectoryIndex(s.memoryDir)
	}
	return s.store.MemoryIndex(s.memorySource.RepositoryID, s.memorySource.Branch)
}
func (s *ownerServer) describeLibrary(out memoryResult, v *db.MemoryView) {
	if s.memoryDir == "" {
		out["commit"] = v.Commit
		return
	}
	out["source"] = "directory"
	out["directory_id"] = s.libraryIndex().Source
	out["version"] = v.Commit
	out["index_state"] = "ready"
}
