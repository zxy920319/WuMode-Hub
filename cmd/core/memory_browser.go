package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

// A document path belongs to the indexed Memory repository, never the
// project checkout. Do not turn a failed lookup into a guessed destination.
func memoryBlobURL(remote repository.Remote, commit, file string) string {
	if !remote.Valid() || !memoryCommit.MatchString(commit) || !fs.ValidPath(file) || file == "." || strings.Contains(file, "\\") {
		return ""
	}
	u := url.URL{Scheme: "https", Host: "github.com", Path: "/" + remote.FullName + "/blob/" + commit + "/" + file}
	return u.String()
}

var memoryCommit = regexp.MustCompile(`^[a-f0-9]{40}$`)

type memoryNode struct{ ID, Title, Kind, Origin, Path, Updated, Revision string }
type memoryEdge struct{ From, To, Kind, Evidence string }
type library struct {
	Nodes []memoryNode
	Edges []memoryEdge
}
type sourceDoc struct{ ID, Text, Updated, Revision, Source, Task, Spec, Category, Ref string }

// A completion cites a specific immutable source. Do not infer use from search.
var citation = regexp.MustCompile(`\[memory:([^@[:space:]]+)@([a-f0-9]{40}|dir:[a-f0-9]{64})\]`)

func (l *library) citations(ticket, evidence string, allowed map[string]bool) {
	if ticket == "" {
		return
	}
	seen := map[string]bool{}
	for _, match := range citation.FindAllStringSubmatch(evidence, -1) {
		if allowed[match[1]] && !seen[match[0]] {
			l.Edges = append(l.Edges, memoryEdge{ticket, match[1], "AI 引用", match[0]})
			seen[match[0]] = true
		}
	}
}

