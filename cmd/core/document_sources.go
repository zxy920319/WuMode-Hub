package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/githubapp"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Rebuild the projection from authorized originals. No body, checkout or
// cross-request cache is accepted as evidence of visibility.
type sourceEntry struct {
	Version   string   `json:"version,omitempty"`
	Snapshot  string   `json:"snapshot,omitempty"`
	Aliases   []string `json:"aliases,omitempty"`
	Archived  bool     `json:"archived,omitempty"`
	Source    string   `json:"source"`
	Kind      string   `json:"kind"`
	ID        string   `json:"id"`
	Scope     string   `json:"scope"`
	Title     string   `json:"title,omitempty"`
	Path      string   `json:"path,omitempty"`
	Draft     int64    `json:"draft,omitempty"`
	Published int64    `json:"published,omitempty"`
	Pinned    int64    `json:"pinned,omitempty"`
	Commit    string   `json:"commit,omitempty"`
}
type documentUsage struct {
	Adoptions []string             `json:"adoptions"`
	Blocking  []string             `json:"blocking"`
	Relations db.DocumentRelations `json:"relations"`
	Unknown   []string             `json:"unknown"`
}
type sourceList struct {
	Usage      *documentUsage             `json:"usage,omitempty"`
	Receipt    *githubapp.DocumentReceipt `json:"receipt,omitempty"`
	Plan       *changePlan                `json:"plan,omitempty"`
	Workspace  uuid.UUID                  `json:"workspace"`
	Project    uuid.UUID                  `json:"project"`
	Branch     string                     `json:"branch,omitempty"`
	Repository string                     `json:"repository,omitempty"`
	Binding    uint64                     `json:"binding_revision,omitempty"`
	Index      string                     `json:"index,omitempty"`
	Status     map[string]string          `json:"status"`
	Entries    []sourceEntry              `json:"entries"`
}
type sourceQuery struct {
	HubOnly  bool                     `json:"hub_only,omitempty"`
	Pull     *githubapp.DocumentProbe `json:"pull,omitempty"`
	Intent   string                   `json:"intent,omitempty"`
	Ticket   uuid.UUID                `json:"ticket,omitempty"`
	Query    string                   `json:"query"`
	Document uuid.UUID                `json:"document,omitempty"`
	Revision int64                    `json:"revision,omitempty"`
}

