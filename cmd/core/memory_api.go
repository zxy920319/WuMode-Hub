package main

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
)

const memoryPrefix = "/api/memory/v1/"

type memoryResult map[string]any

func memoryUnavailable(w http.ResponseWriter, err error) {
	if errors.Is(err, errMemoryLag) {
		w.Header().Set("WuMode-Memory-State", "index_lag")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(503)
		_ = json.NewEncoder(w).Encode(memoryResult{"code": "index_lag", "message": "Memory index is catching up"})
		return
	}
	memoryError(w, 503)
}
func memoryError(w http.ResponseWriter, status int) {
	code := map[int]string{400: "invalid_request", 401: "unauthenticated", 404: "not_found", 409: "snapshot_changed", 422: "budget_exceeded", 503: "unavailable"}[status]
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(memoryResult{"code": code, "message": http.StatusText(status)})
}

func (req memoryRequest) memoryFields(d knowledge.Document) memoryResult {
	origin := memoryResult{"scope": d.Scope}
	if d.ProjectID != "" {
		origin["project_id"] = d.ProjectID
	}
	if d.SpaceID != "" {
		origin["space_id"] = d.SpaceID
	}
	// Resolve detail only from the already authorized document, never request selectors.
	if req.detailed {
		switch d.Scope {
		case "repository":
			if d.RepositoryID != "" {
				origin["repository_id"] = d.RepositoryID
			}
		case "component":
			if d.ComponentID != "" {
				origin["component_id"] = d.ComponentID
			}
		}
	}
	return memoryResult{"document_id": d.ID, "path": d.Path, "title": d.Title, "origin": origin}
}

func (req memoryRequest) memoryPassage(v *db.MemoryView, c knowledge.Chunk) memoryResult {
	out := req.memoryFields(v.Documents[c.DocumentID])
	out["chunk_id"], out["heading_path"], out["start_line"], out["end_line"] = c.ID, c.HeadingPath, c.StartLine, c.EndLine
	out["text"] = c.Text
	if strings.HasPrefix(v.Commit, "dir:") {
		out["citation"] = memoryResult{"document_id": c.DocumentID, "chunk_id": c.ID, "snapshot": v.Snapshot, "version": v.Commit, "heading_path": c.HeadingPath, "start_line": c.StartLine, "end_line": c.EndLine}
	}
	return out
}

type memoryRequest struct {
	detailed                     bool
	kind, id, snapshot           string
	concepts                     []string
	query, repository, component string
	budget                       int
	types                        []string
	limit                        int
	project                      uuid.UUID
	shared                       bool
}

func parseMemoryPost(r *http.Request, kind string) (memoryRequest, bool) {
	req := memoryRequest{kind: kind, shared: true, limit: 10}
	if media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || media != "application/json" {
		return req, false
	}
	var project string
	fields := map[string]any{"project_id": &project, "include_shared": &req.shared, "query": &req.query, "types": &req.types, "limit": &req.limit}
	if kind == "ideas" || kind == "artifacts" {
		delete(fields, "types")
		fields["concepts"] = &req.concepts
	}
	if kind == "graph" {
		fields = map[string]any{"project_id": &project, "include_shared": &req.shared}
		req.query = "graph"
	}
	if kind == "context" {
		fields = map[string]any{"project_id": &project, "include_shared": &req.shared, "task": &req.query, "token_budget": &req.budget, "repository_id": &req.repository, "component_id": &req.component}
	}
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return req, false
	}
	for dec.More() {
		key, err := dec.Token()
		name, ok := key.(string)
		var raw json.RawMessage
		if err != nil || !ok || fields[name] == nil || dec.Decode(&raw) != nil || string(raw) == "null" || json.Unmarshal(raw, fields[name]) != nil {
			return req, false
		}
		delete(fields, name)
	}
	if t, err := dec.Token(); err != nil || t != json.Delim('}') || dec.Decode(new(any)) != io.EOF {
		return req, false
	}
	if kind == "context" && (req.budget < 1 || req.budget > 128000 || fields["repository_id"] == nil && req.repository == "" || fields["component_id"] == nil && req.component == "") {
		return req, false
	}
	if kind == "ideas" || kind == "artifacts" {
		if len(req.concepts) > 8 {
			return req, false
		}
		for _, term := range append(req.concepts, req.query) {
			if strings.TrimSpace(term) == "" || len(term) > 512 || strings.ContainsRune(term, 0) {
				return req, false
			}
		}
	}
	seen := map[string]bool{}
	if req.types != nil && len(req.types) == 0 {
		return req, false
	}
	for _, typ := range req.types {
		if typ == "" || seen[typ] {
			return req, false
		}
		seen[typ] = true
	}
	id, err := uuid.Parse(project)
	req.project = id
	return req, err == nil && id != uuid.Nil && strings.EqualFold(id.String(), project) && req.query != "" && !strings.ContainsRune(req.query, 0) && req.limit >= 1 && req.limit <= 50
}

