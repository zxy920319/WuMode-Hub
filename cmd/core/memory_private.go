package main

import (
	"context"

	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func (m *workSession) replayErasure() error {
	m.erased = map[uuid.UUID]bool{}
	root := os.Getenv("WUMODE_MEMORY_STATE")
	var expected string
	err := m.tx.QueryRow(m.ctx, "SELECT volume FROM memory_erasure_roots WHERE workspace_id=$1", m.ws).Scan(&expected)
	if errors.Is(err, pgx.ErrNoRows) && root == "" {
		return nil
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if !filepath.IsAbs(root) {
		return db.ErrMemoryUnavailable
	}
	raw, err := os.ReadFile(filepath.Join(root, ".wumode-memory"))
	if err != nil {
		return err
	}
	volume := strings.TrimSpace(string(raw))
	if volume != m.ws.String() || expected != "" && expected != volume {
		return db.ErrMemoryUnavailable
	}
	if expected == "" {
		if _, err = m.tx.Exec(m.ctx, "INSERT INTO memory_erasure_roots VALUES($1,$2)", m.ws, volume); err != nil {
			return err
		}
	}
	files, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, f := range files {
		if !strings.HasPrefix(f.Name(), "forget-") {
			continue
		}
		id, err := uuid.Parse(strings.TrimPrefix(f.Name(), "forget-"))
		if err != nil || id == uuid.Nil {
			return db.ErrMemoryUnavailable
		}
		m.erased[id] = true
	}
	if len(m.erased) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(m.erased))
	for id := range m.erased {
		ids = append(ids, id)
	}
	return m.purge(ids)
}
func (m *workSession) purge(ids []uuid.UUID) error {
	for _, sql := range []string{
		"DELETE FROM notebook_sources WHERE workspace_id=$1 AND note_id=ANY($2)",
		"DELETE FROM notebook_days WHERE workspace_id=$1 AND note_id=ANY($2)",
		"DELETE FROM notebook_members WHERE workspace_id=$1 AND note_id=ANY($2)",
		"DELETE FROM notebook_links WHERE workspace_id=$1 AND note_id=ANY($2)",
		"DELETE FROM personal_memory_versions WHERE workspace_id=$1 AND id=ANY($2)",
		"DELETE FROM memory_proposals WHERE workspace_id=$1 AND scope_id=$1 AND (payload->>'ID')::uuid=ANY($2)",
		"DELETE FROM memory_actions WHERE workspace_id=$1 AND scope_id=$1 AND item=ANY($2) AND result->>'Status' IS DISTINCT FROM 'forgotten'",
	} {
		if _, err := m.tx.Exec(m.ctx, sql, m.ws, ids); err != nil {
			return err
		}
	}
	return nil
}

// A deletion marker is durable before the DB commit. A crash or an older
// database restore therefore cannot resurrect an entry on its next read.
func (m *workSession) forget(in memoryCommand) (any, error) {
	root := os.Getenv("WUMODE_MEMORY_STATE")
	if root == "" {
		return nil, db.ErrMemoryUnavailable
	}
	if !in.Confirm || in.ID == uuid.Nil || in.Revision < 1 {
		return nil, badMemory
	}
	if !m.erased[in.ID] {
		var version int64
		err := m.tx.QueryRow(m.ctx, "SELECT revision FROM personal_memory_versions WHERE workspace_id=$1 AND id=$2 ORDER BY revision DESC LIMIT 1", m.ws, in.ID).Scan(&version)
		if err != nil {
			return nil, err
		}
		if version != in.Revision {
			return nil, conflictMemory
		}
		f, err := os.OpenFile(filepath.Join(root, "forget-"+in.ID.String()), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return nil, err
		}
		err = f.Sync()
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			return nil, err
		}
		if runtime.GOOS != "windows" {
			d, err := os.Open(root)
			if err != nil {
				return nil, err
			}
			defer d.Close()
			if err = d.Sync(); err != nil {
				return nil, err
			}
		}
		if err = m.purge([]uuid.UUID{in.ID}); err != nil {
			return nil, err
		}
	}
	return map[string]string{"Status": "forgotten"}, nil
}
func (m *workSession) personal(in memoryCommand) (any, error) {
	q := db.New(m.tx)
	if in.Action == "forget" {
		return m.forget(in)
	}
	if m.erased[in.ID] {
		return nil, pgx.ErrNoRows
	}
	if notebookAction(in.Action) {
		return m.notebook(in)
	}
	switch in.Action {
	case "note_titles":
		if in.ID != uuid.Nil || in.Offset != 0 || strings.ContainsRune(in.Query, 0) || len([]rune(in.Query)) > 200 {
			return nil, badMemory
		}
		limit := 2
		if strings.TrimSpace(in.Query) != "" {
			limit = 8
		}
		return m.jsonRows(`SELECT id,title,saved_at,origin,
 EXISTS (SELECT FROM memory_actions a WHERE a.workspace_id=$1 AND a.scope_id=$1 AND a.request_id=v.request_id AND a.item=v.id AND a.actor<>$1) AS external
 FROM (SELECT DISTINCT ON (id) id,category,disabled,title,body,saved_at,origin,request_id
 FROM personal_memory_versions WHERE workspace_id=$1 ORDER BY id,revision DESC) v
 WHERE NOT disabled AND category='note' AND ($2='' OR strpos(lower(title),lower($2))>0 OR strpos(lower(body),lower($2))>0)
 ORDER BY saved_at DESC,id LIMIT $3`, m.ws, strings.TrimSpace(in.Query), limit)
	case "open_note":
		if in.ID == uuid.Nil {
			return nil, badMemory
		}
		items, err := q.ReadPersonal(m.ctx, m.ws, in.ID, "", false, 0)
		if err != nil {
			return nil, err
		}
		if len(items) == 0 || items[0].Disabled || items[0].Category != "note" {
			return nil, pgx.ErrNoRows
		}
		return items[0], nil
	case "preferences":
		if !m.owner && !m.settings.Preferences {
			return nil, deniedMemory
		}
		return m.jsonRows(`SELECT id AS "ID",revision AS "Revision",title AS "Title",body AS "Body",context_hint AS "Context" FROM
 (SELECT DISTINCT ON(id) * FROM personal_memory_versions WHERE workspace_id=$1 ORDER BY id,revision DESC) t
 WHERE NOT disabled AND category IN ('preference','habit') AND (context_hint='' OR strpos(lower($2),lower(context_hint))>0)
 ORDER BY saved_at DESC LIMIT 5`, m.ws, in.Query)
	case "list", "history":
		if !in.valid() {
			return nil, badMemory
		}
		items, err := q.ReadPersonal(m.ctx, m.ws, in.ID, strings.TrimSpace(in.Query), in.Disabled, in.Offset)
		return map[string]any{"Items": items[:min(25, len(items))], "More": len(items) > 25}, err
	case "save":
		if !in.valid() {
			return nil, badMemory
		}
		return q.WritePersonal(m.ctx, m.ws, in.RequestID, db.PersonalMemory{ID: in.ID, Revision: in.Revision, Title: in.Title, Body: in.Body, Category: in.Category, Disabled: in.Disabled, Context: in.Context, Origin: in.Origin})
	case "diff", "export", "personal_markdown":
		if len(in.Entries) == 0 || len(in.Entries) > 100 {
			return nil, badMemory
		}
		entries := []db.PersonalMemory{}
		for _, sel := range in.Entries {
			if sel.ID == uuid.Nil || sel.Revision < 1 {
				return nil, badMemory
			}
			item, err := m.version(m.ctx, sel.ID, sel.Revision)
			if err != nil {
				return nil, err
			}
			entries = append(entries, item)
		}
		if in.Action == "personal_markdown" {
			var b strings.Builder
			for _, item := range entries {
				if m.erased[item.ID] {
					return nil, pgx.ErrNoRows
				}
				fmt.Fprintf(&b, "# %s\n\n%s\n\n", item.Title, item.Body)
			}
			return memoryResult{"Filename": "personal.md", "Markdown": b.String()}, nil
		}
		return map[string]any{"format": "wumode-personal-v1", "entries": entries}, nil
	case "preview", "organize", "import", "apply":
		return m.transfer(in)
	}
	return nil, badMemory
}
func (m *workSession) version(ctx context.Context, id uuid.UUID, rev int64) (db.PersonalMemory, error) {
	var item db.PersonalMemory
	err := m.tx.QueryRow(ctx, `SELECT id,revision,title,body,category,disabled,context_hint,origin,saved_at FROM personal_memory_versions WHERE workspace_id=$1 AND id=$2 AND (revision=$3 OR $3=0) ORDER BY revision DESC LIMIT 1`, m.ws, id, rev).Scan(&item.ID, &item.Revision, &item.Title, &item.Body, &item.Category, &item.Disabled, &item.Context, &item.Origin, &item.SavedAt)
	return item, err
}

