package main

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/compat"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
)

func (s *ownerServer) charterSourceID() uuid.UUID {
	if s.memorySource == nil {
		return uuid.Nil
	}
	return s.store.MemoryIndex(s.memorySource.RepositoryID, s.memorySource.Branch).Source
}

// Project access covers adopted Hub publications. Memory has an independent
// grant. Only expose its reference; opening the document requires a fresh read.
func (s *ownerServer) foundationSources(ctx context.Context, who db.MemoryIdentity, permitted func() bool) (uuid.UUID, *knowledge.SharedReference) {
	if s.memorySource == nil {
		return uuid.Nil, nil
	}
	idx := s.store.MemoryIndex(s.memorySource.RepositoryID, s.memorySource.Branch)
	if s.localMemory == nil {
		return idx.Source, nil
	}
	state := func(code string) *knowledge.SharedReference { return &knowledge.SharedReference{Status: code} }
	if !permitted() {
		return idx.Source, state("not_visible")
	}
	if err := s.memoryReadiness(ctx, idx); err != nil {
		if errors.Is(err, errMemoryLag) {
			return uuid.Nil, state("index_changed")
		}
		return uuid.Nil, state("unavailable")
	}
	v, err := charterView(ctx, idx, who)
	if errors.Is(err, pgx.ErrNoRows) {
		return idx.Source, state("not_visible")
	}
	if err != nil {
		return uuid.Nil, state("unavailable")
	}
	return idx.Source, sharedCharter(v)
}

// A standalone Hub project need not have a Memory file. Only a charter
// lookup can treat this as an empty result, and only on a healthy index.
func charterView(ctx context.Context, idx db.MemoryIndex, who db.MemoryIdentity) (*db.MemoryView, error) {
	v, err := idx.View(ctx, who, true)
	if !errors.Is(err, pgx.ErrNoRows) {
		return v, err
	}
	active, e := idx.Active(ctx)
	if e != nil {
		return nil, e
	}
	var independent bool
	e = idx.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived)
 AND NOT EXISTS(SELECT FROM memory_writes WHERE workspace_id=$1 AND project_id=$2 AND state='pending')
 AND NOT EXISTS(SELECT FROM project_space_setup WHERE workspace_id=$1 AND project_id=$2)
 AND NOT EXISTS(SELECT FROM memory_projects WHERE workspace_id=$1 AND project_id=$2 AND snapshot_id=$3)`, idx.Workspace, who.Project, active.ID).Scan(&independent)
	if e != nil {
		return nil, e
	}
	if !independent {
		return nil, err
	}
	return &db.MemoryView{Workspace: idx.Workspace, Snapshot: active.ID, Commit: active.CommitSha}, nil
}

func sharedCharter(v *db.MemoryView) *knowledge.SharedReference {
	for _, id := range []string{compat.CharterDocument, compat.LegacyCharterDocument} {
		if doc, ok := v.Documents[id]; ok && doc.Scope == "space" && (doc.SpaceID == compat.CharterSpace || doc.SpaceID == compat.LegacyCharterSpace) {
			return &knowledge.SharedReference{Status: "verified", Document: compat.CharterDocument, Commit: v.Commit}
		}
	}
	return &knowledge.SharedReference{Status: "unconfigured"}
}

func (s *ownerServer) currentCharter(ctx context.Context, ref *knowledge.SharedReference) bool {
	if ref == nil || ref.Status != "verified" {
		return true
	}
	idx := s.store.MemoryIndex(s.memorySource.RepositoryID, s.memorySource.Branch)
	if s.memoryReadiness(ctx, idx) != nil {
		return false
	}
	active, err := idx.Active(ctx)
	return err == nil && active.CommitSha == ref.Commit
}