func (req memoryRequest) allowed(v *db.MemoryView) []string {
	types := map[string]bool{}
	for _, typ := range req.types {
		types[typ] = true
	}
	var ids []string
	for id, d := range v.Documents {
		if len(types) == 0 || types[d.Type] {
			ids = append(ids, id)
		}
	}
	return ids
}

func parseMemory(r *http.Request) (memoryRequest, bool) {
	req, ok := parseMemoryRoute(r)
	if !ok {
		return req, false
	}
	switch req.kind {
	case "documents", "chunks", "search", "context":
		if len(r.Header.Values("X-Memory-Origin")) != 0 {
			if !single(r, "X-Memory-Origin", "detailed") {
				return req, false
			}
			req.detailed = true
		}
	}
	return req, true
}

func parseMemoryRoute(r *http.Request) (memoryRequest, bool) {
	var req memoryRequest
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, memoryPrefix), "/")
	// Split before decoding the ID. A literal %2F must remain distinct from a slash.
	if r.Method == "GET" && strings.HasPrefix(r.URL.EscapedPath(), memoryPrefix+"documents/") {
		segment := strings.TrimPrefix(r.URL.EscapedPath(), memoryPrefix+"documents/")
		if strings.Contains(segment, "/") {
			return req, false
		}
		id, err := url.PathUnescape(segment)
		if err != nil || !utf8.ValidString(id) || strings.ContainsRune(id, 0) {
			return req, false
		}
		parts = []string{"documents", id}
	}
	if r.Method == "POST" && len(parts) == 1 && (parts[0] == "graph" || parts[0] == "artifacts" || parts[0] == "ideas" || parts[0] == "search" || parts[0] == "context") && r.URL.RawQuery == "" {
		return parseMemoryPost(r, parts[0])
	}
	if r.Method != "GET" || len(parts) < 2 || parts[1] == "" {
		return req, false
	}
	req.kind = parts[0]
	req.id = parts[1]
	req.shared = true
	var project string
	switch req.kind {
	case "projects":
		if len(parts) != 3 || parts[2] != "spaces" || r.URL.RawQuery != "" {
			return req, false
		}
		project = req.id
	case "documents", "chunks":
		if len(parts) != 2 {
			return req, false
		}
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			return req, false
		}
		for key, list := range q {
			if len(list) != 1 || list[0] == "" {
				return req, false
			}
			switch key {
			case "include_shared":
				if list[0] != "false" && list[0] != "true" {
					return req, false
				}
				req.shared = list[0] == "true"
			case "project_id":
				project = list[0]
			case "snapshot":
				req.snapshot = list[0]
			default:
				return req, false
			}
		}
		if req.snapshot == "" {
			return req, false
		}
	default:
		return req, false
	}
	id, err := uuid.Parse(project)
	req.project = id
	return req, err == nil && id != uuid.Nil && strings.EqualFold(id.String(), project)
}

