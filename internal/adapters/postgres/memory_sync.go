package postgres

import (
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/memorydir"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
)

func (o Owners) MemoryIndex(repo int64, branch string) MemoryIndex {
	id := uuid.NewSHA1(o.Workspace, []byte(fmt.Sprintf("github/%d/%s", repo, branch)))
	if repo == 0 {
		id = uuid.NewSHA1(o.Workspace, []byte("local/"+branch))
	}
	return MemoryIndex{o.Pool, o.Workspace, id}
}

type MemorySyncStatus struct {
	Target, Active, Status, Reason string
	Generation                     int64
}

func (m MemoryIndex) Status(ctx context.Context) (MemorySyncStatus, error) {
	var s MemorySyncStatus
	err := m.Pool.QueryRow(ctx, `SELECT coalesce(st.target_commit,''),st.generation,coalesce(s.commit_sha,''),
 CASE WHEN st.target_commit IS NULL THEN 'failed' ELSE coalesce(r.status,'pending') END,
 CASE WHEN st.target_commit IS NULL THEN coalesce(r.error_code,'source_unavailable') ELSE coalesce(r.error_code,'') END
 FROM memory_source_state st LEFT JOIN memory_snapshots s ON (s.workspace_id,s.id)=(st.workspace_id,st.active_snapshot)
 LEFT JOIN memory_sync_runs r ON (r.workspace_id,r.source_id,r.generation)=(st.workspace_id,st.source_id,st.generation)
 WHERE st.workspace_id=$1 AND st.source_id=$2`, m.Workspace, m.Source).Scan(&s.Target, &s.Generation, &s.Active, &s.Status, &s.Reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return MemorySyncStatus{Status: "empty"}, nil
	}
	return s, err
}

type incremental struct {
	knowledge.Manifest
	db       MemoryIndex
	previous uuid.UUID
}

