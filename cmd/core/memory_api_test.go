package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/compat"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/githubapp"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
)

func testMemoryAPI(t *testing.T, h *ownerServer, p, member uuid.UUID, token string) func() {
	t.Helper()
	ctx := t.Context()
	old := h.memorySource
	t.Cleanup(func() { h.memorySource = old })
	h.memorySource = &githubapp.MemorySource{RepositoryID: 42, Branch: "main"}
	index := h.store.MemoryIndex(42, "main")
	_, err := h.store.Pool.Exec(ctx, "INSERT INTO memory_sources VALUES($1,$2,42,'main')", index.Workspace, index.Source)
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string, want int) memoryResult {
		t.Helper()
		req := httptest.NewRequest("GET", memoryPrefix+path, nil)
		req.Host = "core.test"
		req.TLS = &tls.ConnectionState{}
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var out memoryResult
		if rec.Code != want || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("GET %s: %d want %d", path, rec.Code, want)
		}
		t.Logf("MI_RESPONSE %s %d %s", strings.Split(path, "/")[0], want, rec.Body.String())
		return out
	}
	post := func(route, body string, want int) memoryResult {
		t.Helper()
		req := httptest.NewRequest("POST", memoryPrefix+route, strings.NewReader(body))
		req.Host = "core.test"
		req.TLS = &tls.ConnectionState{}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Origin", h.origin)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var result memoryResult
		if rec.Code != want || json.Unmarshal(rec.Body.Bytes(), &result) != nil {
			t.Fatalf("%s: %d want %d", route, rec.Code, want)
		}
		t.Logf("MI_RESPONSE %s %d %s", route, want, rec.Body.String())
		return result
	}
	search := "{\"project_id\":\"" + p.String() + "\",\"query\":\"Shared\""
	post("search", search+"}", 503)
	spaces := "projects/" + p.String() + "/spaces"
	get(spaces, 503)
	a := strings.Repeat("a", 40)
	project := knowledge.Project{ID: p.String(), Slug: "demo", Spaces: []string{"demo"}, Includes: []string{"spec:demo"}}
	doc := knowledge.Document{ID: "project:" + p.String(), Path: "data/projects/demo/project.md", Type: "project", Title: "Demo", Scope: "project", ProjectID: p.String(), Markdown: "# Demo", Body: "# Demo", BodyLine: 1}
	shared := knowledge.Document{ID: "spec:demo", Path: "data/spaces/demo/spec.md", Type: "spec", Title: "Shared", Scope: "space", SpaceID: "demo", Markdown: "# Shared", Body: "# Shared", BodyLine: 1}
	c := &knowledge.Corpus{Registry: &knowledge.Registry{Projects: map[string]knowledge.Project{project.ID: project}, Spaces: map[string]knowledge.Space{"demo": {ID: "demo", Name: "Demo"}}}, Commit: a, Documents: map[string]knowledge.Document{doc.ID: doc, shared.ID: shared}, Blobs: map[string]string{doc.Path: a, shared.Path: a}}
	c.Registry.Projects[member.String()] = knowledge.Project{ID: member.String(), Slug: "member", Spaces: []string{"other"}}
	c.Registry.Spaces["other"] = knowledge.Space{ID: "other", Name: "Other"}
	extra := doc
	extra.ProjectID = member.String()
	extra.ID = "project:" + member.String()
	extra.Path = "data/projects/member/project.md"
	c.Documents[extra.ID] = extra
	c.Blobs[extra.Path] = a
	for _, name := range []string{"only", "hidden"} {
		d := shared
		d.ID = "spec:" + name
		d.SpaceID = "other"
		d.Path = "data/spaces/other/" + name + ".md"
		c.Documents[d.ID] = d
		c.Blobs[d.Path] = a
	}
	project.Includes = []string{"spec:only"}
	c.Registry.Projects[p.String()] = project
	target, err := index.Target(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	id, err := index.Publish(ctx, target, c)
	if err != nil {
		t.Fatal(err)
	}
	testMemoryBrowser(t, h, p)
	graph := post("graph", `{"project_id":"`+p.String()+`"}`, 200)
	encoded, _ := json.Marshal(graph)
	if !strings.Contains(string(encoded), "spec:demo") || strings.Contains(string(encoded), "spec:hidden") || strings.Contains(string(encoded), extra.ID) {
		t.Fatal("graph visibility")
	}
	if compat.Getenv("WUMODE_TEST_MEMORY_SCALE") == "1" {
		who, e := (db.Grants{Owners: h.store, Keys: h.keys}).AuthorizeMemory(ctx, p, token)
		if e != nil {
			t.Fatal(e)
		}
		memoryScale(t, index, id, who)
	}
	func() {
		iid := uuid.New()
		run := func(sql string, args ...any) {
			if _, err := h.store.Pool.Exec(ctx, sql, append([]any{index.Workspace, iid}, args...)...); err != nil {
				t.Fatal(err)
			}
		}
		run(`INSERT INTO ideas(workspace_id,id,version,data) VALUES($1,$2,1,'{"title":"sensor offline","status":"Active","context":[{"text":"obsolete","source":"secret"}]}')`)
		defer run("DELETE FROM ideas WHERE workspace_id=$1 AND id=$2")
		defer run("DELETE FROM idea_links WHERE workspace_id=$1 AND src=$2")
		run(`INSERT INTO idea_events(workspace_id,idea_id,version,id,actor_id,kind,snapshot) SELECT workspace_id,id,1,id,id,'capture',data FROM ideas WHERE workspace_id=$1 AND id=$2`)
		defer run("DELETE FROM idea_events WHERE workspace_id=$1 AND idea_id=$2")
		run(`INSERT INTO idea_artifacts(workspace_id,project_id,id,revision,idea_id,content_version,metadata) VALUES($1,$3,$2,1,$2,1,jsonb_build_object('idea_id',$2::uuid,'artifact_id',$2::uuid,'description','service topology','type','mermaid','revision',1,'content_version',1,'missing','pending'))`, p)
		defer run("DELETE FROM idea_artifacts WHERE workspace_id=$1 AND idea_id=$2")
		lookup := search + `,"concepts":["topology"]}`
		if len(post("artifacts", lookup, 200)["hits"].([]any)) != 1 {
			t.Fatal("missing semantic artifact")
		}
		hits := func(term string, shared bool, want int) []any {
			input := fmt.Sprintf(`{"project_id":"%s","query":"device disconnected","concepts":[%q],"include_shared":%t}`, p, term, shared)
			got := post("ideas", input, 200)["hits"].([]any)
			if len(got) != want || strings.Contains(fmt.Sprint(got), "secret") {
				t.Fatal(term, got)
			}
			return got
		}
		hits("secret", true, 0)
		hits("sensor offline", true, 1)
		hits("offline", false, 0)
		post("ideas", search+`,"spaces":["witchup"]}`, 400)
		run("UPDATE ideas SET data=data || '{\"tags\":[\"memory:space/witchup\"]}',version=2 WHERE workspace_id=$1 AND id=$2")
		hits("offline", true, 0)
		spaceView := &db.MemoryView{Workspace: index.Workspace, Snapshot: id, Project: knowledge.Project{ID: p.String(), Spaces: []string{"witchup"}}}
		cross, e := db.New(h.store.Pool).MemoryIdeas(ctx, spaceView, []string{"offline", "sensor"}, true, 5)
		if e != nil || len(cross) != 1 || cross[0]["scope"] != "space/wumode" {
			t.Fatal(cross, e)
		}
		run("UPDATE ideas SET data=data || '{\"tags\":[\"memory:global\"]}',version=3 WHERE workspace_id=$1 AND id=$2")
		hits("offline", true, 1)
		run("UPDATE ideas SET data=data || '{\"tags\":[],\"title\":\"new title\",\"context\":[]}',version=4 WHERE workspace_id=$1 AND id=$2")
		hits("offline", true, 0)
		hits("obsolete", true, 0)
		link := func(project uuid.UUID, n int) {
			run("INSERT INTO idea_links VALUES($1,$2,'project',$3,$3,'','',$4,NULL)", project, n)
		}
		link(member, 1)
		hits("new title", true, 0)
		link(p, 2)
		if hits("new title", false, 1)[0].(map[string]any)["version"] != float64(4) {
			t.Fatal("stale")
		}
		run("UPDATE ideas SET data=data || '{\"status\":\"Archived\"}',version=5 WHERE workspace_id=$1 AND id=$2")
		hits("new title", true, 0)
		if len(post("artifacts", lookup, 200)["hits"].([]any)) != 0 {
			t.Fatal("archived artifact")
		}
	}()
	result := get(spaces, 200)
	if result["snapshot"] != id.String() || result["commit"] != a || len(result["spaces"].([]any)) != 1 || len(result["includes"].([]any)) != 1 {
		t.Fatal(result)
	}
	query := "?project_id=" + p.String() + "&snapshot="
	get("documents/spec:only"+query+id.String(), 200)
	// A member's consent must be rechecked even when the snapshot stays fixed.
	revokeMember := func(archived bool) {
		if _, err := h.store.Pool.Exec(ctx, "UPDATE projects SET archived=$3 WHERE workspace_id=$1 AND id=$2", index.Workspace, member, archived); err != nil {
			t.Fatal(err)
		}
	}
	revokeMember(true)
	get("documents/spec:only"+query+id.String(), 404)
	revokeMember(false)
	get("documents/spec:only"+query+id.String(), 200)
	get("documents/spec:hidden"+query+id.String(), 404)
	get("documents/spec:only"+query+id.String()+"&include_shared=false", 404)
	get("documents/"+extra.ID+query+id.String(), 404)
	path := "documents/spec:demo"
	get(path, 400)
	get(path+query+"old", 409)
	get(path+query+id.String()+"&include_shared=false", 404)
	get(path+query+id.String()+"&spaces=demo", 400)
	out := get(path+query+id.String(), 200)
	if out["markdown"] != shared.Markdown || out["commit"] != a || out["origin"].(map[string]any)["space_id"] != "demo" {
		t.Fatal(out)
	}
	for _, bad := range []string{`"limit":51`, `"limit":null`, `"types":[]`, `"types":["spec","spec"]`, `"spaces":[]`, `"query":"other"`} {
		post("search", search+","+bad+"}", 400)
	}
	for _, filter := range []string{`"types":["project"]`, `"include_shared":false`} {
		if len(post("search", search+","+filter+"}", 200)["hits"].([]any)) != 0 {
			t.Fatal(filter)
		}
	}
	res := post("search", search+`,"types":["spec"],"limit":1}`, 200)
	hits := res["hits"].([]any)
	if res["mode"] != "lexical" || res["snapshot"] != id.String() || len(hits) != 1 || hits[0].(map[string]any)["excerpt"] != shared.Body {
		t.Fatal(res)
	}
	task := `{"project_id":"` + p.String() + `","task":"Shared","token_budget":`
	post("context", task+"128001}", 400)
	post("context", task+"128000}", 503)
	q := db.New(h.store.Pool)
	var owner uuid.UUID
	if err := h.store.Pool.QueryRow(ctx, "SELECT id FROM actors WHERE workspace_id=$1 AND role='owner'", index.Workspace).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	instruction := db.CreateDocumentParams{ID: uuid.New(), WorkspaceID: index.Workspace, ProjectID: p, Kind: "instruction", Body: "必须 <通过> & verify"}
	if _, err := q.CreateDocument(ctx, instruction); err != nil {
		t.Fatal(err)
	}
	post("context", task+"128000}", 503)
	if _, err := q.Publish(ctx, db.PublishParams{WorkspaceID: index.Workspace, ProjectID: p, ID: instruction.ID, ActorID: owner, RowVersion: 1, ChangeNote: "initial"}); err != nil {
		t.Fatal(err)
	}
	base := post("context", task+`128000,"include_shared":false}`, 200)
	if len(base["evidence"].([]any)) != 0 || base["instructions"].([]any)[0].(map[string]any)["text"] != instruction.Body {
		t.Fatal(base)
	}
	budget := int(base["tokens_used"].(float64))
	post("context", fmt.Sprintf("%s%d}", task, budget-1), 422)
	small := post("context", fmt.Sprintf("%s%d}", task, budget), 200)
	if small["truncated"] != true || len(small["evidence"].([]any)) != 0 {
		t.Fatal(small)
	}
	full := post("context", task+"128000}", 200)
	i, _ := json.Marshal(full["instructions"])
	e, _ := json.Marshal(full["evidence"])
	if full["tokens_used"] != float64(len([]rune(string(i)+string(e)))) || full["truncated"] != false || len(full["evidence"].([]any)) == 0 {
		t.Fatal(full)
	}
	chunk := "chunks/" + knowledge.SplitDocument(shared)[0].ID
	get(chunk+query+"old&include_shared=false", 404)
	hit := get(chunk+query+id.String(), 200)
	if hit["start_line"] != float64(1) || hit["text"] != shared.Body {
		t.Fatal(hit)
	}
	project.Spaces = nil
	project.Includes = nil
	c.Registry.Projects[p.String()] = project
	c.Commit = strings.Repeat("b", 40)
	next, err := index.Target(ctx, c.Commit)
	if err != nil {
		t.Fatal(err)
	}
	get(path+query+id.String(), 503)
	scoped := doc
	scoped.ID, scoped.Type, scoped.Path = "note:雨/量", "note", "data/projects/demo/rain.md"
	c.Documents[scoped.ID], c.Blobs[scoped.Path] = scoped, a
	newID, err := index.Publish(ctx, next, c)
	if err != nil {
		t.Fatal(err)
	}
	get(path+query+id.String(), 404)
	get(chunk+query+id.String(), 404)
	get("documents/"+doc.ID+query+id.String(), 409)
	encodedID := "documents/note:%E9%9B%A8%2F%E9%87%8F"
	if got := get(encodedID+query+newID.String(), 200); got["document_id"] != scoped.ID {
		t.Fatal(got)
	}
	get(encodedID+query+id.String(), 409)
	get("documents/note:%E9%9B%A8%252F%E9%87%8F"+query+newID.String(), 404)
	post("search", search+`,"types":["unknown"]}`, 200)
	if len(post("search", search+"}", 200)["hits"].([]any)) != 0 {
		t.Fatal("removed membership leaked")
	}
	return func() {
		get(spaces, 401)
		get(encodedID+query+id.String(), 401)
		get("documents/"+doc.ID+query+newID.String(), 401)
		get(chunk+query+id.String(), 401)
		post("graph", `{"project_id":"`+p.String()+`"}`, 401)
		post("search", search+"}", 401)
		post("context", task+"128000}", 401)
	}
}

