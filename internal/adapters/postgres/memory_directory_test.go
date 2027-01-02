package postgres

import (
	"context"
	"errors"
	"fmt"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/memorydir"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/zxy920319/WuMode-Hub/migrations"
)

func TestDirectoryPublication(t *testing.T) {
	ctx, pool := isolatedPool(t)
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	provider, err := migrations.Provider(sqlDB)
	check(t, err)
	_, err = provider.Up(ctx)
	check(t, err)
	w := uuid.New()
	q := New(pool)
	check(t, q.CreateWorkspace(ctx, w))
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		file := filepath.Join(dir, name)
		check(t, os.MkdirAll(filepath.Dir(file), 0700))
		check(t, os.WriteFile(file, []byte(body), 0600))
	}
	check(t, os.Mkdir(filepath.Join(dir, "data"), 0700))
	write("registry/projects.yaml", "projects: []")
	write("registry/spaces.yaml", "spaces: []")
	idx := (Owners{Pool: pool, Workspace: w}).DirectoryIndex(dir)
	sync := func(full bool) MemorySyncStatus {
		t.Helper()
		check(t, idx.SyncDirectory(ctx, dir, full))
		st, e := idx.Status(ctx)
		check(t, e)
		if st.Status != "succeeded" || st.Active != st.Target || !strings.HasPrefix(st.Active, "dir:") {
			t.Fatal(st)
		}
		return st
	}
	empty := sync(false)
	if sync(false) != empty {
		t.Fatal("unchanged generation")
	}
	tree, err := memorydir.Scan(ctx, dir)
	check(t, err)
	reads := 0
	tip := func(ctx context.Context) (string, error) {
		reads++
		if reads == 2 {
			write("registry/spaces.yaml", "spaces: []\n")
		}
		current, e := memorydir.Scan(ctx, dir)
		if e != nil {
			return "", e
		}
		return current.Commit(), nil
	}
	err = idx.syncSource(ctx, 0, "", tip, func(context.Context, string) (knowledge.Manifest, error) { return tree, nil }, true, true)
	if !errors.Is(err, ErrSuperseded) {
		t.Fatalf("concurrent edit: %v", err)
	}
	if _, e := idx.Active(ctx); e == nil {
		t.Fatal("superseded scan served")
	}
	sync(false)
	projects := "projects:\n"
	a, b := uuid.New(), uuid.New()
	for slug, id := range map[string]uuid.UUID{"alpha": a, "beta": b} {
		_, err = q.CreateProject(ctx, CreateProjectParams{WorkspaceID: w, ID: id, ProjectKey: strings.ToUpper(slug), Name: slug, DefaultTicketType: "general"})
		check(t, err)
		projects += fmt.Sprintf("- {project_id: %s, slug: %s, spaces: [team]}\n", id, slug)
		write("data/projects/"+slug+"/project.md", fmt.Sprintf("---\nschema_version: '1.0'\nid: project:%[1]s\ntype: project\nproject_id: %[1]s\ntitle: Demo\nscope: project\nrevision: 1\nupdated_at: '2026-01-02T00:00:00Z'\nsource: {system: file, ref: demo}\n---\n# Demo\n", id))
		write("data/projects/"+slug+"/中文.md", "# "+slug+"\n[入口](project.md)")
	}
	write("registry/projects.yaml", projects)
	write("registry/spaces.yaml", "spaces: [{id: team, name: Team}]")
	shared := `---
schema_version: '1.0'
id: reference:shared
type: reference
space_id: team
title: Shared
scope: space
revision: 1
updated_at: '2026-01-02T00:00:00Z'
source: {system: file, ref: demo}
---
# Shared
`
	write("data/spaces/team/shared.md", shared)
	lesson := fmt.Sprintf(`---
schema_version: '1.0'
id: knowledge:test
type: knowledge
project_id: %s
title: Lesson
scope: project
revision: 1
updated_at: '2026-01-02T00:00:00Z'
source: {system: file, ref: demo}
review_id: unverified
---
# Lesson
`, a)
	write("data/projects/alpha/lesson.md", lesson)
	first := sync(false)
	view := func() string {
		t.Helper()
		v, e := idx.View(ctx, MemoryIdentity{Project: a}, true)
		check(t, e)
		if _, ok := v.Documents["knowledge:test"]; ok {
			t.Fatal("unverified lesson")
		}
		if _, ok := v.Documents["reference:shared"]; !ok {
			t.Fatal("missing shared reference")
		}
		for id, d := range v.Documents {
			if strings.Contains(d.Path, "beta") {
				t.Fatal("private document leaked")
			}
			if strings.HasSuffix(d.Path, "中文.md") {
				return id
			}
		}
		return ""
	}
	id := view()
	if id == "" {
		t.Fatal("missing note")
	}
	write("data/projects/alpha/中文.md", "\n# alpha\n[入口](project.md)")
	changed := sync(false)
	if changed.Active == first.Active || view() != id {
		t.Fatal("line drift")
	}
	digest := func() string {
		t.Helper()
		active, e := idx.Active(ctx)
		check(t, e)
		var data string
		check(t, pool.QueryRow(ctx, `SELECT jsonb_agg(jsonb_build_array(d.document_id,d.path,d.content_hash,d.markdown,c.heading_path,c.start_line,c.end_line,c.content_hash) ORDER BY d.document_id,c.chunk_id)::text
 FROM memory_documents d LEFT JOIN memory_chunks c USING(workspace_id,snapshot_id,document_id)
 WHERE d.workspace_id=$1 AND d.snapshot_id=$2`, w, active.ID).Scan(&data))
		hits, e := q.SearchMemory(ctx, w, active.ID, []string{id}, "alpha", 10)
		check(t, e)
		if len(hits) == 0 || hits[0].DocumentID != id {
			t.Fatal("search")
		}
		return data + fmt.Sprint(hits)
	}
	before := digest()
	_, err = pool.Exec(ctx, "DELETE FROM memory_documents WHERE workspace_id=$1", w)
	check(t, err)
	d, version, e := idx.DirectoryOriginal(ctx, dir, MemoryIdentity{Project: a}, id)
	check(t, e)
	if version != changed.Active || !strings.Contains(d.Markdown, "alpha") {
		t.Fatal("original")
	}
	if _, _, e = idx.DirectoryOriginal(ctx, dir, MemoryIdentity{Project: b}, id); e == nil {
		t.Fatal("cross-project original")
	}
	if sync(true).Active != changed.Active || view() != id || digest() != before {
		t.Fatal("rebuild")
	}
	for path, body := range map[string]string{
		"data/projects/beta/lesson.md":  lesson,
		"data/spaces/team/duplicate.md": shared,
		"data/projects/unknown/note.md": "unowned",
		"registry/projects.yaml":        "invalid",
	} {
		write(path, body)
		if e := idx.SyncDirectory(ctx, dir, false); e == nil || !strings.Contains(e.Error(), path) {
			t.Fatalf("%s: %v", path, e)
		}
		if _, e := idx.Active(ctx); e == nil {
			t.Fatal("invalid source remained visible")
		}
		if path == "registry/projects.yaml" {
			write(path, projects)
		} else {
			check(t, os.Remove(filepath.Join(dir, path)))
		}
		sync(false)
	}
	check(t, os.Rename(filepath.Join(dir, "data/projects/alpha/中文.md"), filepath.Join(dir, "data/projects/beta/moved.md")))
	sync(false)
	if view() != "" {
		t.Fatal("moved note")
	}
	check(t, os.Remove(filepath.Join(dir, "data/projects/beta/moved.md")))
	sync(false)
	if view() != "" {
		t.Fatal("deleted note")
	}
	check(t, os.Rename(filepath.Join(dir, "data"), filepath.Join(dir, "offline")))
	if idx.SyncDirectory(ctx, dir, false) == nil {
		t.Fatal("missing mount")
	}
	if _, e := idx.Active(ctx); e == nil {
		t.Fatal("stale snapshot")
	}
	check(t, os.Rename(filepath.Join(dir, "offline"), filepath.Join(dir, "data")))
	sync(false)
}
