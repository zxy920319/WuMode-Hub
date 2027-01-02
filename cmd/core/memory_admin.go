package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/memorydir"
	"os"
	"time"

	"github.com/zxy920319/WuMode-Hub/internal/adapters/githubapp"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
)

// Local service administration only. Requires the owner database and GitHub
// installation configuration. Never exposed as an Agent read operation.
func memoryAdmin(parent context.Context, action string) error {
	ctx, cancel := context.WithTimeout(parent, 10*time.Minute)
	defer cancel()
	store, err := ownerStore(ctx)
	if err != nil {
		return err
	}
	defer store.Pool.Close()
	app, err := configuredApp(os.Getenv("WUMODE_GITHUB_APP_FILE"))
	if err != nil {
		return err
	}
	server := ownerServer{store: store, github: app}
	cfg, err := server.configureLibrary()
	if err == nil && server.memoryDir != "" {
		idx := server.libraryIndex()
		switch action {
		case "memory-kit-bind":
			if !kitStorage() {
				return badMemory
			}
			return server.reconcileDirectory(ctx, false)
		case "memory-sync", "memory-rebuild":
			if err = server.reconcileDirectory(ctx, action == "memory-rebuild"); err != nil {
				return err
			}
		case "memory-status":
		default:
			return githubapp.ErrInvalid
		}
		status, e := idx.Status(ctx)
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"source": "directory", "directory_id": idx.Source, "ready": server.memoryReadiness(ctx, idx) == nil, "index": status})
	}
	if err != nil || cfg == nil {
		return githubapp.ErrInvalid
	}
	index := store.MemoryIndex(cfg.RepositoryID, cfg.Branch)
	server.memorySource = cfg
	if server.localMemory != nil {
		if err = server.localAdmin(ctx, action); err != nil {
			return err
		}
	} else if action != "memory-status" {
		if action != "memory-sync" && action != "memory-rebuild" {
			return githubapp.ErrInvalid
		}
		var managed bool
		if err = store.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM memory_local_refs WHERE workspace_id=$1)", store.Workspace).Scan(&managed); err != nil || managed {
			return githubapp.ErrInvalid
		}
		err = index.Sync(ctx, cfg.RepositoryID, cfg.Branch,
			func(ctx context.Context) (string, error) { return app.MemoryTip(ctx, *cfg) },
			func(ctx context.Context, sha string) (knowledge.Manifest, error) {
				return app.OpenMemoryTree(ctx, cfg.RepositoryID, sha)
			},
			action == "memory-rebuild")
		if err != nil {
			return err
		}
	}
	status, err := index.Status(ctx)
	if err != nil {
		return err
	}
	if server.localMemory != nil {
		local, err := server.localProgress(ctx)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"Local": local, "Index": status})
	}
	return json.NewEncoder(os.Stdout).Encode(status)
}

type localProgress struct {
	Baseline, Head, GitHead, Pending string
	PendingSeconds                   int64
	Writable                         bool
}

func (s *ownerServer) localProgress(ctx context.Context) (localProgress, error) {
	var p localProgress
	head, err := s.localMemory.Head(ctx)
	if err != nil {
		return p, err
	}
	p.GitHead = head
	idx := s.store.MemoryIndex(s.memorySource.RepositoryID, s.memorySource.Branch)
	err = s.store.Pool.QueryRow(ctx, `SELECT r.baseline,r.head,r.writable,coalesce(w.commit_sha,''),
       coalesce(greatest(0,floor(extract(epoch from clock_timestamp()-w.created_at)))::bigint,0)
       FROM memory_local_refs r LEFT JOIN memory_writes w ON w.workspace_id=r.workspace_id AND w.state='pending'
       WHERE r.workspace_id=$1 AND r.source_id=$2`, s.store.Workspace, idx.Source).Scan(&p.Baseline, &p.Head, &p.Writable, &p.Pending, &p.PendingSeconds)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, nil
	}
	return p, err
}

func memoryBudget(parent context.Context, commit string) error {
	ctx, cancel := context.WithTimeout(parent, time.Minute)
	defer cancel()
	app, err := configuredApp(os.Getenv("WUMODE_GITHUB_APP_FILE"))
	if err != nil {
		return err
	}
	server := ownerServer{github: app}
	cfg, err := server.configureLibrary()
	if err == nil && server.memoryDir != "" {
		tree, e := memorydir.Scan(ctx, server.memoryDir)
		if e != nil {
			return e
		}
		if commit != "" && commit != tree.Commit() {
			return githubapp.ErrInvalid
		}
		report, e := knowledge.MeasureInput(tree)
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(report)
	}
	if err != nil || cfg == nil {
		return githubapp.ErrInvalid
	}
	if commit == "" {
		if server.localMemory != nil {
			commit, err = server.localMemory.Head(ctx)
		} else {
			commit, err = app.MemoryTip(ctx, *cfg)
		}
		if err != nil {
			return err
		}
	}
	var tree knowledge.Manifest
	if server.localMemory != nil {
		tree, err = server.localMemory.Tree(ctx, commit)
	} else {
		tree, err = app.OpenMemoryTree(ctx, cfg.RepositoryID, commit)
	}
	if err != nil {
		return err
	}
	sized, ok := tree.(knowledge.SizedManifest)
	if !ok {
		return githubapp.ErrInvalid
	}
	report, err := knowledge.MeasureInput(sized)
	if err != nil && !errors.Is(err, knowledge.ErrCorpusBudget) {
		return err
	}
	if e := json.NewEncoder(os.Stdout).Encode(report); e != nil {
		return e
	}
	return err
}