type memoryTrace struct{ count int }

func (m *memoryTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if strings.Contains(d.SQL, "FROM consent_projects c") {
		m.count++
	}
	return ctx
}
func (*memoryTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Add ungranted members only inside the disposable owner fixture. One
// real member grant must still expose only the explicitly included document.
func memoryScale(t *testing.T, index db.MemoryIndex, snap uuid.UUID, who db.MemoryIdentity) {
	ctx := t.Context()
	cfg := index.Pool.Config()
	trace := &memoryTrace{}
	cfg.ConnConfig.Tracer = trace
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	index.Pool = pool
	reference, err := index.View(ctx, who, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(reference.Documents) != 3 || reference.Documents["spec:only"].ID == "" || reference.Documents["spec:demo"].ID == "" || reference.Documents["project:"+who.Project.String()].ID == "" {
		t.Fatal("unexpected baseline visibility")
	}
	var extra []uuid.UUID
	defer func() {
		for _, sql := range []string{"DELETE FROM memory_projects WHERE workspace_id=$1 AND project_id=ANY($2)", "DELETE FROM projects WHERE workspace_id=$1 AND id=ANY($2)"} {
			if _, err := pool.Exec(ctx, sql, index.Workspace, extra); err != nil {
				t.Error(err)
			}
		}
	}()
	for _, size := range []int{6, 60, 600} {
		start := len(extra)
		for len(extra) < size-2 {
			extra = append(extra, uuid.New())
		}
		_, err = pool.Exec(ctx, `WITH added AS (
 INSERT INTO projects(workspace_id,id,project_key,name,default_ticket_type)
 SELECT $1,id,'SCALE'||(n+$4::int)::text,'Sample','general' FROM unnest($3::uuid[]) WITH ORDINALITY AS x(id,n)
 RETURNING workspace_id,id,project_key)
 INSERT INTO memory_projects(workspace_id,snapshot_id,project_id,slug,registry)
 SELECT workspace_id,$2,id,lower(project_key),jsonb_build_object('ID',id,'Slug',lower(project_key),'Spaces',jsonb_build_array('other')) FROM added`, index.Workspace, snap, extra[start:], start+2)
		if err != nil {
			t.Fatal(err)
		}
		other := who
		other.Device = uuid.New()
		restricted, e := index.View(ctx, other, true)
		if e != nil || len(restricted.Documents) != 2 || restricted.Documents["spec:only"].ID != "" {
			t.Fatal("cross-device grant", e)
		}
		var samples []time.Duration
		for range 20 {
			trace.count = 0
			before := time.Now()
			view, e := index.View(ctx, who, true)
			samples = append(samples, time.Since(before))
			if e != nil || trace.count != 1 || len(view.Documents) != len(reference.Documents) {
				t.Fatal(e, trace.count)
			}
			for id := range reference.Documents {
				if _, ok := view.Documents[id]; !ok {
					t.Fatal("missing visible ID", id)
				}
			}
		}
		slices.Sort(samples)
		t.Logf("MEMORY_SCALE projects=%d grants=%d visible=%d p95=%s", size, trace.count, len(reference.Documents), samples[18])
		trace.count = 0
		private, e := index.View(ctx, who, false)
		if e != nil || trace.count != 0 || len(private.Documents) != 1 {
			t.Fatal("shared disabled", e)
		}
	}
}