func destinations(raw string) []string {
	if !strings.Contains(raw, "[") {
		return nil
	}
	var result []string
	tree := goldmark.DefaultParser().Parse(text.NewReader([]byte(raw)))
	_ = ast.Walk(tree, func(node ast.Node, enter bool) (ast.WalkStatus, error) {
		if image, ok := node.(*ast.Image); ok && enter {
			dest, _, _ := strings.Cut(string(image.Destination), "#")
			if dest != "" {
				result = append(result, dest)
			}
		}
		if link, ok := node.(*ast.Link); ok && enter {
			dest, _, _ := strings.Cut(string(link.Destination), "#")
			if dest != "" {
				result = append(result, dest)
			}
		}
		return ast.WalkContinue, nil
	})
	return result
}
func (l *library) connect(docs []sourceDoc, aliases map[string]string) {
	paths := map[string]string{}
	ids := map[string]bool{}
	for _, n := range l.Nodes {
		ids[n.ID] = true
		if n.Path != "" {
			paths[n.Path] = n.ID
		}
	}
	seen := map[memoryEdge]bool{}
	add := func(from, to, kind, evidence string) {
		e := memoryEdge{from, to, kind, evidence}
		if ids[from] && ids[to] && from != to && !seen[e] {
			seen[e] = true
			l.Edges = append(l.Edges, e)
		}
	}
	for _, d := range docs {
		for _, dest := range destinations(d.Text) {
			target := paths[path.Clean(strings.TrimPrefix(dest, "/"))]
			if target == "" {
				target = paths[path.Join(path.Dir(d.Source), dest)]
			}
			if ids[dest] && !strings.HasPrefix(dest, "hub:") {
				target = dest
			}
			add(d.ID, target, "引用", "Markdown · "+dest)
		}
		add(aliases[d.Task], d.ID, "产生", "source.ticket_id / source.task_id")
		if ref := aliases[d.Ref]; ref != "" {
			add(d.ID, ref, "来源", "source.ref")
		}
		add(d.ID, aliases[d.Spec], "依据", "source.spec_id")
	}
}
func (s *ownerServer) memoryLibrary(ctx context.Context, v *db.MemoryView, hub bool) (library, error) {
	l := library{[]memoryNode{}, []memoryEdge{}}
	pool := s.store.Pool
	ids := make([]string, 0, len(v.Documents))
	for id := range v.Documents {
		ids = append(ids, id)
	}
	docs, err := db.QueryRows(ctx, pool, pgx.RowToStructByPos[sourceDoc], `SELECT document_id,markdown,coalesce(metadata->>'updated_at',''),coalesce(metadata->>'revision',''),path,
 coalesce(metadata#>>'{source,ticket_id}',metadata#>>'{source,task_id}',''),coalesce(metadata#>>'{source,spec_id}',''),
 coalesce(metadata->>'category',''),case when metadata#>>'{source,system}'='wumode' then coalesce(metadata#>>'{source,ref}','') else '' end
 FROM memory_documents WHERE workspace_id=$1 AND snapshot_id=$2 AND document_id=ANY($3) ORDER BY 3 DESC,1`, v.Workspace, v.Snapshot, ids)
	if err != nil {
		return l, err
	}
	for _, d := range docs {
		item := v.Documents[d.ID]
		origin := item.ProjectID
		if origin == "" {
			origin = item.SpaceID
		}
		if origin == "" {
			origin = item.Scope
		}
		kind := item.Type
		if d.Category == "lesson" || strings.Contains(item.Path, "/lessons/") {
			kind = "lesson"
		}
		l.Nodes = append(l.Nodes, memoryNode{item.ID, item.Title, kind, origin, item.Path, d.Updated, d.Revision})
	}
	aliases := map[string]string{}
	if hub {
		rows, err := pool.Query(ctx, `SELECT id::text,title,published::text FROM documents WHERE workspace_id=$1 AND project_id=$2 AND kind='spec' AND published IS NOT NULL AND NOT archived ORDER BY id`, v.Workspace, v.Project.ID)
		if err != nil {
			return l, err
		}
		for rows.Next() {
			var id, title, rev string
			if err = rows.Scan(&id, &title, &rev); err != nil {
				rows.Close()
				return l, err
			}
			aliases[id] = "hub:spec:" + id
			l.Nodes = append(l.Nodes, memoryNode{ID: aliases[id], Title: title, Kind: "Spec", Origin: v.Project.ID, Revision: rev})
		}
		if rows.Err() != nil {
			return l, rows.Err()
		}
		rows, err = pool.Query(ctx, db.BoardView+` SELECT w.id::text,num.ticket_key,coalesce(ed.ticket->>'title',c.title,r.record->>'title',num.ticket_key),
 ARRAY(SELECT json_array_elements_text(nullif((coalesce(ed.ticket,r.record)->'definition'->'spec_ids')::text,'null')::json))
 FROM ticket_work w JOIN ticket_numbers num ON (num.workspace_id,num.project_id,num.ticket_id)=(w.workspace_id,w.project_id,w.id)
 LEFT JOIN edits ed ON ed.ticket_id=w.id
 LEFT JOIN workspace_evidence r ON r.workspace_id=w.workspace_id AND r.collection='tickets' AND r.source_id=w.id::text AND r.record->>'project_id'=w.project_id::text
 LEFT JOIN owner_captures c ON c.workspace_id=w.workspace_id AND c.project_id=w.project_id AND c.id=w.id
 WHERE w.workspace_id=$1 AND w.project_id=$2 AND coalesce(ed.ticket->>'board_archive','false')!='true' ORDER BY num.ticket_key`, v.Workspace, v.Project.ID)
		if err != nil {
			return l, err
		}
		for rows.Next() {
			var id, key, title string
			var specs []string
			if err = rows.Scan(&id, &key, &title, &specs); err != nil {
				rows.Close()
				return l, err
			}
			node := "hub:ticket:" + id
			aliases[key] = node
			aliases[id] = node
			l.Nodes = append(l.Nodes, memoryNode{ID: node, Title: key + " · " + title, Kind: "Ticket", Origin: v.Project.ID})
			for _, spec := range specs {
				if dest := aliases[spec]; dest != "" {
					l.Edges = append(l.Edges, memoryEdge{node, dest, "依据", "Hub · spec_ids"})
				}
			}
		}
		if rows.Err() != nil {
			return l, rows.Err()
		}
	}
	l.connect(docs, aliases)
	if hub {
		rows, err := pool.Query(ctx, `SELECT e.ticket_id::text,x.payload->'evidence' FROM execution_results x JOIN executions e ON (e.workspace_id,e.project_id,e.id)=(x.workspace_id,x.project_id,x.execution_id)
 WHERE x.workspace_id=$1 AND x.project_id=$2 AND e.state='completed' AND (x.payload->>'evidence') LIKE '%[memory:%'`, v.Workspace, v.Project.ID)
		if err != nil {
			return l, err
		}
		allowed := map[string]bool{}
		for _, id := range ids {
			allowed[id] = true
		}
		for rows.Next() {
			var task string
			var evidence map[string]string
			if err = rows.Scan(&task, &evidence); err != nil {
				rows.Close()
				return l, err
			}
			for _, value := range evidence {
				l.citations(aliases[task], value, allowed)
			}
		}
		if rows.Err() != nil {
			return l, rows.Err()
		}
	}
	return l, nil
}

