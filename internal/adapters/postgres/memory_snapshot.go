package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
)

var ErrMemoryUnavailable = errors.New("memory unavailable")
var ErrSuperseded = errors.New("memory target superseded")

type MemoryIndex struct {
	Pool              *pgxpool.Pool
	Workspace, Source uuid.UUID
}
type MemoryTarget struct {
	Commit     string
	Generation int64
	Digest     string
	config     []byte
	registry   string
	recheck    func(context.Context) (string, error)
}

func (m MemoryIndex) Active(ctx context.Context) (MemoryActiveSnapshotRow, error) {
	row, err := New(m.Pool).MemoryActiveSnapshot(ctx, MemoryActiveSnapshotParams{WorkspaceID: m.Workspace, SourceID: m.Source})
	if err != nil {
		return MemoryActiveSnapshotRow{}, ErrMemoryUnavailable
	}
	return row, nil
}

// Target is committed before Git reads. A changed target immediately hides
// stale results, even if the worker subsequently fails or restarts.
func (m MemoryIndex) Target(ctx context.Context, commit string) (MemoryTarget, error) {
	target := memoryTarget(commit)
	err := m.Pool.QueryRow(ctx, `INSERT INTO memory_source_state(workspace_id,source_id,generation,target_commit,target_config)
 VALUES($1,$2,1,$3,$4) ON CONFLICT(workspace_id,source_id) DO UPDATE SET
 generation=memory_source_state.generation+1,target_commit=excluded.target_commit,target_config=excluded.target_config
 RETURNING generation`, m.Workspace, m.Source, commit, target.Digest).Scan(&target.Generation)
	return target, err
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (m MemoryIndex) Publish(ctx context.Context, target MemoryTarget, c *knowledge.Corpus) (uuid.UUID, error) {
	if c == nil || c.Registry == nil || target.Commit != c.Commit || (target.recheck == nil && len(c.Documents) == 0) || target.Digest != fmt.Sprintf("%x", sha256.Sum256(target.config)) {
		return uuid.Nil, ErrMemoryUnavailable
	}
	w, source := m.Workspace, m.Source
	id := uuid.NewSHA1(source, []byte(target.Commit+":"+target.Digest))
	err := pgx.BeginFunc(ctx, m.Pool, func(tx pgx.Tx) error {
		// Rebuilds of the same version replace derived rows only inside the
		// transaction. Previous readers keep their MVCC view until commit.
		var generation int64
		err := tx.QueryRow(ctx, `SELECT generation FROM memory_source_state WHERE workspace_id=$1 AND source_id=$2
 AND target_commit=$3 AND target_config=$4`, w, source, target.Commit, target.Digest).Scan(&generation)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && generation != target.Generation {
			return ErrSuperseded
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO memory_snapshots(workspace_id,source_id,id,commit_sha,config_digest,config)
 VALUES($1,$2,$3,$4,$5,$6::jsonb || jsonb_build_object('registry',$7::text)) ON CONFLICT(workspace_id,id) DO UPDATE SET completed_at=NULL,config=excluded.config`, w, source, id, target.Commit, target.Digest, target.config, target.registry)
		if err != nil {
			return err
		}
		for _, table := range []string{"memory_documents", "memory_spaces", "memory_projects"} {
			if _, err = tx.Exec(ctx, "DELETE FROM "+table+" WHERE workspace_id=$1 AND snapshot_id=$2", w, id); err != nil {
				return err
			}
		}
		chunks, err := m.insertCorpus(ctx, tx, id, c)
		if err != nil {
			return err
		}
		result, err := tx.Exec(ctx, `UPDATE memory_snapshots SET completed_at=clock_timestamp(),document_count=$3,chunk_count=$4
 WHERE workspace_id=$1 AND id=$2
 AND $3=(SELECT count(*) FROM memory_documents WHERE workspace_id=$1 AND snapshot_id=$2)
 AND $4=(SELECT count(*) FROM memory_chunks WHERE workspace_id=$1 AND snapshot_id=$2)`, w, id, len(c.Documents), chunks)
		if err != nil {
			return err
		}
		if result.RowsAffected() != 1 {
			return ErrMemoryUnavailable
		}
		// Re-enumerate after staging the rows, before changing visibility.
		if target.recheck != nil {
			latest, e := target.recheck(ctx)
			if e != nil {
				return e
			}
			if latest != target.Commit {
				return ErrSuperseded
			}
		}
		result, err = tx.Exec(ctx, `UPDATE memory_source_state SET active_snapshot=$3
 WHERE workspace_id=$1 AND source_id=$2 AND generation=$4 AND target_commit=$5 AND target_config=$6`, w, source, id, target.Generation, target.Commit, target.Digest)
		if err != nil {
			return err
		}
		if result.RowsAffected() != 1 {
			return ErrSuperseded
		}
		return nil
	})
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func (m MemoryIndex) insertCorpus(ctx context.Context, tx pgx.Tx, id uuid.UUID, c *knowledge.Corpus) (int, error) {
	w := m.Workspace
	var b pgx.Batch
	flush := func() error {
		if b.Len() == 0 {
			return nil
		}
		err := tx.SendBatch(ctx, &b).Close()
		b = pgx.Batch{}
		return err
	}
	for _, s := range c.Registry.Spaces {
		b.Queue("INSERT INTO memory_spaces VALUES($1,$2,$3,$4,$5)", w, id, s.ID, s.Name, s.Description)
	}
	for _, p := range c.Registry.Projects {
		if _, ok := c.Documents["project:"+p.ID]; !ok {
			return 0, knowledge.ErrRegistry
		}
		b.Queue("INSERT INTO memory_projects VALUES($1,$2,$3,$4,$5)", w, id, p.ID, p.Slug, p)
		for _, space := range p.Spaces {
			b.Queue("INSERT INTO memory_memberships VALUES($1,$2,$3,$4)", w, id, p.ID, space)
		}
	}
	count := 0
	for key, d := range c.Documents {
		if key != d.ID || c.Blobs[d.Path] == "" {
			return 0, knowledge.ErrDocument
		}
		b.Queue(`INSERT INTO memory_documents(workspace_id,snapshot_id,document_id,kind,scope,project_id,space_id,repository_id,component_id,title,path,metadata,markdown,blob_sha,content_hash)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,coalesce($12::jsonb,'{}'),$13,$14,$15)`,
			w, id, d.ID, d.Type, d.Scope, nullable(d.ProjectID), nullable(d.SpaceID), nullable(d.RepositoryID), nullable(d.ComponentID), d.Title, d.Path, d.Metadata, d.Markdown, c.Blobs[d.Path], fmt.Sprintf("%x", sha256.Sum256([]byte(d.Markdown))))
		for _, chunk := range knowledge.SplitDocument(d) {
			b.Queue(`INSERT INTO memory_chunks(workspace_id,snapshot_id,chunk_id,document_id,heading_path,section_ordinal,start_line,end_line,body,content_hash,token_count,search_vector)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,to_tsvector('simple',$12))`, w, id, chunk.ID, d.ID, chunk.HeadingPath, chunk.Ordinal, chunk.StartLine, chunk.EndLine, chunk.Text, chunk.Hash, chunk.Tokens, knowledge.Lexemes(d.Title+" "+chunk.Text))
			count++
			if b.Len() >= 64 {
				if err := flush(); err != nil {
					return 0, err
				}
			}
		}
	}
	for _, p := range c.Registry.Projects {
		for _, doc := range p.Includes {
			b.Queue("INSERT INTO memory_includes VALUES($1,$2,$3,$4)", w, id, p.ID, doc)
		}
	}
	return count, flush()
}

func memoryTarget(commit string) MemoryTarget {
	config, _ := json.Marshal(map[string]string{"parser": "markdown-v1", "split": knowledge.ChunkVersion, "tokenizer": knowledge.Tokenizer, "mode": "lexical", "search": "simple-zh-v1"})
	return MemoryTarget{Commit: commit, config: config, Digest: fmt.Sprintf("%x", sha256.Sum256(config))}
}