func (s incremental) Read(ctx context.Context, name string, limit int64) ([]byte, error) {
	sha, ok := s.BlobID(name)
	if ok && s.previous != uuid.Nil {
		var raw string
		err := s.db.Pool.QueryRow(ctx, `SELECT markdown FROM memory_documents WHERE workspace_id=$1 AND snapshot_id=$2 AND blob_sha=$3 AND kind<>'change' AND octet_length(markdown)<=$4 LIMIT 1`, s.db.Workspace, s.previous, sha, limit).Scan(&raw)
		if err == nil && fmt.Sprintf("%x", sha1.Sum([]byte(fmt.Sprintf("blob %d\x00%s", len(raw), raw)))) == sha {
			return []byte(raw), nil
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}
	return s.Manifest.Read(ctx, name, limit)
}

func registryFingerprint(tree knowledge.Manifest) string {
	p, _ := tree.BlobID("registry/projects.yaml")
	s, _ := tree.BlobID("registry/spaces.yaml")
	return p + ":" + s
}

type FetchMemory func(context.Context, string) (knowledge.Manifest, error)

// Sync serializes discovery too: a late response from an earlier branch
// lookup must never be treated as a newly observed target.
func (m MemoryIndex) Sync(ctx context.Context, repo int64, branch string, tip func(context.Context) (string, error), open FetchMemory, full bool) (err error) {
	return m.syncSource(ctx, repo, branch, tip, open, full, false)
}

func (o Owners) DirectoryIndex(dir string) MemoryIndex {
	return MemoryIndex{o.Pool, o.Workspace, uuid.NewSHA1(o.Workspace, []byte("directory/"+dir))}
}

func (m MemoryIndex) SyncDirectory(ctx context.Context, dir string, full bool) error {
	var tree *memorydir.Snapshot
	tip := func(ctx context.Context) (string, error) {
		next, e := memorydir.Scan(ctx, dir)
		if e != nil {
			return "", e
		}
		tree = next
		return tree.Commit(), nil
	}
	return m.syncSource(ctx, 0, "", tip, func(context.Context, string) (knowledge.Manifest, error) { return tree, nil }, full, true)
}

func (m MemoryIndex) syncSource(ctx context.Context, repo int64, branch string, tip func(context.Context) (string, error), open FetchMemory, full, directory bool) (err error) {
	conn, err := m.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	var locked bool
	const lock = "hashtextextended($1, 0)"
	if err = conn.QueryRow(ctx, "SELECT pg_try_advisory_lock("+lock+")", m.Source.String()).Scan(&locked); err != nil {
		return err
	}
	if !locked {
		return ErrSuperseded
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, e := conn.Exec(cleanup, "SELECT pg_advisory_unlock("+lock+")", m.Source.String()); e != nil {
			_ = conn.Conn().Close(cleanup)
		}
	}()
	w, id := m.Workspace, m.Source
	if directory {
		_, err = conn.Exec(ctx, `INSERT INTO memory_sources(workspace_id,id,source_kind,directory_id) VALUES($1,$2,'directory',$2) ON CONFLICT DO NOTHING`, w, id)
	} else {
		_, err = conn.Exec(ctx, `INSERT INTO memory_sources(workspace_id,id,repository_id,branch) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, w, id, repo, branch)
	}
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx, `UPDATE memory_sync_runs SET status='failed',finished_at=now(),error_code='interrupted' WHERE workspace_id=$1 AND source_id=$2 AND status='running'`, w, id)
	if err != nil {
		return err
	}
	if directory {
		// A failed enumeration has no trustworthy target. Hide the old view,
		// retaining its rows for recovery without publishing an empty corpus.
		defer func() {
			if err != nil {
				cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_, e := conn.Exec(cleanup, "UPDATE memory_source_state SET target_commit=NULL WHERE workspace_id=$1 AND source_id=$2", w, id)
				err = errors.Join(err, e)
			}
		}()
	}
	commit, err := tip(ctx)
	if err != nil {
		return err
	}
	if directory && !full {
		a, e := m.Active(ctx)
		if e == nil && a.CommitSha == commit && a.ConfigDigest == memoryTarget(commit).Digest {
			return nil
		}
	}
	target, err := m.Target(ctx, commit)
	if err != nil {
		return err
	}
	run := uuid.New()
	_, err = conn.Exec(ctx, `INSERT INTO memory_sync_runs(workspace_id,source_id,id,generation,target_commit,status) VALUES($1,$2,$3,$4,$5,'running')`, w, id, run, target.Generation, commit)
	if err != nil {
		return err
	}
	stage := "tree"
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		status := "failed"
		if err == nil {
			status = "succeeded"
			stage = ""
		} else if errors.Is(err, ErrSuperseded) {
			status = "superseded"
		}
		_, e := conn.Exec(cleanup, "UPDATE memory_sync_runs SET status=$3,error_code=$4,finished_at=now() WHERE workspace_id=$1 AND id=$2", w, run, status, nullable(stage))
		if err == nil {
			err = e
		}
	}()
	tree, err := open(ctx, commit)
	if err != nil {
		return err
	}
	if sized, ok := tree.(knowledge.SizedManifest); ok {
		stage = "corpus"
		if _, err = knowledge.MeasureInput(sized); err != nil {
			if errors.Is(err, knowledge.ErrCorpusBudget) {
				stage = "input_budget"
			}
			return err
		}
	}
	stage = "baseline"
	cached := incremental{Manifest: tree, db: m}
	if !full && !directory {
		err = conn.QueryRow(ctx, `SELECT s.id FROM memory_snapshots s JOIN memory_source_state st ON (s.workspace_id,s.source_id,s.id)=(st.workspace_id,st.source_id,st.active_snapshot)
 WHERE s.workspace_id=$1 AND s.source_id=$2 AND s.config_digest=$3 AND s.config->>'registry'=$4 AND s.completed_at IS NOT NULL`, w, id, target.Digest, registryFingerprint(tree)).Scan(&cached.previous)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	ids, err := QueryRows(ctx, conn, pgx.RowTo[string], "SELECT id::text FROM projects WHERE workspace_id=$1", w)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, p := range ids {
		known[p] = true
	}
	stage = "corpus"
	corpus, err := knowledge.LoadCorpus(ctx, cached, func(p string) bool { return known[p] }, knowledge.CorpusLimit)
	if err != nil {
		if directory {
			return fmt.Errorf("check registry/projects.yaml, registry/spaces.yaml, document ID uniqueness and path ownership: %w", err)
		}
		return err
	}
	if directory {
		target.recheck = tip
	}
	stage = "publish"
	target.registry = registryFingerprint(tree)
	_, err = m.Publish(ctx, target, corpus)
	if err != nil {
		return err
	}
	stage = "prune"
	// Keep the active snapshot and one predecessor for internal recovery.
	_, err = conn.Exec(ctx, `DELETE FROM memory_snapshots WHERE workspace_id=$1 AND source_id=$2 AND id IN (
 SELECT s.id FROM memory_snapshots s JOIN memory_source_state st USING(workspace_id,source_id)
 WHERE s.workspace_id=$1 AND s.source_id=$2 AND s.id<>st.active_snapshot
 ORDER BY s.completed_at DESC,s.id OFFSET 1)`, w, id)
	return err
}