func (s *ownerServer) memoryAPI(w http.ResponseWriter, r *http.Request) {
	raw := r.Header.Get("Authorization")
	token, ok := strings.CutPrefix(raw, "Bearer ")
	if !ok || token == "" || !single(r, "Authorization", raw) || len(r.Header.Values("Cookie")) != 0 {
		memoryError(w, 401)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Add("Vary", "X-Memory-Origin")
	req, ok := parseMemory(r)
	if !ok {
		memoryError(w, 400)
		return
	}
	ctx := r.Context()
	grants := db.Grants{Owners: s.store, Keys: s.keys}
	who, err := grants.AuthorizeMemory(ctx, req.project, token)
	if errors.Is(err, db.ErrGrant) {
		memoryError(w, 401)
		return
	}
	if err != nil || !s.hasLibrary() {
		memoryError(w, 503)
		return
	}
	index := s.libraryIndex()
	if s.memoryDir != "" && req.kind == "documents" && req.snapshot == "source" {
		d, version, e := index.DirectoryOriginal(ctx, s.memoryDir, who, req.id)
		if errors.Is(e, pgx.ErrNoRows) {
			memoryError(w, 404)
			return
		}
		if e != nil {
			memoryError(w, 503)
			return
		}
		if e = db.New(s.store.Pool).CheckMemorySession(ctx, index.Workspace, who.Device, who.Project, who.Grant); e != nil {
			memoryError(w, 401)
			return
		}
		out := req.memoryFields(d)
		out["source"], out["version"], out["index_state"], out["markdown"] = "directory", version, "bypassed", d.Markdown
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
		return
	}
	if readiness := s.memoryReadiness(ctx, index); readiness != nil {
		memoryUnavailable(w, readiness)
		return
	}
	v, err := index.View(ctx, who, req.shared)
	if errors.Is(err, pgx.ErrNoRows) {
		memoryError(w, 404)
		return
	}
	if err != nil {
		memoryError(w, 503)
		return
	}
	q := db.New(s.store.Pool)
	var out memoryResult
	switch req.kind {
	case "graph":
		out = memoryResult{}
		out["library"], err = s.memoryLibrary(ctx, v, false)
	case "projects":
		includes := []string{}
		for _, id := range v.Project.Includes {
			if _, ok := v.Documents[id]; ok {
				includes = append(includes, id)
			}
		}
		out = memoryResult{"project_id": v.Project.ID, "spaces": append([]string{}, v.Project.Spaces...), "includes": includes}
	case "context":
		out, err = req.buildContext(ctx, q, v)
		if errors.Is(err, knowledge.ErrInstructionConflict) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(409)
			_ = json.NewEncoder(w).Encode(memoryResult{"code": "instruction_conflict", "message": "Conflicting published instructions"})
			return
		}
		if errors.Is(err, errMemoryBudget) {
			memoryError(w, 422)
			return
		}
	case "artifacts":
		var hits []map[string]any
		hits, err = q.MemoryArtifacts(ctx, v, who, append([]string{req.query}, req.concepts...), req.limit)
		out = memoryResult{"hits": hits, "mode": "expanded_lexical"}
	case "ideas":
		var hits []map[string]any
		hits, err = q.MemoryIdeas(ctx, v, append([]string{req.query}, req.concepts...), req.shared, req.limit)
		out = memoryResult{"hits": hits, "mode": "expanded_lexical"}
	case "search":
		var chunks []knowledge.Chunk
		chunks, err = q.SearchMemory(ctx, v.Workspace, v.Snapshot, req.allowed(v), req.query, req.limit)
		hits := make([]memoryResult, 0, len(chunks))
		for _, c := range chunks {
			hit := req.memoryPassage(v, c)
			delete(hit, "text")
			excerpt := []rune(c.Text)
			hit["excerpt"] = string(excerpt[:min(240, len(excerpt))])
			hits = append(hits, hit)
		}
		out = memoryResult{"hits": hits, "mode": db.MemoryMode}
	case "documents":
		var d knowledge.Document
		d, err = q.MemoryDocument(ctx, v, req.id)
		out = req.memoryFields(d)
		out["markdown"] = d.Markdown
	case "chunks":
		var c knowledge.Chunk
		c, err = q.MemoryChunk(ctx, v, req.id)
		out = req.memoryPassage(v, c)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		memoryError(w, 404)
		return
	}
	if err != nil {
		memoryError(w, 503)
		return
	}
	active, err := index.Active(ctx)
	if err != nil {
		memoryUnavailable(w, s.memoryReadiness(ctx, index))
		return
	}
	if active.ID != v.Snapshot || s.memoryDir != "" && s.memoryReadiness(ctx, index) != nil {
		memoryError(w, 409)
		return
	}
	// Expansion, graph construction and context lookup may span a revocation.
	// Recheck the exact grant before releasing any protected result.
	if e := q.CheckMemorySession(ctx, v.Workspace, who.Device, who.Project, who.Grant); e != nil {
		if errors.Is(e, pgx.ErrNoRows) {
			memoryError(w, 401)
		} else {
			memoryError(w, 503)
		}
		return
	}
	if req.snapshot != "" && req.snapshot != v.Snapshot.String() {
		memoryError(w, 409)
		return
	}
	// spaces is the inexpensive active-view check after a multi-read handoff.
	out["snapshot"] = v.Snapshot.String()
	s.describeLibrary(out, v)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}
