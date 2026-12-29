package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/localgit"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/compat"
)

const kitDir = "/memory/library.git"

func kitStorage() bool {
	return compat.Getenv("WUMODE_MEMORY_KIT") == "1" && compat.Getenv("WUMODE_MEMORY_GIT_DIR") == kitDir && compat.Getenv("WUMODE_MEMORY_REPOSITORY_ID") == "" && compat.Getenv("WUMODE_MEMORY_BRANCH") == ""
}

func checkKitLibrary(ctx context.Context, create bool) error {
	if !kitStorage() {
		return localgit.ErrSource
	}
	return localgit.CheckKit(ctx, kitDir, create)
}

// Project creation has committed. Reconciliation is retryable on startup or
// the next poll, without reporting the project itself as failed.
func (s *ownerServer) registerKitProjects(ctx context.Context) {
	if !kitStorage() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := s.finishMemory(ctx); err != nil {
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