func (s *ownerServer) browserMemory(w http.ResponseWriter, r *http.Request, session string) {
	w.Header().Set("Cache-Control", "no-store")
	var in struct {
		Project                           uuid.UUID
		Action, Document, Snapshot, Query string
	}
	if !readLimited(w, r, &in, 8192) || in.Project == uuid.Nil {
		memoryError(w, 400)
		return
	}
	ctx, pool, ws := r.Context(), s.store.Pool, s.store.Workspace
	if !s.hasLibrary() && in.Action != "disable" {
		memoryError(w, 503)
		return
	}
	args := []any{ws, session, in.Project}
	if in.Action == "enable" || in.Action == "disable" {
		sql := "DELETE FROM owner_memory_reads WHERE workspace_id=$1 AND session_id=$2 AND project_id=$3"
		if in.Action == "enable" {
			sql = "INSERT INTO owner_memory_reads SELECT $1,$2,id FROM projects WHERE workspace_id=$1 AND id=$3 AND NOT archived ON CONFLICT DO NOTHING"
		}
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			memoryError(w, 503)
			return
		}
		w.WriteHeader(204)
		return
	}
	granted := func() bool {
		var enabled bool
		e := pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM owner_memory_reads a WHERE a.workspace_id=$1 AND a.session_id=$2 AND a.project_id=$3)
        FROM projects p JOIN owner_sessions o ON o.workspace_id=p.workspace_id
        WHERE p.workspace_id=$1 AND o.id=$2 AND p.id=$3 AND NOT p.archived AND o.revoked_at IS NULL AND o.expires_at>now()`, args...).Scan(&enabled)
		switch {
		case errors.Is(e, pgx.ErrNoRows):
			w.WriteHeader(403)
		case e != nil:
			memoryError(w, 503)
		case !enabled:
			w.Header().Set("WuMode-Memory-State", "browser_disabled")
			w.WriteHeader(403)
		default:
			return true
		}
		return false
	}
	if !granted() {
		return
	}
	index := s.libraryIndex()
	if s.memoryDir != "" && in.Action == "document" && in.Snapshot == "source" {
		d, version, e := index.DirectoryOriginal(ctx, s.memoryDir, db.MemoryIdentity{Project: in.Project}, in.Document)
		if errors.Is(e, pgx.ErrNoRows) {
			memoryError(w, 404)
			return
		}
		if e != nil {
			memoryError(w, 503)
			return
		}
		if !granted() {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(memoryResult{"source": "directory", "version": version, "index_state": "bypassed", "markdown": d.Markdown, "path": d.Path, "document_id": d.ID})
		return
	}
	if readiness := s.memoryReadiness(ctx, index); readiness != nil {
		memoryUnavailable(w, readiness)
		return
	}
	var v *db.MemoryView
	var err error
	if in.Action == "charter" {
		v, err = charterView(ctx, index, db.MemoryIdentity{Project: in.Project})
	} else {
		v, err = index.View(ctx, db.MemoryIdentity{Project: in.Project}, true)
	}
	if err != nil {
		memoryError(w, 503)
		return
	}
	if in.Snapshot != "" && in.Snapshot != v.Snapshot.String() {
		memoryError(w, 409)
		return
	}
	out := memoryResult{"snapshot": v.Snapshot, "local": s.localMemory != nil || s.memoryDir != ""}
	s.describeLibrary(out, v)
	q := db.New(pool)
	switch in.Action {
	case "charter":
		if s.localMemory == nil && s.memoryDir == "" {
			memoryError(w, 503)
			return
		}
		ref := sharedCharter(v)
		if !s.currentCharter(ctx, ref) {
			memoryError(w, 409)
			return
		}
		out["shared_charter"] = ref
	case "library":
		out["library"], err = s.memoryLibrary(ctx, v, true)
	case "document":
		if in.Snapshot == "" {
			memoryError(w, 400)
			return
		}
		if in.Document == "reference:wumode-collaboration" && s.memoryDir == "" {
			if s.github == nil && s.localMemory == nil && s.memoryDir == "" {
				memoryError(w, 503)
				return
			}
			var tip string
			var e error
			if s.localMemory != nil {
				tip, e = s.localMemory.Head(ctx)
			} else {
				tip, e = s.github.MemoryTip(ctx, *s.memorySource)
			}
			if e != nil {
				memoryError(w, 503)
				return
			}
			if tip != v.Commit {
				memoryError(w, 409)
				return
			}
		}
		d, e := q.MemoryDocument(ctx, v, in.Document)
		err = e
		out["markdown"] = d.Markdown
		if err == nil && s.localMemory == nil && s.memoryDir == "" && s.github != nil {
			// Only resolve an explicitly opened document, never a polling request.
			lookup, cancel := context.WithTimeout(ctx, 2*time.Second)
			remote, lookupErr := s.github.Repository(lookup, s.memorySource.RepositoryID)
			cancel()
			if lookupErr == nil {
				if link := memoryBlobURL(remote, v.Commit, d.Path); link != "" {
					out["source_url"] = link
				}
			}
		}
	case "search":
		if strings.TrimSpace(in.Query) == "" {
			memoryError(w, 400)
			return
		}
		hits, e := q.SearchMemory(ctx, ws, v.Snapshot, (memoryRequest{}).allowed(v), in.Query, 50)
		err = e
		ids := []string{}
		for _, hit := range hits {
			ids = append(ids, hit.DocumentID)
		}
		out["hits"] = ids
	case "check":
	default:
		memoryError(w, 400)
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		memoryError(w, 404)
		return
	}
	active, e := index.Active(ctx)
	if err != nil || e != nil {
		memoryError(w, 503)
		return
	}
	if active.ID != v.Snapshot || s.memoryDir != "" && s.memoryReadiness(ctx, index) != nil {
		memoryError(w, 409)
		return
	}
	if !granted() {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}