func (s *sourceList) addMemory(v *db.MemoryView) {
	s.Status["memory"] = "ready"
	s.Index = v.Commit
	for i, e := range s.Entries {
		if e.Kind == "project" && v.Project.ID == e.ID {
			s.Entries[i].Path = v.Project.Slug
		}
	}
	for _, d := range v.Documents {
		entry := sourceEntry{Source: "memory", Kind: d.Type, Scope: d.Scope, ID: d.ID, Path: d.Path, Title: d.Title, Commit: v.Commit}
		if strings.HasPrefix(v.Commit, "dir:") {
			entry.Commit = ""
			entry.Version = v.Commit
			entry.Snapshot = v.Snapshot.String()
		}
		s.Entries = append(s.Entries, entry)
	}
}
func (s *sourceList) selectEntries(q sourceQuery) {
	term := strings.ToLower(strings.TrimSpace(q.Query))
	matched := []sourceEntry{}
	seen := map[[3]string]bool{}
	for _, e := range s.Entries {
		key := [3]string{e.Source, e.Kind, e.ID}
		if e.Kind == "instruction" && e.Source == "hub" {
			key[2] = ""
		}
		if seen[key] {
			s.Status[e.Source] = "conflict"
		}
		seen[key] = true
		if q.Document != uuid.Nil && (e.Source != "hub" || e.ID != q.Document.String() || e.Kind == "project") {
			continue
		}
		if strings.Contains(strings.ToLower(strings.Join([]string{e.ID, e.Kind, e.Title, e.Path, strings.Join(e.Aliases, " ")}, " ")), term) {
			matched = append(matched, e)
		}
	}
	sort.Slice(matched, func(i, j int) bool {
		a, b := matched[i], matched[j]
		if a.Source != b.Source {
			return a.Source < b.Source
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.ID < b.ID
	})
	s.Entries = matched
}

type sourceGuard func() (memory, git, allowed bool)

func (s *ownerServer) documentSources(w http.ResponseWriter, r *http.Request, in remote.Request, who db.MemoryIdentity, guard sourceGuard, envelope *remote.Response) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/json")
	var query sourceQuery
	if in.Project == uuid.Nil || len(in.Task) > 8192 || len(in.Task) > 0 && json.Unmarshal(in.Task, &query) != nil || query.Revision < 0 || query.Revision > 0 && query.Document == uuid.Nil {
		w.WriteHeader(400)
		return
	}
	if query.HubOnly && (strings.TrimSpace(query.Query) == "" || query.Pull != nil || query.Intent != "" || query.Document != uuid.Nil || strings.ContainsRune(query.Query, 0)) {
		w.WriteHeader(400)
		return
	}
	if query.Pull != nil && (query.Document != uuid.Nil || query.Intent != "" || query.Query != "") {
		w.WriteHeader(400)
		return
	}
	if query.Intent != "" && (strings.TrimSpace(query.Intent) == "" || query.Query != "" || query.Document != uuid.Nil) {
		w.WriteHeader(400)
		return
	}
	ctx := r.Context()
	if query.Ticket != uuid.Nil {
		var valid bool
		if err := s.store.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id=$3)", s.store.Workspace, in.Project, query.Ticket).Scan(&valid); err != nil || !valid {
			w.WriteHeader(404)
			return
		}
	}
	mem, git, ok := guard()
	if !ok {
		w.WriteHeader(403)
		return
	}
	ws, p := s.store.Workspace, in.Project
	out := sourceList{Workspace: ws, Project: p, Status: map[string]string{"hub": "ready", "memory": "restricted", "git": "restricted"}}
	q := db.New(s.store.Pool)
	if git && !query.HubOnly && query.Document == uuid.Nil {
		out.Status["git"] = "unavailable"
		if b, err := q.CurrentBinding(ctx, ws, p); err == nil && s.github != nil {
			limited, cancel := context.WithTimeout(ctx, 10*time.Second)
			sha, paths, err := s.github.DocumentPaths(limited, githubapp.MemorySource{RepositoryID: b.Remote.ID, Branch: b.Branch})
			var receipt *githubapp.DocumentReceipt
			if err == nil && query.Pull != nil {
				result, e := s.github.DocumentChange(limited, b, sha, *query.Pull)
				if e == nil {
					for _, name := range paths {
						if name != result.Path && strings.EqualFold(path.Base(name), path.Base(result.Path)) {
							result.Warnings = append(result.Warnings, "review_audience")
							break
						}
					}
					receipt = &result
				} else {
					err = e
				}
			}
			cancel()
			if now, e := q.CurrentBinding(ctx, ws, p); err == nil && e == nil && now == b {
				out.Receipt = receipt
				out.Status["git"] = "ready"
				out.Branch, out.Repository, out.Binding = b.Branch, b.Remote.FullName, b.Revision
				for _, path := range paths {
					out.Entries = append(out.Entries, sourceEntry{Source: "git", Kind: "file", ID: fmt.Sprintf("%d/%s", b.Remote.ID, path), Scope: "repository", Path: path, Commit: sha})
				}
			}
		}
	}
	var name string
	if err := s.store.Pool.QueryRow(ctx, "SELECT name FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived", ws, p).Scan(&name); err != nil {
		w.WriteHeader(404)
		return
	}
	if !query.HubOnly {
		out.Entries = append(out.Entries, sourceEntry{Source: "hub", Kind: "project", Scope: "project", ID: p.String(), Title: name})
	}
	rows, err := s.store.Pool.Query(ctx, `SELECT d.id,d.kind,coalesce(r.title,d.title),d.row_version,coalesce(d.published,0),coalesce(r.revision,0),d.archived,
 ARRAY(SELECT DISTINCT old.title FROM document_revisions old WHERE old.workspace_id=d.workspace_id AND old.project_id=d.project_id AND old.document_id=d.id AND old.title<>d.title AND old.title<>'' ORDER BY old.title)
 FROM documents d LEFT JOIN document_revisions r ON r.workspace_id=d.workspace_id AND r.project_id=d.project_id AND r.document_id=d.id AND r.revision=$3
 WHERE d.workspace_id=$1 AND d.project_id=$2 AND ($4::uuid='00000000-0000-0000-0000-000000000000' OR d.id=$4) AND (NOT d.archived OR d.id=$4) AND ($3=0 OR r.revision IS NOT NULL)
 AND (NOT $5::boolean OR d.title=$6 OR EXISTS (SELECT 1 FROM document_revisions old WHERE old.workspace_id=d.workspace_id AND old.project_id=d.project_id AND old.document_id=d.id AND old.title=$6))`, ws, p, query.Revision, query.Document, query.HubOnly, strings.TrimSpace(query.Query))
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer rows.Close()
	for rows.Next() {
		d := sourceEntry{Source: "hub", Scope: "project"}
		var id uuid.UUID
		if rows.Scan(&id, &d.Kind, &d.Title, &d.Draft, &d.Published, &d.Pinned, &d.Archived, &d.Aliases) != nil {
			w.WriteHeader(503)
			return
		}
		d.ID = id.String()
		out.Entries = append(out.Entries, d)
	}
	if rows.Err() != nil {
		w.WriteHeader(503)
		return
	}
	if mem && !query.HubOnly && query.Document == uuid.Nil {
		out.Status["memory"] = "unavailable"
		if s.hasLibrary() {
			idx := s.libraryIndex()
			if err := s.memoryReadiness(ctx, idx); err == nil {
				if view, err := idx.View(ctx, who, true); err == nil {
					if active, err := idx.Active(ctx); err == nil && active.ID == view.Snapshot {
						out.addMemory(view)
					}
				}
			} else if err == errMemoryLag {
				out.Status["memory"] = "stale"
			}
		}
	}
	out.selectEntries(query)
	if query.Pull != nil {
		out.Entries = []sourceEntry{}
	}
	if query.Document != uuid.Nil && len(out.Entries) == 1 {
		u := &documentUsage{Unknown: []string{"other_projects", "external_references"}}
		u.Relations, err = q.DocumentRelations(ctx, ws, p, query.Document)
		if err == nil {
			u.Blocking, err = db.QueryRows(ctx, s.store.Pool, pgx.RowTo[string], documentImpact, ws, p, query.Document, true, false, "")
		}
		if err == nil {
			u.Adoptions, err = db.QueryRows(ctx, s.store.Pool, pgx.RowTo[string], db.BoardView+`
 SELECT w.id::text FROM ticket_work w
 LEFT JOIN edits e ON e.ticket_id=w.id
 LEFT JOIN workspace_evidence r ON r.workspace_id=$1 AND r.collection='tickets' AND r.source_id=w.id::text AND r.record->>'project_id'=$2::uuid::text
 WHERE w.workspace_id=$1 AND w.project_id=$2 AND (coalesce(e.ticket::jsonb,r.record::jsonb)->'definition'->'spec_ids') ? $3::uuid::text ORDER BY w.id`, ws, p, query.Document)
		}
		if err != nil {
			w.WriteHeader(503)
			return
		}
		out.Usage = u
	}
	if query.Intent != "" {
		plan := out.preview(query.Intent)
		out.Plan = &plan
		out.Entries = []sourceEntry{}
	}
	if m, g, allowed := guard(); !allowed || mem && !m || git && !g {
		w.WriteHeader(403)
		return
	}
	if envelope != nil {
		envelope.Context, err = json.Marshal(out)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		_ = json.NewEncoder(w).Encode(envelope)
	} else {
		_ = json.NewEncoder(w).Encode(out)
	}
}

func (s *ownerServer) browserSources(w http.ResponseWriter, r *http.Request, session string) {
	var in remote.Request
	if !readLimited(w, r, &in, 16384) {
		w.WriteHeader(400)
		return
	}
	s.documentSources(w, r, in, db.MemoryIdentity{Project: in.Project}, func() (bool, bool, bool) {
		var enabled bool
		err := s.store.Pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT FROM owner_memory_reads WHERE workspace_id=$1 AND session_id=$2 AND project_id=$3)
 FROM owner_sessions WHERE workspace_id=$1 AND id=$2 AND revoked_at IS NULL AND expires_at>now()`, s.store.Workspace, session, in.Project).Scan(&enabled)
		return enabled, true, err == nil
	}, nil)
}
