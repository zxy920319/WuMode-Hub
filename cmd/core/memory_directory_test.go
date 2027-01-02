package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/memorydir"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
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
	if state.Source != "directory" || state.IndexState != "ready" || !state.Writable || !strings.HasPrefix(state.Version, "dir:") {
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
	owner := workCaller{owner: true, actor: w, project: p, session: session}
	command := func(action string) memoryCommand {
		return memoryCommand{Project: p, Decision: "explicit", personalRequest: personalRequest{Action: action, RequestID: uuid.New()}}
	}
	run := func(in memoryCommand) map[string]any {
		t.Helper()
		raw, e := s.runMemory(ctx, in, owner)
		must(e)
		var out map[string]any
		must(json.Unmarshal(raw, &out))
		return out
	}
	create := command("file_create")
	create.Version = run(command("file_list"))["Version"].(string)
	create.Path = "new.md"
	create.Body = "# new"
	a := run(create)
	if a["Status"] != "searchable" || a["Version"] == create.Version {
		t.Fatal(a)
	}
	if run(create)["Version"] != a["Version"] {
		t.Fatal("replay")
	}
	old := create
	old.RequestID = uuid.New()
	if _, e = s.runMemory(ctx, old, owner); e == nil {
		t.Fatal("stale create")
	}
	save := command("file_save")
	save.Version = a["Version"].(string)
	save.Path = create.Path
	save.Body = "# revised"
	reader := owner
	reader.readOnly = true
	if _, e = s.runMemory(ctx, save, reader); e != deniedMemory {
		t.Fatal(e)
	}
	b := run(save)
	move := command("file_move")
	move.Path = save.Path
	move.Version = b["Version"].(string)
	move.Destination = "../beta/stolen.md"
	if _, e = s.runMemory(ctx, move, owner); e == nil {
		t.Fatal("cross project")
	}
	move.Destination = "moved.md"
	c := run(move)
	del := command("file_delete")
	del.Path = move.Destination
	del.Version = c["Version"].(string)
	if run(del)["Status"] != "searchable" {
		t.Fatal("delete")
	}
	lesson := command("save")
	lesson.Version = run(command("file_list"))["Version"].(string)
	lesson.ID = uuid.New()
	lesson.Category = "lesson"
	lesson.Title = "Validated"
	lesson.Body = "approved lesson"
	lesson.Evidence = "test:approved"
	saved := run(lesson)
	if saved["Status"] != "searchable" {
		t.Fatal(saved)
	}
	read := command("file_read")
	read.Origin = "knowledge:" + lesson.ID.String()
	raw := run(read)["Markdown"].(string)
	file := "data/projects/alpha/lessons/" + lesson.ID.String() + ".md"
	write(file, strings.ReplaceAll(raw, "approved lesson", "forged lesson"))
	must(s.pollLocalMemory(ctx))
	if _, e = s.runMemory(ctx, read, owner); e == nil {
		t.Fatal("unverified lesson")
	}
	write(file, raw)
	start()
	lesson.RequestID = uuid.New()
	lesson.Revision = 1
	lesson.Version = saved["Version"].(string)
	lesson.Body = "replacement"
	if run(lesson)["Status"] != "searchable" {
		t.Fatal("lesson revision")
	}
	history := command("history")
	history.ID = lesson.ID
	records, e := s.runMemory(ctx, history, owner)
	must(e)
	if !strings.Contains(string(records), "approved lesson") || !strings.Contains(string(records), "replacement") {
		t.Fatal(string(records))
	}
	// Exercise actual same-version contenders, then the referenced delete guard.
	concurrent := command("file_save")
	concurrent.Path = "中文.md"
	concurrent.Version = run(command("file_list"))["Version"].(string)
	results := make(chan error, 2)
	for _, draft := range []string{"# first", " # second"} {
		cmd := concurrent
		cmd.RequestID = uuid.New()
		cmd.Body = draft
		go func() { _, e := s.runMemory(ctx, cmd, owner); results <- e }()
	}
	success := 0
	for range 2 {
		e := <-results
		if e == nil {
			success++
		} else if !errors.Is(e, conflictMemory) {
			t.Fatal(e)
		}
	}
	if success != 1 {
		t.Fatal(success)
	}
	write("data/projects/alpha/reference.md", "[link](中文.md)")
	must(s.pollLocalMemory(ctx))
	erase := command("file_delete")
	erase.Path = "中文.md"
	erase.Version = run(command("file_list"))["Version"].(string)
	if _, e = s.runMemory(ctx, erase, owner); !errors.Is(e, conflictMemory) {
		t.Fatal("referenced delete", e)
	}
	// Persist a staged transaction as it would look after a process exit.
	for _, cut := range []string{"before", "half", "after"} {
		tree, e := memorydir.Scan(ctx, dir)
		must(e)
		candidate, e := tree.Candidate(map[string][]byte{"data/projects/alpha/a.md": []byte("# A " + cut), "data/projects/alpha/b.md": []byte("# B " + cut), "data/projects/alpha/图.png": append([]byte{0, 255}, cut...)})
		must(e)
		plan, e := tree.Stage(dir, candidate)
		must(e)
		key := uuid.New()
		_, e = s.store.Pool.Exec(ctx, `INSERT INTO memory_actions(workspace_id,scope_id,actor,request_id,digest,item,result,file_intent) VALUES($1,$2,$1,$3,'test',$3,'{"Status":"pending_files"}',$4)`, w, p, key, directoryIntent{s.libraryIndex().Source, plan})
		must(e)
		if cut == "half" {
			change := plan.Changes[0]
			must(os.Rename(filepath.Join(dir, change.Temp), filepath.Join(dir, change.Path)))
		}
		if cut == "after" {
			must(plan.Apply(ctx, dir))
		}
		if s.memoryReadiness(ctx, s.libraryIndex()) == nil {
			t.Fatal("partial state exposed")
		}
		start()
		receipt := command("receipt")
		receipt.Receipt = key
		if run(receipt)["Status"] != "searchable" {
			t.Fatal(cut)
		}
		if run(command("file_list"))["Version"] != plan.Target {
			t.Fatal("wrong recovery snapshot")
		}
	}
	write("registry/spaces.yaml", "spaces: [{id: team, name: Team}]")
	must(s.pollLocalMemory(ctx))
	join := command("space_preview")
	join.Space = "team"
	join.Commit = run(command("file_list"))["Version"].(string)
	join.Preview = run(join)["Preview"].(string)
	join.Action = "space_apply"
	join.Confirm = true
	if run(join)["Status"] != "searchable" {
		t.Fatal("space change")
	}
	s.keys = testKeys{}
	grants := db.Grants{Owners: s.store, Keys: s.keys}
	var secret [32]byte
	rand.Read(secret[:])
	challenge := sha256.Sum256(secret[:])
	must(grants.ApproveDevice(ctx, session, db.Consent{Business: true, Label: "directory", Challenge: hex.EncodeToString(challenge[:])}))
	native := uuid.New()
	bundle, e := grants.Connect(ctx, hex.EncodeToString(secret[:]), native, dir, "main")
	must(e)
	agent := func(kind string, cmd memoryCommand, want int) map[string]any {
		t.Helper()
		cmd.Project = uuid.Nil
		task, _ := json.Marshal(cmd)
		data, _ := json.Marshal(remote.Request{Kind: kind, Project: p, Native: native.String(), Task: task})
		req := httptest.NewRequest("POST", remote.Prefix+"manage", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("WuMode-Version", remote.Version)
		req.Header.Set("Authorization", "Bearer "+bundle.Hub[p])
		rec := httptest.NewRecorder()
		s.remote(rec, req)
		if rec.Code != want {
			t.Fatalf("%s: got %d want %d", cmd.Action, rec.Code, want)
		}
		if want != 200 {
			return nil
		}
		var res remote.Response
		must(json.Unmarshal(rec.Body.Bytes(), &res))
		var out map[string]any
		must(json.Unmarshal(res.Context, &out))
		return out
	}
	add := command("file_create")
	add.Version = agent("memory_read", command("file_list"), 200)["Version"].(string)
	add.Path = "device.md"
	add.Body = "# device"
	agent("memory_read", add, 403)
	ok := agent("memory_work", add, 200)
	native = uuid.New()
	if agent("memory_work", add, 200)["Version"] != ok["Version"] {
		t.Fatal("cross-session replay")
	}
	add.RequestID = uuid.New()
	agent("memory_work", add, 409)
	search := func(status int) {
		t.Helper()
		data, _ := json.Marshal(memoryResult{"project_id": p, "query": "device"})
		req := httptest.NewRequest("POST", memoryPrefix+"search", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+bundle.Memory[p])
		rec := httptest.NewRecorder()
		s.memoryAPI(rec, req)
		if rec.Code != status || status == 200 && !strings.Contains(rec.Body.String(), "device.md") {
			t.Fatalf("search: %d", rec.Code)
		}
	}
	search(200)
	// A dropped request does not invalidate the device or the saved receipt.
	s = ownerServer{store: s.store, keys: s.keys, memoryDir: dir}
	must(s.resumeLocalMemory(ctx))
	native = uuid.New()
	agent("memory_read", command("file_list"), 200)
	search(200)
	must(grants.RevokeDevice(ctx, session, bundle.Device))
	search(401)
	agent("memory_read", command("file_list"), 401)
	agent("memory_work", add, 401)
	agent("memory_read", command("export"), 401)
	agent("memory_read", command("file_export"), 401)
	call("disable", "", "", 204)
	if _, e = s.runMemory(ctx, command("file_export"), owner); e != deniedMemory {
		t.Fatal("revoked export")
	}
	if _, e = s.runMemory(ctx, create, owner); e != deniedMemory {
		t.Fatal("revoked replay", e)
	}
	call("document", "source", id, 403)
	call("document", next, id, 403)
}
