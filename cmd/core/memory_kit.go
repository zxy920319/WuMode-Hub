package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/memorydir"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
)

const kitDir = "/memory/library"

func kitStorage() bool {
	return os.Getenv("WUMODE_MEMORY_KIT") == "1" && os.Getenv("WUMODE_MEMORY_DIR") == kitDir && os.Getenv("WUMODE_MEMORY_GIT_DIR") == "" && os.Getenv("WUMODE_MEMORY_REPOSITORY_ID") == "" && os.Getenv("WUMODE_MEMORY_BRANCH") == ""
}

func checkKitLibrary(ctx context.Context, create bool) error {
	if !kitStorage() {
		return badMemory
	}
	if create {
		if _, e := os.Lstat(kitDir); os.IsNotExist(e) {
			if _, e = os.Lstat(kitDir + ".git"); !os.IsNotExist(e) {
				return badMemory
			}
			return memorydir.Install(ctx, kitDir, nil)
		}
	}
	if _, e := memorydir.Scan(ctx, kitDir); e != nil {
		return e
	}
	probe, e := os.MkdirTemp(kitDir, ".probe-")
	if e != nil {
		return e
	}
	return os.Remove(probe)
}

// Project creation has committed. Reconciliation is retryable on startup or
// the next poll, without reporting the project itself as failed.
func (s *ownerServer) registerKitProjects(ctx context.Context) {
	if !kitStorage() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := s.reconcileDirectory(ctx, false); err != nil {
		slog.Warn("Memory registration pending. Check /core memory-status and the original memory volume")
	}
}

func (s *ownerServer) kitMissing(ctx context.Context, idx db.MemoryIndex) (bool, error) {
	active, err := idx.Active(ctx)
	if err != nil {
		return false, err
	}
	var missing bool
	err = idx.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM projects p WHERE workspace_id=$1
  AND NOT EXISTS(SELECT FROM memory_projects m WHERE m.workspace_id=p.workspace_id
  AND m.snapshot_id=$2 AND m.project_id=p.id))`, idx.Workspace, active.ID).Scan(&missing)
	return missing, err
}

func (s *ownerServer) kitAdvance(ctx context.Context, tx pgx.Tx, head string) (string, error) {
	ids, err := db.QueryRows(ctx, tx, pgx.RowTo[uuid.UUID], "SELECT id FROM projects WHERE workspace_id=$1 ORDER BY id", s.store.Workspace)
	if err != nil {
		return "", err
	}
	next, err := s.localMemory.Register(ctx, head, ids)
	if err != nil || next == head {
		return head, err
	}
	return next, s.localMemory.Publish(ctx, head, next)
}

func (s *ownerServer) prepareKitProjects(ctx context.Context, tx pgx.Tx) (bool, error) {
	w := s.store.Workspace
	ids, e := db.QueryRows(ctx, tx, pgx.RowTo[uuid.UUID], "SELECT id FROM projects WHERE workspace_id=$1 ORDER BY id", w)
	if e != nil || len(ids) == 0 {
		return false, e
	}
	tree, e := memorydir.Scan(ctx, s.memoryDir)
	if e != nil {
		return false, e
	}
	files, e := knowledge.MembershipFiles(ctx, tree, ids, uuid.Nil, nil)
	if e != nil || len(files) == 0 {
		return false, e
	}
	m := workSession{ownerServer: s, ctx: ctx, tx: tx, ws: w}
	if _, e = m.stageFiles(tree.Commit(), files); e != nil {
		return false, e
	}
	_, e = tx.Exec(ctx, `INSERT INTO memory_actions(workspace_id,scope_id,actor,request_id,digest,item,result,file_intent) VALUES($1,$2,$1,$3,'kit-register',$3,'{"Status":"pending_files"}',$4)`, w, ids[0], uuid.New(), m.intent)
	return true, e
}