type memoryChange struct {
	Action  string
	Entry   db.PersonalMemory
	Current *db.PersonalMemory `json:",omitempty"`
}

func (m *workSession) transfer(in memoryCommand) (any, error) {
	var changes []memoryChange
	var err error
	if in.Action == "organize" || in.Action == "apply" {
		// Report exact duplicates only. Let the owner disable selected copies,
		// never infer that two conflicting preferences supersede each other.
		pairs, e := db.QueryRows(m.ctx, m.tx, pgx.RowToStructByPos[struct{ ID, Keeper uuid.UUID }], `WITH latest AS (SELECT DISTINCT ON(id) * FROM personal_memory_versions WHERE workspace_id=$1 ORDER BY id,revision DESC),
   ranked AS (SELECT id,revision,first_value(id) OVER(PARTITION BY category,lower(trim(title)),trim(body),context_hint ORDER BY saved_at,id) keeper FROM latest WHERE NOT disabled)
   SELECT id,keeper FROM ranked WHERE id<>keeper ORDER BY id LIMIT 100`, m.ws)
		if e != nil {
			return nil, e
		}
		for _, pair := range pairs {
			entry, e := m.version(m.ctx, pair.ID, 0)
			if e != nil {
				return nil, e
			}
			keeper, e := m.version(m.ctx, pair.Keeper, 0)
			if e != nil {
				return nil, e
			}
			entry.Disabled = true
			changes = append(changes, memoryChange{"disable_duplicate", entry, &keeper})
		}
	} else {
		entries := in.Entries
		if in.Data != "" {
			if len(entries) > 0 {
				return nil, badMemory
			}
			entries, err = parseMemoryImport(in.Filename, in.Data)
			if err != nil {
				return nil, badMemory
			}
		}
		if len(entries) == 0 || len(entries) > 100 {
			return nil, badMemory
		}
		seen := map[uuid.UUID]bool{}
		for _, e := range entries {
			if e.ID == uuid.Nil {
				e.ID = uuid.NewSHA1(m.ws, []byte(digest([]string{e.Origin, e.Title, e.Body, e.Category, e.Context})))
			}
			if seen[e.ID] || m.erased[e.ID] {
				return nil, conflictMemory
			}
			seen[e.ID] = true
			if e.Category == "lesson" || !validEntry(personalRequest{ID: e.ID, RequestID: e.ID, Category: e.Category, Title: e.Title, Body: e.Body, Context: e.Context, Origin: e.Origin}) {
				return nil, badMemory
			}
			current, err := m.version(m.ctx, e.ID, 0)
			change := memoryChange{"add", e, nil}
			if err == nil {
				change.Action = "conflict"
				change.Current = &current
				if e.Body == current.Body && e.Title == current.Title && e.Category == current.Category && e.Context == current.Context && e.Disabled == current.Disabled {
					change.Action = "same"
				}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return nil, err
			}
			changes = append(changes, change)
		}
	}
	if changes == nil {
		changes = []memoryChange{}
	}
	preview := digest([]any{m.ws, changes})
	if in.Action == "preview" || in.Action == "organize" {
		return map[string]any{"Preview": preview, "Changes": changes}, nil
	}
	if in.Preview != preview {
		return nil, conflictMemory
	}
	if len(in.Selected) == 0 {
		return nil, badMemory
	}
	done := map[int]bool{}
	written := 0
	for _, i := range in.Selected {
		if i < 0 || i >= len(changes) || done[i] {
			return nil, badMemory
		}
		done[i] = true
		c := changes[i]
		if c.Action == "same" {
			continue
		}
		if c.Action == "conflict" && !in.Confirm {
			return nil, conflictMemory
		}
		if c.Action == "add" {
			c.Entry.Revision = 0
		} else if c.Action == "conflict" {
			c.Entry.Revision = c.Current.Revision
		}
		key := uuid.NewSHA1(in.RequestID, []byte(fmt.Sprint(i)))
		if _, err = db.New(m.tx).WritePersonal(m.ctx, m.ws, key, c.Entry); err != nil {
			return nil, err
		}
		written++
	}
	return map[string]any{"Status": "applied", "Count": written}, nil
}
