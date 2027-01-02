package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/memorydir"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
)

type directoryIntent struct {
	Source uuid.UUID
	memorydir.Intent
}

func (m *workSession) stageFiles(base string, files map[string][]byte) (string, error) {
	tree, e := memorydir.Scan(m.ctx, m.memoryDir)
	if e != nil {
		return "", e
	}
	if tree.Commit() != base {
		return "", conflictMemory
	}
	next, e := tree.Candidate(files)
	if e != nil {
		return "", badMemory
	}
	ids, e := db.QueryRows(m.ctx, m.tx, pgx.RowTo[string], "SELECT id::text FROM projects WHERE workspace_id=$1", m.ws)
	if e != nil {
		return "", e
	}
	if _, e = knowledge.LoadCorpus(m.ctx, next, func(id string) bool { return slices.Contains(ids, id) }, knowledge.CorpusLimit); e != nil {
		return "", badMemory
	}
	plan, e := tree.Stage(m.memoryDir, next)
	if errors.Is(e, memorydir.ErrConflict) {
		return "", conflictMemory
	}
	if e != nil {
		return "", e
	}
	m.intent = &directoryIntent{m.libraryIndex().Source, plan}
	return plan.Target, nil
}

// The same workspace lock protects preparation, recovery and all directory
// publication paths. The transaction stores only the operation and digests.
func (s *ownerServer) reconcileDirectory(ctx context.Context, full bool) error {
	idx := s.libraryIndex()
	w := s.store.Workspace
	var deferred error
	var prepared bool
	err := pgx.BeginFunc(ctx, s.store.Pool, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,451))", w.String()); e != nil {
			return e
		}
		var plan directoryIntent
		var scope, actor, key uuid.UUID
		e := tx.QueryRow(ctx, `SELECT scope_id,actor,request_id,file_intent FROM memory_actions WHERE workspace_id=$1 AND file_intent IS NOT NULL FOR UPDATE`, w).Scan(&scope, &actor, &key, &plan)
		if errors.Is(e, pgx.ErrNoRows) {
			if kitStorage() {
				prepared, e = s.prepareKitProjects(ctx, tx)
				if e != nil || prepared {
					return e
				}
			}
			return idx.SyncDirectory(ctx, s.memoryDir, full)
		}
		if e != nil {
			return e
		}
		if plan.Source != idx.Source {
			return db.ErrMemoryUnavailable
		}
		status := "searchable"
		if e = plan.Apply(ctx, s.memoryDir); e != nil {
			deferred = e
			status = "pending_files"
			if errors.Is(e, memorydir.ErrConflict) || errors.Is(e, fs.ErrExist) {
				status = "conflict"
			}
		} else if e = idx.SyncDirectory(ctx, s.memoryDir, full); e != nil {
			deferred = e
			status = "saved_pending_index"
		} else if a, e := idx.Active(ctx); e != nil || a.CommitSha != plan.Target {
			deferred = memorydir.ErrConflict
			status = "conflict"
		}
		if status == "searchable" {
			if _, e = tx.Exec(ctx, "UPDATE memory_writes SET state='indexed' WHERE workspace_id=$1 AND project_id=$2 AND actor=$3 AND request_id=$4 AND state='pending'", w, scope, actor, key); e != nil {
				return e
			}
		}
		_, e = tx.Exec(ctx, `UPDATE memory_actions SET result=jsonb_set(result,'{Status}',to_jsonb($5::text)),file_intent=CASE WHEN $5='searchable' THEN NULL ELSE file_intent END WHERE workspace_id=$1 AND scope_id=$2 AND actor=$3 AND request_id=$4`, w, scope, actor, key, status)
		return e
	})
	if err != nil {
		return err
	}
	if prepared {
		return s.reconcileDirectory(ctx, full)
	}
	return deferred
}

func fileAction(action string) bool {
	switch action {
	case "file_preview", "file_import", "file_export", "file_list", "file_read", "file_create", "file_save", "file_move", "file_delete", "file_rescan":
		return true
	}
	return false
}

func notePath(slug, relative string) (string, error) {
	if !fs.ValidPath(relative) || !strings.HasSuffix(relative, ".md") || strings.ContainsAny(relative, "\\:\x00") || len(relative) > 1024 {
		return "", badMemory
	}
	for _, part := range strings.Split(relative, "/") {
		switch strings.ToLower(part) {
		case "lessons", "index.md", "project.md", "changelog.md":
			return "", deniedMemory
		}
		if strings.HasPrefix(part, ".") || strings.HasPrefix(part, "~") {
			return "", badMemory
		}
	}
	return "data/projects/" + slug + "/" + relative, nil
}

