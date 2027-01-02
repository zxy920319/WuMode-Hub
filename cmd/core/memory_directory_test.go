package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

func TestDirectoryMemoryOwner(t *testing.T) {
	ctx := t.Context()
	w, p, session := uuid.New(), uuid.New(), uuid.New()
	s := ownerServer{store: db.Owners{Pool: migratedTestPool(t), Workspace: w}}
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(s.store.Bootstrap(ctx, uuid.NewString()))
	_, e := db.New(s.store.Pool).CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: "ALPHA", Name: "alpha", DefaultTicketType: "general"})
	must(e)
	_, e = s.store.Pool.Exec(ctx, "INSERT INTO owner_sessions(workspace_id,id,verifier,expires_at) VALUES ($1,$2,sha256('directory'),now()+interval '1 day')", w, session)
	must(e)
	dir := t.TempDir()
	for _, key := range []string{"WUMODE_MEMORY_GIT_DIR", "WUMODE_MEMORY_REPOSITORY_ID", "WUMODE_MEMORY_BRANCH", "PATH"} {
		t.Setenv(key, "")
	}
	t.Setenv("WUMODE_MEMORY_DIR", dir)
	write := func(name, body string) {
		file := filepath.Join(dir, name)
		must(os.MkdirAll(filepath.Dir(file), 0700))
		must(os.WriteFile(file, []byte(body), 0600))
	}
	write("registry/projects.yaml", fmt.Sprintf("projects: [{project_id: %s, slug: alpha}]", p))
	write("registry/spaces.yaml", "spaces: []")
	write("data/projects/alpha/project.md", fmt.Sprintf("---\nschema_version: '1.0'\nid: project:%[1]s\ntype: project\nproject_id: %[1]s\ntitle: Demo\nscope: project\nrevision: 1\nupdated_at: '2026-01-02T00:00:00Z'\nsource: {system: file, ref: demo}\n---\n# Demo\n", p))
	name := "data/projects/alpha/中文.md"
	write(name, "# alpha\n[入口](project.md)")
	start := func() {
		s = ownerServer{store: s.store}
		src, e := s.configureLibrary()
		must(e)
		if src != nil || s.memoryDir != dir {
			t.Fatal("unexpected Git source")
		}
		must(s.resumeLocalMemory(ctx))
	}
	start()
	call := func(action, snapshot, id string, status int) memoryResult {
		t.Helper()
		body, _ := json.Marshal(memoryResult{"Project": p, "Action": action, "Snapshot": snapshot, "Document": id, "Query": "alpha"})
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		s.browserMemory(rec, req, session.String())
		if rec.Code != status {
			t.Fatalf("%s: %d %s", action, rec.Code, rec.Body.String())
		}
		var out memoryResult
		if status == 200 {
			must(json.Unmarshal(rec.Body.Bytes(), &out))
		}
		return out
	}
	call("library", "", "", 403)
	call("enable", "", "", 204)
	caps, e := s.runMemory(ctx, memoryCommand{Project: p, personalRequest: personalRequest{Action: "capabilities"}}, workCaller{owner: true, actor: w, project: p, session: session})
	must(e)
	var state struct {
		Source, IndexState, Version string
		Writable                    bool
	}
	must(json.Unmarshal(caps, &state))
	if state.Source != "directory" || state.IndexState != "ready" || state.Writable || !strings.HasPrefix(state.Version, "dir:") {
		t.Fatal(state)
	}
	lib := call("library", "", "", 200)
	if lib["commit"] != nil || lib["source"] != "directory" || !strings.Contains(fmt.Sprint(lib["library"]), "Markdown") {
		t.Fatal(lib)
	}
	snap := lib["snapshot"].(string)
	hits := call("search", snap, "", 200)["hits"].([]any)
	if len(hits) != 1 {
		t.Fatal(hits)
	}
	id := hits[0].(string)
	call("document", snap, id, 200)
	write(name, "# revised")
	call("document", snap, id, 503)
	if call("document", "source", id, 200)["markdown"] != "# revised" {
		t.Fatal("raw read")
	}
	must(s.pollLocalMemory(ctx))
	call("document", snap, id, 409)
	write(name, "# after restart")
	start()
	next := call("library", "", "", 200)["snapshot"].(string)
	if call("document", next, id, 200)["markdown"] != "# after restart" {
		t.Fatal("restart")
	}
	call("disable", "", "", 204)
	call("document", "source", id, 403)
	call("document", next, id, 403)
}
