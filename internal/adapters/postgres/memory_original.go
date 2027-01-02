package postgres

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/memorydir"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
	"strings"
)

// DirectoryOriginal deliberately limits unindexed reads to ordinary notes of
// the authenticated project. No shared, included or managed records can bypass
// the indexed business-state checks in View.
func (m MemoryIndex) DirectoryOriginal(ctx context.Context, dir string, who MemoryIdentity, id string) (knowledge.Document, string, error) {
	var zero knowledge.Document
	tree, err := memorydir.Scan(ctx, dir)
	if err != nil {
		return zero, "", ErrMemoryUnavailable
	}
	ids, err := QueryRows(ctx, m.Pool, pgx.RowTo[string], "SELECT id::text FROM projects WHERE workspace_id=$1", m.Workspace)
	if err != nil {
		return zero, "", err
	}
	known := map[string]bool{}
	for _, p := range ids {
		known[p] = true
	}
	c, err := knowledge.LoadCorpus(ctx, tree, func(p string) bool { return known[p] }, knowledge.CorpusLimit)
	if err != nil {
		return zero, "", ErrMemoryUnavailable
	}
	d := c.Documents[id]
	project := who.Project.String()
	if !c.Registry.Visible(knowledge.Access{ProjectID: project, Permit: func(doc knowledge.Document) bool {
		return doc.ProjectID == project && doc.Scope == "project" && doc.Free && !strings.Contains(doc.Path, "/lessons/")
	}}, d) {
		return zero, "", pgx.ErrNoRows
	}
	again, e := memorydir.Scan(ctx, dir)
	if e != nil || again.Commit() != tree.Commit() {
		return zero, "", ErrMemoryUnavailable
	}
	return d, tree.Commit(), nil
}