func (m *workSession) directoryAction(in memoryCommand) (any, error) {
	idx := m.libraryIndex()
	if in.Action == "file_rescan" {
		return map[string]any{"Operation": in.Action, "RequestID": in.RequestID, "Status": "requested"}, nil
	}
	if !readMemoryAction(in.Action) {
		tree, e := memorydir.Scan(m.ctx, m.memoryDir)
		if e != nil {
			return nil, e
		}
		if in.Version != tree.Commit() {
			return nil, conflictMemory
		}
	}
	if e := m.memoryReadiness(m.ctx, idx); e != nil {
		return nil, e
	}
	v, e := idx.View(m.ctx, db.MemoryIdentity{Project: m.scope, Device: m.device, Grant: m.grant}, in.Shared)
	if e != nil {
		return nil, e
	}
	out := map[string]any{"Source": "directory", "DirectoryID": idx.Source, "Version": v.Commit, "Snapshot": v.Snapshot, "Operation": in.Action}
	if in.Action == "file_preview" || in.Action == "file_import" || in.Action == "file_export" {
		return m.portable(in, v)
	}
	if in.Action == "file_list" {
		names := make([]string, 0, len(v.Documents))
		for id := range v.Documents {
			names = append(names, id)
		}
		slices.Sort(names)
		entries := []memoryResult{}
		for _, id := range names[min(in.Offset, len(names)):min(in.Offset+25, len(names))] {
			entries = append(entries, (memoryRequest{}).memoryFields(v.Documents[id]))
		}
		out["Documents"] = entries
		out["Total"] = len(names)
		return out, nil
	}
	if in.Action == "file_read" {
		if in.CitedSnapshot != uuid.Nil {
			out["CitedSnapshot"] = in.CitedSnapshot
			out["Current"] = in.CitedSnapshot == v.Snapshot
		}
		if in.Version != "" && in.Version != v.Commit {
			return nil, conflictMemory
		}
		d, e := db.New(m.tx).MemoryDocument(m.ctx, v, in.Origin)
		if e != nil {
			return nil, e
		}
		out["Document"], out["Markdown"] = (memoryRequest{}).memoryFields(d), d.Markdown
		return out, nil
	}
	if in.Version != v.Commit {
		return nil, conflictMemory
	}
	name, e := notePath(v.Project.Slug, in.Path)
	if e != nil {
		return nil, e
	}
	tree, e := memorydir.Scan(m.ctx, m.memoryDir)
	if e != nil {
		return nil, e
	}
	if tree.Commit() != in.Version {
		return nil, conflictMemory
	}
	_, exists := tree.BlobID(name)
	if exists != (in.Action != "file_create") {
		return nil, conflictMemory
	}
	parse := func(file string, b []byte) bool {
		r := knowledge.Registry{Projects: map[string]knowledge.Project{v.Project.ID: v.Project}, Slugs: map[string]string{v.Project.Slug: v.Project.ID}}
		d, err := r.ParseDocument(file, string(b))
		return err == nil && d.Free && !strings.HasPrefix(strings.TrimSpace(string(b)), "---")
	}
	files := map[string][]byte{}
	if exists {
		old, e := tree.Read(m.ctx, name, knowledge.CorpusLimit)
		if e != nil || !parse(name, old) {
			return nil, deniedMemory
		}
		if in.Action == "file_delete" || in.Action == "file_move" {
			for _, file := range tree.Paths() {
				if file == name || !strings.HasSuffix(file, ".md") {
					continue
				}
				b, err := tree.Read(m.ctx, file, knowledge.CorpusLimit)
				if err != nil {
					return nil, err
				}
				for _, ref := range destinations(string(b)) {
					dest, err := url.PathUnescape(ref)
					if err == nil && (path.Join(path.Dir(file), dest) == name || strings.TrimPrefix(dest, "/") == name) {
						return nil, conflictMemory
					}
				}
			}
			files[name] = nil
			if in.Action == "file_move" {
				dest, e := notePath(v.Project.Slug, in.Destination)
				if e != nil {
					return nil, e
				}
				if _, ok := tree.BlobID(dest); ok {
					return nil, conflictMemory
				}
				files[dest] = old
			}
		}
	}
	if in.Action == "file_create" || in.Action == "file_save" {
		if len(in.Body) > 512<<10 || !parse(name, []byte(in.Body)) {
			return nil, badMemory
		}
		files[name] = []byte(in.Body)
	}
	version, e := m.stageFiles(in.Version, files)
	if e != nil {
		return nil, e
	}
	return map[string]any{"Operation": in.Action, "RequestID": in.RequestID, "Version": version, "Status": "pending_files", "Path": in.Path, "Destination": in.Destination}, nil
}

func (s *ownerServer) fileReceipt(ctx context.Context, c workCaller, key uuid.UUID) (json.RawMessage, error) {
	var raw json.RawMessage
	e := s.store.Pool.QueryRow(ctx, "SELECT result FROM memory_actions WHERE workspace_id=$1 AND scope_id=$2 AND actor=$3 AND request_id=$4", s.store.Workspace, c.project, c.actor, key).Scan(&raw)
	return raw, e
}
