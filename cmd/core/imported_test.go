package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	"github.com/zxy920319/WuMode-Hub/internal/filestore"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testImportedFlow(t *testing.T, ctx context.Context, h *ownerServer, owner uuid.UUID) {
	w, p, ticket, next := h.store.Workspace, uuid.New(), uuid.New(), uuid.New()
	q := db.New(h.store.Pool)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string, args ...any) { t.Helper(); _, err := h.store.Pool.Exec(ctx, sql, args...); must(err) }
	_, err := q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: "IMPORT", Name: "Imported", DefaultTicketType: "general"})
	must(err)
	exec("INSERT INTO legacy_imports VALUES ($1,now(),repeat('0',64),'{}')", w)
	exec("INSERT INTO documents(workspace_id,project_id,id,kind,title,body) VALUES($1,$2,$2,'instruction','','')", w, p)
	exec(`INSERT INTO document_revisions SELECT $1,$2,$2,1,'','active instructions',encode(sha256(convert_to('active instructions','UTF8')),'hex'),id,'publish',now() FROM actors WHERE workspace_id=$1 AND role='owner'`, w, p)
	exec("UPDATE documents SET published=1 WHERE workspace_id=$1 AND project_id=$2", w, p)
	for i, id := range []uuid.UUID{ticket, next} {
		deps := []uuid.UUID{}
		state, live := "in_progress", "blocked"
		if i == 1 {
			deps = append(deps, ticket)
			state, live = "todo", "todo"
		}
		criteria := []any{map[string]any{"id": "AC-1", "required": true}}
		if i == 1 {
			for _, k := range []string{"AC-2", "AC-3", "AC-4", "AC-5"} {
				criteria = append(criteria, map[string]any{"id": k, "required": true})
			}
		}
		raw, err := json.Marshal(map[string]any{"id": id, "project_id": p, "type": "general", "state": state, "archived": false, "row_version": 1, "assignment_epoch": 0, "active_execution_id": uuid.New(), "completion_gate": "work_completed", "definition": map[string]any{"depends_on_ids": deps, "acceptance": criteria}})
		must(err)
		exec(`INSERT INTO workspace_evidence VALUES($1,'tickets',$2,$3,$4::text::json,encode(sha256(convert_to($4,'UTF8')),'hex'))`, w, 100+i, id.String(), string(raw))
		exec(`INSERT INTO ticket_work(workspace_id,project_id,id,state) VALUES($1,$2,$3,$4)`, w, p, id, live)
	}
	child := ticket
	groups := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	for i, parent := range groups {
		raw, _ := json.Marshal(map[string]any{"id": parent, "project_id": p, "type": "general", "completion_gate": "work_completed", "definition": map[string]any{}, "manual_acceptance": i == 2})
		exec(`INSERT INTO workspace_evidence VALUES($1,'tickets',$2,$3,$4::text::json,encode(sha256(convert_to($4,'UTF8')),'hex'))`, w, 300+i, parent.String(), string(raw))
		exec("INSERT INTO ticket_work(workspace_id,project_id,id) VALUES($1,$2,$3)", w, p, parent)
		exec("INSERT INTO board_parent_edges VALUES($1,$2,$3,$4)", w, p, child, parent)
		child = parent
	}
	exerciseImported(t, ctx, h, owner, p, ticket, next, groups)
	var n int
	must(h.store.Pool.QueryRow(ctx, "SELECT count(*) FROM group_decisions WHERE project_id=$1 AND ticket_id=ANY($2)", p, groups[:2]).Scan(&n))
	if n != 2 {
		t.Fatal("missing or duplicate explicit decisions", n)
	}
	must(h.store.Pool.QueryRow(ctx, "SELECT count(*) FROM ticket_work WHERE id=$1 AND state='done'", groups[2]).Scan(&n))
	if n != 1 {
		t.Fatal("manual marker blocked explicit closure")
	}
	var actor uuid.UUID
	must(h.store.Pool.QueryRow(ctx, "SELECT id FROM actors WHERE workspace_id=$1 AND role='owner'", w).Scan(&actor))
	newID := uuid.New()
	edit := db.BoardEdit{ID: newID, Request: uuid.New(), Project: p, Parent: &groups[0], Move: true, Version: 1, Create: true, Title: "Additional work", Tags: []string{}}
	submit := func(want int) *httptest.ResponseRecorder {
		t.Helper()
		raw, err := json.Marshal(edit)
		must(err)
		r := httptest.NewRequest("POST", boardPath+"/edit", bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		h.board(rr, r, actor)
		if rr.Code != want {
			t.Fatal("reopen", rr.Code, want)
		}
		return rr
	}
	preview := submit(409)
	var impact db.ReopenRequired
	must(json.Unmarshal(preview.Body.Bytes(), &impact))
	if len(impact.Ancestors) != 3 {
		t.Fatal("missing ancestors")
	}
	edit.Reopen = map[uuid.UUID]int64{}
	for _, item := range impact.Ancestors {
		edit.Reopen[item.ID] = item.Version
	}
	edit.Reopen[groups[0]]++
	submit(409)
	edit.Reopen[groups[0]]--
	must(h.store.Pool.QueryRow(ctx, "SELECT count(*) FROM ticket_work WHERE id=$1 OR (id=ANY($2) AND state<>'done')", newID, groups).Scan(&n))
	if n != 0 {
		t.Fatal("preview mutated board")
	}
	submit(204)
	submit(204)
	defer exec("DELETE FROM owner_captures WHERE id=$1", newID)
	must(h.store.Pool.QueryRow(ctx, "SELECT count(*) FROM ticket_work WHERE id=ANY($1) AND state='in_progress'", groups).Scan(&n))
	if n != 3 {
		t.Fatal("missing reopened ancestors", n)
	}
}

func exerciseImported(t *testing.T, ctx context.Context, h *ownerServer, owner, p, ticket, next uuid.UUID, groups []uuid.UUID) {
	w := h.store.Workspace
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string, args ...any) { t.Helper(); _, err := h.store.Pool.Exec(ctx, sql, args...); must(err) }
	h.keys = testKeys{}
	grants := db.Grants{Owners: h.store, Keys: h.keys}
	issue := func(scopes ...authority.Scope) string {
		sid, _ := registerBoundSession(t, ctx, db.New(h.store.Pool), h.store.Workspace, p, "native", "test")
		_, token, err := grants.Issue(ctx, owner, db.GrantRequest{Session: sid, Project: p, Scopes: scopes, Expires: time.Now().Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	token := issue(authority.Read, authority.PlanWrite, authority.Claim, authority.ExecutionStart, authority.ExecutionReport, authority.ExecutionComplete)
	reader := issue(authority.Read)
	send := func(op, key string, in remote.Request, want int) remote.Response {
		t.Helper()
		if in.Native == "" {
			in.Native = "native"
		}
		in.Project = p
		body, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", remote.Prefix+op, bytes.NewReader(body))
		r.Host = "core.test"
		r.TLS = &tls.ConnectionState{}
		r.Header.Set("Origin", "https://core.test")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("WuMode-Version", remote.Version)
		r.Header.Set("Authorization", "Bearer "+key)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, r)
		if rr.Code != want {
			t.Fatalf("%s got %d want %d", op, rr.Code, want)
		}
		var out remote.Response
		if op == "complete" && want == 429 && (rr.Header().Get("Retry-After") != "37" || strings.TrimSpace(rr.Body.String()) != `{"machine_code":"GITHUB_RATE_LIMITED"}`) {
			t.Fatal("missing or unsafe rate limit response")
		}
		if want == 409 && rr.Body.Len() > 0 {
			out.Context = rr.Body.Bytes()
		}
		if want == 200 && json.Unmarshal(rr.Body.Bytes(), &out) != nil {
			t.Fatal("response")
		}
		return out
	}
	t.Run("shared file versions", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("WUMODE_FILE_ROOT", root)
		t.Setenv("WUMODE_FILE_VOLUME", "isolation")
		defer exec("TRUNCATE file_refs,file_versions,project_files")
		iid, aid := uuid.New(), uuid.New()
		defer exec("DELETE FROM ideas WHERE id=$1", iid)
		defer exec("DELETE FROM idea_events WHERE idea_id=$1", iid)
		defer exec("DELETE FROM idea_artifacts WHERE idea_id=$1", iid)
		send("manage", token, remote.Request{Kind: "idea_write", Object: iid, Key: uuid.New(), Task: json.RawMessage(`{"original":"Workflow"}`)}, 200)
		artifact := func(a db.Artifact, version int64) remote.Request {
			raw, _ := json.Marshal(a)
			return remote.Request{Object: aid, Kind: "artifact", Key: uuid.New(), Version: version, Task: raw}
		}
		a := db.Artifact{Idea: iid, Content: 1, Ticket: &ticket, Kind: "image", Description: "workflow diagram", Missing: "volume offline"}
		send("files", token, artifact(a, 0), 200)
		id, v1, v2 := uuid.New(), uuid.New(), uuid.New()
		req := func(kind string, f db.FileInput) remote.Request {
			raw, _ := json.Marshal(f)
			return remote.Request{Object: id, Kind: kind, Key: uuid.New(), Task: raw}
		}
		data := []byte("\x89PNG\r\n\x1a\nfixture")
		input := db.FileInput{Version: v1, Name: "test.png", Data: data, Kind: "ticket", Target: ticket}
		create := req("put", input)
		send("files", reader, create, 403)
		send("files", token, create, 503)
		must(os.WriteFile(filepath.Join(root, ".wumode-volume"), []byte("isolation"), 0600))
		for range 2 {
			send("files", token, create, 200)
		}
		a.Source = &db.ArtifactFile{ID: id, Version: v1}
		a.Missing = ""
		bind := artifact(a, 1)
		send("files", reader, bind, 403)
		for range 2 {
			send("files", token, bind, 200)
		}
		send("files", token, artifact(a, 1), 409)
		lookup := remote.Request{Kind: "artifacts", Object: aid, ExactRevision: 2}
		if !bytes.Contains(send("files", reader, lookup, 200).Context, []byte(v1.String())) {
			t.Fatal("missing source")
		}
		old := req("get", db.FileInput{Version: v1})
		check := func() {
			var got db.FileInput
			must(json.Unmarshal(send("files", reader, old, 200).Context, &got))
			if !bytes.Equal(data, got.Data) || got.SHA != filestore.Digest(data) {
				t.Fatal("file read")
			}
		}
		check()
		input.Base = v1
		input.Version = v2
		input.Data = []byte("edited")
		input.Kind = "delivery"
		input.Name = "../bad"
		send("files", token, req("put", input), 400)
		input.Name = "test.png"
		invalid := input
		invalid.Target = uuid.New()
		send("files", token, req("put", invalid), 409)
		send("files", reader, req("get", db.FileInput{Version: v2}), 404)
		send("files", token, req("put", input), 200)
		send("files", token, req("put", input), 409)
		check()
		send("files", token, req("cover", db.FileInput{Version: v1, Kind: "ticket", Target: ticket}), 200)
		for _, kind := range []string{"memory", "messenger", "ticket"} {
			ref := db.FileInput{Kind: kind, Target: next, Version: v1}
			send("files", token, req("link", ref), 200)
			if !bytes.Contains(send("files", reader, req("list", db.FileInput{Target: next, Kind: kind}), 200).Context, []byte(v1.String())) {
				t.Fatal("missing reference", kind)
			}
			send("files", token, req("unlink", ref), 200)
			check()
		}
		send("files", token, req("delete", db.FileInput{}), 200)
		send("files", reader, old, 404)
		export := remote.Request{Kind: "idea_portable", Object: iid}
		if bytes.Contains(send("manage", reader, export, 200).Context, []byte(v1.String())) {
			t.Fatal("deleted export")
		}
		if string(send("files", reader, lookup, 200).Context) != "[]" {
			t.Fatal("deleted artifact")
		}
		send("files", token, req("restore", db.FileInput{}), 200)
		check()
		t.Run("storage cutover", func(t *testing.T) {
			defer exec("DELETE FROM workspace_file_storage")
			operation := func(a storageAction, want error) fileSettings {
				t.Helper()
				f, e := h.storageOperation(ctx, a)
				if e != want {
					t.Fatalf("%s %s got %v want %v", a.Action, a.Target, e, want)
				}
				return f
			}
			status := func() fileSettings { return operation(storageAction{Action: "status"}, nil) }
			local, nas := t.TempDir(), t.TempDir()
			t.Setenv("WUMODE_FILE_LOCAL", local)
			t.Setenv("WUMODE_FILE_NAS", nas)
			t.Setenv("WUMODE_FILE_NAS_VOLUME", "network")
			marker := filepath.Join(nas, ".wumode-volume")
			must(os.WriteFile(filepath.Join(local, ".wumode-volume"), []byte("local-"+w.String()), 0600))
			if status().Active != "existing" {
				t.Fatal("legacy configuration lost")
			}
			plan := func(target string) storageAction {
				a := storageAction{Action: "test", Target: target, Revision: status().Revision}
				f := operation(a, nil)
				a.Proof = f.Proof
				a.Action = "apply"
				return a
			}
			operation(plan("local"), nil)
			check()
			must(os.WriteFile(marker, []byte("wrong"), 0600))
			operation(storageAction{Action: "test", Target: "nas", Revision: 1}, filestore.Offline)
			must(os.WriteFile(marker, []byte("network"), 0600))
			a := plan("nas")
			if status().Active != "local" {
				t.Fatal("test changed active location")
			}
			held, err := h.store.Pool.Begin(ctx)
			must(err)
			must(lockStorage(ctx, held, w, false))
			operation(a, storageBusy)
			must(held.Rollback(ctx))
			held, err = h.store.Pool.Begin(ctx)
			must(err)
			must(lockStorage(ctx, held, w, true))
			send("files", token, req("put", db.FileInput{Base: v2, Version: uuid.New(), Name: "busy.txt", Data: []byte("busy")}), 503)
			check()
			must(held.Rollback(ctx))
			// Corrupt the second destination in catalog order. The first
			// verified object must survive a rollback without moving readers.
			k := filestore.Key{Project: p, File: id, Version: v1}
			first := filestore.Key{Project: p, File: id, Version: v2}
			if bytes.Compare(v1[:], v2[:]) < 0 {
				k, first = first, k
			}
			wrong := filestore.Store{Root: nas, Volume: "network"}
			must(wrong.Put(k, nil, filestore.Digest(nil)))
			operation(a, filestore.Corrupt)
			if _, err := os.Stat(filepath.Join(nas, first.Relative())); err != nil {
				t.Fatal("missing staged copy", err)
			}
			if status().Active != "local" {
				t.Fatal("corrupt destination selected")
			}
			check()
			must(os.Rename(filepath.Join(nas, k.Relative()), filepath.Join(nas, k.Relative()+".bad")))
			cancelled, cancel := context.WithCancel(ctx)
			cancel()
			if _, err = h.storageOperation(cancelled, a); err == nil || status().Active != "local" {
				t.Fatal("interrupted copy published")
			}
			operation(a, nil)
			must(os.Rename(filepath.Join(local, ".wumode-volume"), filepath.Join(local, "offline")))
			check()
			third := uuid.New()
			input := db.FileInput{Version: third, Name: "test.png", Data: []byte("third"), Kind: "ticket", Target: ticket}
			put := req("put", input)
			put.Object = uuid.New()
			must(os.Rename(marker, marker+".away"))
			if status().Available {
				t.Fatal("disconnected mount reported available")
			}
			send("files", token, put, 503)
			must(os.Rename(marker+".away", marker))
			for range 2 {
				send("files", token, put, 200)
			}
			check()
			must(os.Rename(filepath.Join(local, "offline"), filepath.Join(local, ".wumode-volume")))
			operation(plan("local"), nil)
			must(os.Rename(marker, marker+".away"))
			check()
			for v, expected := range map[uuid.UUID]string{v2: "edited", third: "third"} {
				var got db.FileInput
				get := req("get", db.FileInput{Version: v})
				if v == third {
					get.Object = put.Object
				}
				must(json.Unmarshal(send("files", reader, get, 200).Context, &got))
				if string(got.Data) != expected {
					t.Fatal("changed version")
				}
			}
			list := req("list", db.FileInput{Target: ticket, Kind: "ticket"})
			list.Object = put.Object
			if status().Versions != 3 || !bytes.Contains(send("files", reader, list, 200).Context, []byte(third.String())) {
				t.Fatal("lost reference or duplicate version")
			}
			operation(plan("existing"), nil)
		})
		restored := t.TempDir()
		must(os.CopyFS(restored, os.DirFS(root)))
		// Simulate restoring the three catalog tables and their paired volume.
		exec(`CREATE TABLE backup_files AS TABLE project_files;
 CREATE TABLE backup_versions AS TABLE file_versions;
 CREATE TABLE backup_refs AS TABLE file_refs;
 TRUNCATE file_refs,file_versions,project_files;
 INSERT INTO project_files SELECT * FROM backup_files;
 INSERT INTO file_versions SELECT * FROM backup_versions;
 INSERT INTO file_refs SELECT * FROM backup_refs;
 DROP TABLE backup_files,backup_versions,backup_refs`)
		t.Setenv("WUMODE_FILE_ROOT", restored)
		alt := uuid.New()
		exec("INSERT INTO projects(workspace_id,id,project_key,name,default_ticket_type) VALUES($1,$2,'IPOTHER','Other files','general')", w, alt)
		if !bytes.Contains(send("manage", reader, export, 200).Context, []byte(v1.String())) {
			t.Fatal("missing restored export")
		}
		a.Source.Version = v2
		send("files", token, artifact(a, 2), 200)
		if !bytes.Contains(send("files", reader, lookup, 200).Context, []byte(v1.String())) {
			t.Fatal("lost original version")
		}
		derived := uuid.New()
		rawEdit, _ := json.Marshal(db.FileInput{Data: []byte("edited again"), Version: derived})
		edit := remote.Request{Kind: "derive", Object: aid, Version: 3, Key: uuid.New(), Task: rawEdit}
		send("files", reader, edit, 403)
		for range 2 {
			send("files", token, edit, 200)
		}
		edit.Key = uuid.New()
		send("files", token, edit, 409)
		if !bytes.Contains(send("files", reader, lookup, 200).Context, []byte(v1.String())) {
			t.Fatal("old reference changed")
		}
		if !bytes.Contains(send("manage", reader, remote.Request{Kind: "idea_export", Object: iid}, 200).Context, []byte(derived.String())) {
			t.Fatal("missing offline ref")
		}
		lookup.Project = alt
		found, e := db.New(h.store.Pool).Artifacts(ctx, w, lookup)
		must(e)
		if string(found) != "[]" {
			t.Fatal("cross project artifact")
		}
		second := old
		second.Project = alt
		q := db.New(h.store.Pool)
		disk := filestore.Store{Root: restored, Volume: "isolation"}
		if _, err := q.ReadFiles(ctx, disk, w, second); err != pgx.ErrNoRows {
			t.Fatal("cross-project file", err)
		}
		otherID := uuid.New()
		payload, _ := json.Marshal(db.FileInput{Name: "test.png", Data: []byte("other"), Version: v1})
		must(pgx.BeginFunc(ctx, h.store.Pool, func(tx pgx.Tx) error {
			_, _, e := db.New(tx).ChangeFile(ctx, disk, db.Command{WorkspaceID: w, ProjectID: alt, Key: uuid.New(), ActorID: owner}, remote.Request{Kind: "put", Project: alt, Object: otherID, Task: payload})
			return e
		}))
		second.Object = otherID
		got, err := q.ReadFiles(ctx, disk, w, second)
		must(err)
		if !bytes.Contains(got, []byte(filestore.Digest([]byte("other")))) {
			t.Fatal("collision")
		}
		check()
	})
	peerWriter := issue(authority.Read, authority.PlanWrite)
	t.Run("idea metadata", func(t *testing.T) {
		q := db.New(h.store.Pool)
		sid, _ := registerBoundSession(t, ctx, q, w, p, "native", "test")
		gid, key, err := grants.Issue(ctx, owner, db.GrantRequest{Session: sid, Project: p, Scopes: []authority.Scope{authority.Read, authority.PlanWrite}, Expires: time.Now().Add(time.Hour)})
		must(err)
		id := uuid.New()
		defer exec("DELETE FROM ideas WHERE id=$1", id)
		defer exec("DELETE FROM idea_events WHERE idea_id=$1", id)
		defer exec("DELETE FROM idea_links WHERE src=$1", id)
		get := remote.Request{Kind: "idea_get", Object: id}
		req := remote.Request{Kind: "idea_write", Object: id, Key: uuid.New(), Task: json.RawMessage(`{"original":"一行\n原话"}`)}
		send("manage", reader, req, 403)
		send("manage", reader, get, 404)
		for range 2 {
			if out := send("manage", key, req, 200); out.ContentVersion != 1 || out.WriteOutcome != "effective" || out.Version != 1 || !bytes.Contains(out.Context, []byte("Inbox")) {
				t.Fatal("capture or replay")
			}
		}
		req.Task = json.RawMessage(`{"title":"修改","pinned":true,"tags":["test"],"status":"Archived"}`)
		send("manage", key, req, 409)
		req.Version = 1
		req.Key = uuid.New()
		send("manage", key, req, 200)
		req.Key = uuid.New()
		if !bytes.Contains(send("manage", key, req, 409).Context, []byte(`"version":2`)) {
			t.Fatal("missing conflict version")
		}
		req.Version = 2
		exec("ALTER TABLE idea_events ADD CONSTRAINT test_failure CHECK (version < 3) NOT VALID")
		send("manage", key, req, 503)
		exec("ALTER TABLE idea_events DROP CONSTRAINT test_failure")
		req.Task = json.RawMessage(`{"original":"replace"}`)
		send("manage", key, req, 400)
		got := send("manage", reader, get, 200)
		if got.Version != 2 || !bytes.Contains(got.Context, []byte("原话")) || !bytes.Contains(got.Context, []byte("修改")) {
			t.Fatal("metadata")
		}
		if _, err = q.ReadIdea(ctx, uuid.New(), id); err != pgx.ErrNoRows {
			t.Fatal("workspace isolation")
		}
		var n int
		must(h.store.Pool.QueryRow(ctx, "SELECT count(*) FROM idea_events WHERE idea_id=$1", id).Scan(&n))
		if n != 2 {
			t.Fatal("duplicate event")
		}
		req.Key = uuid.New()
		req.Task = json.RawMessage(`{"note":{"section":"decisions","kind":"decision","text":"MVP","attribution":"user","source":"owner chose MVP"}}`)
		send("manage", key, req, 200)
		req.Key = uuid.New()
		req.Version = 3
		req.Task = json.RawMessage(`{"note":{"section":"resume","kind":"thought","text":"next","attribution":"AI"}}`)
		send("manage", key, req, 200)
		for _, kind := range []string{"idea_brief", "idea_history", "idea_version"} {
			query := remote.Request{Kind: kind, Object: id}
			if kind == "idea_version" {
				query.ExactRevision = 3
			}
			body := send("manage", reader, query, 200).Context
			if !bytes.Contains(body, []byte("MVP")) || bytes.Contains(body, []byte("next")) != (kind != "idea_version") {
				t.Fatalf("invalid %s", kind)
			}
		}
		other := uuid.New()
		defer exec("DELETE FROM ideas WHERE id=$1", other)
		defer exec("DELETE FROM idea_events WHERE idea_id=$1", other)
		defer exec("DELETE FROM idea_links WHERE src=$1", other)
		link := func(src, dst uuid.UUID, version int64, kind string, remove bool, want int) {
			task := map[string]any{"link": db.IdeaLink{Target: dst, Kind: kind, Remove: remove, Label: "reference"}}
			if version == 0 {
				task["original"] = "new thought"
			}
			raw, _ := json.Marshal(task)
			send("manage", key, remote.Request{Kind: "idea_write", Key: uuid.New(), Object: src, Version: version, Task: raw}, want)
		}
		link(other, id, 0, "derived", false, 200)
		link(id, other, 4, "part", false, 400)
		link(id, id, 4, "related", false, 400)
		link(id, other, 4, "related", false, 200)
		link(other, id, 1, "related", false, 400)
		link(id, p, 5, "project", false, 200)
		link(id, uuid.New(), 6, "project", false, 400)
		link(id, uuid.New(), 6, "outcome", false, 200)
		links := send("manage", reader, remote.Request{Kind: "idea_links", Object: id}, 200)
		if !bytes.Contains(links.Context, []byte("derived")) || !bytes.Contains(links.Context, []byte("outcome")) {
			t.Fatal("missing links")
		}
		hidden, err := q.IdeaLinks(ctx, w, uuid.New(), id)
		must(err)
		if bytes.Contains(hidden, []byte("outcome")) {
			t.Fatal("reference leak")
		}
		search := func(task string, offset int) string {
			return string(send("manage", reader, remote.Request{Kind: "idea_search", Task: json.RawMessage(task), Offset: offset}, 200).Context)
		}
		if strings.Contains(search("{}", 0), id.String()) {
			t.Fatal("archived visible")
		}
		for _, term := range []string{"原话", "修改", "mVp", "next"} {
			result := search(`{"query":"`+term+`","tag":"test","status":"Archived","project":"`+p.String()+`"}`, 0)
			if !strings.Contains(result, id.String()) || !strings.Contains(result, `"total": 1`) && !strings.Contains(result, `"total":1`) {
				t.Fatal(result)
			}
		}
		if !strings.Contains(search(`{"query":"THOUGHT","limit":1}`, 0), other.String()) || strings.Contains(search(`{"limit":1}`, 1), other.String()) {
			t.Fatal("paging")
		}
		link(id, p, 7, "project", true, 200)
		link(id, other, 8, "related", true, 200)
		var ownerActor uuid.UUID
		must(h.store.Pool.QueryRow(ctx, "SELECT id FROM actors WHERE workspace_id=$1 AND role='owner'", w).Scan(&ownerActor))
		update, _ := json.Marshal(remote.Request{Project: p, Kind: "idea_write", Key: uuid.New(), Version: 9, Object: id, Task: json.RawMessage(`{"status":"Active"}`)})
		for range 2 {
			r := httptest.NewRequest("POST", "/app/board/ideas", bytes.NewReader(update))
			r.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h.board(rec, r, ownerActor)
			if rec.Code != 200 {
				t.Fatalf("owner update %d", rec.Code)
			}
		}
		if out := send("manage", reader, get, 200); out.Version != 10 || !bytes.Contains(out.Context, []byte("Active")) {
			t.Fatal("owner and agent disagree")
		}
		// T4: the reader holds only A. Owner adds B and a private reference.
		b := uuid.New()
		_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: b, ProjectKey: "IDEAB", Name: "B", DefaultTicketType: "general"})
		must(err)
		ownerLink := func(version int64, l db.IdeaLink) {
			patch, _ := json.Marshal(map[string]any{"link": l})
			buf, _ := json.Marshal(remote.Request{Project: b, Kind: "idea_write", Key: uuid.New(), Version: version, Object: id, Task: patch})
			r := httptest.NewRequest("POST", "/app/board/ideas", bytes.NewReader(buf))
			r.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h.board(rec, r, ownerActor)
			if rec.Code != 200 {
				t.Fatalf("owner link %d", rec.Code)
			}
		}
		verify := func(version int64) {
			for _, kind := range []string{"idea_get", "idea_history", "idea_links", "idea_export", "idea_version", "idea_brief"} {
				req := remote.Request{Kind: kind, Object: id}
				if kind == "idea_version" {
					req.ExactRevision = version
				}
				out := send("manage", reader, req, 200)
				if out.Version != version || bytes.Contains(out.Context, []byte("restricted excerpt")) {
					t.Fatalf("wrong scope %s v%d", kind, version)
				}
			}
			if !strings.Contains(search(`{"query":"修改"}`, 0), id.String()) {
				t.Fatal("missing global match")
			}
		}
		verify(10)
		ownerLink(10, db.IdeaLink{Kind: "project", Target: b})
		ownerLink(11, db.IdeaLink{Kind: "source", Label: "restricted excerpt", Target: uuid.New()})
		verify(12)
		link(id, p, 12, "project", false, 200)
		verify(13)
		if !strings.Contains(search(`{"project":"`+b.String()+`"}`, 0), id.String()) {
			t.Fatal("missing B")
		}
		ownerLink(13, db.IdeaLink{Kind: "project", Target: b, Remove: true})
		verify(14)
		defer exec("DELETE FROM idea_provenance WHERE idea_id=$1", id)
		traceID := uuid.New()
		traceBody, _ := json.Marshal(map[string]any{"idea_id": id, "session_id": sid, "ticket_id": ticket, "topic": "Scoped", "first_message": "1", "last_message": "2", "speaker": "user", "provider": "fixture", "availability": "unknown", "relation": "cites"})
		traceReq := remote.Request{Kind: "idea_trace", Object: traceID, Version: 14, Task: traceBody, Key: uuid.New()}
		send("manage", reader, traceReq, 403)
		t.Run("context compiler linked revisions", func(t *testing.T) {
			read := func(offset int) *db.IdeaBackground {
				raw, err := q.WithTicketIdeas(ctx, w, p, ticket, offset, json.RawMessage(`{"ready":true}`))
				must(err)
				var v struct {
					Ready bool
					Page  *db.IdeaBackground `json:"idea_background"`
				}
				must(json.Unmarshal(raw, &v))
				if !v.Ready {
					t.Fatal("formal fields lost")
				}
				return v.Page
			}
			if read(0) != nil {
				t.Fatal("unexpected association")
			}
			var edited, archived, withdrawn uuid.UUID
			for i := range 5 {
				extra, trace := uuid.New(), uuid.New()
				defer exec("DELETE FROM ideas WHERE id=$1", extra)
				defer exec("DELETE FROM idea_events WHERE idea_id=$1", extra)
				defer exec("DELETE FROM idea_provenance WHERE idea_id=$1", extra)
				raw, _ := json.Marshal(map[string]string{"original": strings.Repeat("原话", 80)})
				send("manage", key, remote.Request{Kind: "idea_write", Object: extra, Key: uuid.New(), Task: raw}, 200)
				data := bytes.ReplaceAll(traceBody, []byte(id.String()), []byte(extra.String()))
				send("manage", key, remote.Request{Kind: "idea_trace", Object: trace, Key: uuid.New(), Version: 1, Task: data}, 200)
				switch i {
				case 0:
					edited, withdrawn = extra, trace
					send("manage", key, remote.Request{Kind: "idea_write", Object: extra, Key: uuid.New(), Version: 1, Task: json.RawMessage(`{"note":{"section":"resume","kind":"thought","text":"revised-hypothesis","attribution":"AI"}}`)}, 200)
				case 1:
					archived = extra
					send("manage", key, remote.Request{Kind: "idea_write", Object: extra, Key: uuid.New(), Version: 1, Task: json.RawMessage(`{"status":"Archived"}`)}, 200)
				}
			}
			first := read(0)
			if first == nil || len(first.Items) != 4 || first.Next == nil || *first.Next != len(first.Items) {
				t.Fatal("first offset")
			}
			last := read(*first.Next)
			if last == nil || len(last.Items) != 1 || last.Next != nil {
				t.Fatal("final page")
			}
			seen := map[uuid.UUID]bool{}
			for _, ref := range append(first.Items, last.Items...) {
				if seen[ref.ID] || ref.Linked != 1 {
					t.Fatal("duplicate or wrong basis")
				}
				seen[ref.ID] = true
				switch ref.ID {
				case archived:
					if ref.Status != "Archived" || len(ref.Sections) != 0 {
						t.Fatal("archived text")
					}
				case edited:
					if ref.Version != 2 || len(ref.Sections["resume"]) == 0 {
						t.Fatal("missing revised note")
					}
				default:
					if !ref.Truncated {
						t.Fatal("truncation lost")
					}
				}
			}
			if !seen[edited] || !seen[archived] {
				t.Fatal("missing versions")
			}
			now := send("manage", reader, remote.Request{Kind: "idea_get", Object: edited}, 200)
			old := send("manage", reader, remote.Request{Kind: "idea_version", Object: edited, ExactRevision: 1}, 200)
			needle := []byte("revised-hypothesis")
			if now.Version != 2 || old.Version != 1 || !bytes.Contains(now.Context, needle) || bytes.Contains(old.Context, needle) {
				t.Fatal("mixed versions")
			}
			send("manage", key, remote.Request{Kind: "idea_untrace", Object: withdrawn, Version: 1, Key: uuid.New()}, 200)
			page := read(0)
			raw, _ := json.Marshal(page)
			if page == nil || page.Next != nil || len(page.Items) != 4 || bytes.Contains(raw, needle) || bytes.Contains(raw, []byte(edited.String())) {
				t.Fatal("withdrawn association")
			}
			if other, err := q.TicketIdeas(ctx, w, b, ticket, 0); err != nil || other != nil {
				t.Fatal("project boundary")
			}
		})
		send("manage", key, traceReq, 200)
		func() {
			for range 5 {
				extra := uuid.New()
				defer exec("DELETE FROM ideas WHERE id=$1", extra)
				defer exec("DELETE FROM idea_events WHERE idea_id=$1", extra)
				defer exec("DELETE FROM idea_provenance WHERE idea_id=$1", extra)
				raw, _ := json.Marshal(map[string]string{"original": strings.Repeat("原话", 300)})
				send("manage", key, remote.Request{Kind: "idea_write", Object: extra, Key: uuid.New(), Task: raw}, 200)
				data := bytes.ReplaceAll(traceBody, []byte(id.String()), []byte(extra.String()))
				send("manage", key, remote.Request{Kind: "idea_trace", Object: uuid.New(), Key: uuid.New(), Version: 1, Task: data}, 200)
			}
			page, e := q.TicketIdeas(ctx, w, p, ticket, 0)
			must(e)
			if page == nil || page.Next == nil || len(page.Items) != 4 {
				t.Fatal("page one")
			}
			page, e = q.TicketIdeas(ctx, w, p, ticket, *page.Next)
			must(e)
			if page == nil || page.Next != nil || len(page.Items) != 2 {
				t.Fatal("page two")
			}
		}()
		func() {
			ask := remote.Request{Kind: "idea_evidence", Object: ticket, Task: json.RawMessage(`{"question":"latency","speaker":"user"}`)}
			var prev *uuid.UUID
			for idx, quote := range []string{"reject for latency", "revised choice"} {
				tid := uuid.New()
				src := map[string]any{"idea_id": id, "session_id": sid, "ticket_id": ticket, "topic": "network", "first_message": "3", "last_message": "4", "speaker": "user", "provider": "fixture", "availability": "available", "relation": "cites"}
				if prev != nil {
					src["relation"] = "supersedes"
					src["replaces"] = prev
				}
				raw, _ := json.Marshal(src)
				send("manage", key, remote.Request{Kind: "idea_trace", Object: tid, Version: 14, Task: raw, Key: uuid.New()}, 200)
				share := func(text string, want int) {
					data, _ := json.Marshal(map[string]any{"text": text, "before": "context", "status": []string{"objection", "correction"}[idx], "at": time.Now(), "project_readers": true})
					send("manage", key, remote.Request{Kind: "idea_excerpt", Object: tid, Version: 14, Task: data, Key: uuid.New()}, want)
				}
				share("password=unsafe", 400)
				share(quote, 200)
				prev = &tid
			}
			got := send("manage", reader, ask, 200).Context
			for _, str := range []string{"superseded", "revised choice", "reject for latency"} {
				if !bytes.Contains(got, []byte(str)) {
					t.Fatal(string(got))
				}
			}
			meta := send("manage", reader, remote.Request{Kind: "idea_sources", Object: ticket, Task: json.RawMessage(`{"from":"ticket"}`)}, 200)
			if bytes.Contains(meta.Context, []byte("revised choice")) {
				t.Fatal("metadata quote leak")
			}
			send("manage", key, remote.Request{Kind: "idea_untrace", Object: *prev, Version: 14, Key: uuid.New()}, 200)
			if bytes.Contains(send("manage", reader, ask, 200).Context, []byte("revised choice")) {
				t.Fatal("withdrawn excerpt")
			}
			ask.Project = b
			data, e := q.IdeaEvidence(ctx, w, ask)
			must(e)
			if bytes.Contains(data, []byte("latency")) {
				t.Fatal("cross project")
			}
		}()
		for _, topic := range []string{"First topic", "Second topic"} {
			tid, trace := uuid.New(), uuid.New()
			defer exec("DELETE FROM owner_captures WHERE id=$1", tid)
			build := func(last string) remote.Request {
				body, _ := json.Marshal(map[string]any{"ticket": map[string]any{"Title": topic, "Tags": []string{}}, "trace_id": trace, "reason": "explicit request", "idea_version": 14, "source": map[string]any{"idea_id": id, "topic": topic, "first_message": "1", "last_message": last, "speaker": "user", "provider": "fixture", "availability": "unknown", "relation": "cites"}})
				return remote.Request{Kind: "discussion_task", Object: tid, Task: body, Key: uuid.New()}
			}
			send("manage", key, build(""), 400)
			create := build("2")
			send("manage", reader, create, 403)
			for range 2 {
				res := send("manage", key, create, 200)
				restored := send("context", reader, remote.Request{TicketKey: res.TicketKey}, 200)
				if !bytes.Contains(restored.Context, []byte("idea_background")) || !bytes.Contains(restored.Context, []byte(id.String())) || bytes.Contains(restored.Context, []byte("reject for latency")) {
					t.Fatal("background missing or private excerpt present")
				}
				portable := send("manage", reader, remote.Request{Kind: "idea_portable", Object: id}, 200)
				if !bytes.Contains(portable.Context, []byte(trace.String())) || bytes.Contains(portable.Context, []byte("reject for latency")) {
					t.Fatal("portable references")
				}
				if res.TicketKey == "" || !bytes.Contains(res.Context, []byte(trace.String())) {
					t.Fatal("missing receipt")
				}
			}
			for from, target := range map[string]uuid.UUID{"ticket": tid, "idea": id} {
				data, e := q.IdeaSources(ctx, w, remote.Request{Project: p, Object: target, Task: json.RawMessage(`{"from":"` + from + `"}`)})
				must(e)
				if bytes.Count(data, []byte(trace.String())) != 1 || !bytes.Contains(data, []byte(topic)) || from == "ticket" && bytes.Contains(data, []byte("Scoped")) {
					t.Fatal("discussion source")
				}
			}
		}
		hiddenSources, e := q.IdeaSources(ctx, w, remote.Request{Project: b, Object: id, Task: json.RawMessage(`{"from":"idea"}`)})
		must(e)
		if bytes.Contains(hiddenSources, []byte(traceID.String())) || bytes.Contains(hiddenSources, []byte(sid.String())) || !bytes.Contains(hiddenSources, []byte("unknown")) {
			t.Fatal("source metadata leaked")
		}
		if strings.Contains(search(`{"project":"`+b.String()+`"}`, 0), id.String()) {
			t.Fatal("stale B")
		}
		for _, rev := range []int64{6, 12, 13} {
			out := send("manage", reader, remote.Request{Kind: "idea_export", Object: id, ExactRevision: rev}, 200)
			if out.Version != rev || bytes.Contains(out.Context, []byte("restricted excerpt")) {
				t.Fatal("historical export")
			}
		}
		send("manage", reader, remote.Request{Kind: "idea_version", Object: id, ExactRevision: 6}, 200)
		send("manage", reader, remote.Request{Kind: "idea_get", Object: other}, 200)
		must(grants.RevokeGrant(ctx, owner, gid))
		send("manage", key, get, 401)
		send("manage", key, req, 401)
	})
	t.Run("vault isolation", func(t *testing.T) {
		grant := func() (uuid.UUID, string) {
			sid, _ := registerBoundSession(t, ctx, db.New(h.store.Pool), w, p, "native", "test")
			gid, key, err := grants.Issue(ctx, owner, db.GrantRequest{Session: sid, Project: p, Scopes: []authority.Scope{authority.Read, authority.VaultManage}, Expires: time.Now().Add(time.Hour)})
			must(err)
			return gid, key
		}
		g, key := grant()
		g2, peer := grant()
		device, id := uuid.New(), uuid.New()
		read := remote.Request{Kind: "vault_status", Key: uuid.New()}
		send("manage", token, read, 403)
		req := remote.Request{Kind: "vault_pair", Object: uuid.New(), Key: uuid.New(), Task: json.RawMessage(`{"Device":"` + device.String() + `"}`)}
		run := func(code int) remote.Response { return send("manage", key, req, code) }
		if run(200).State != "pending" {
			t.Fatal("pair")
		}
		if bytes.Contains(send("manage", peer, read, 200).Context, []byte(device.String())) {
			t.Fatal("foreign proposal")
		}
		var actor uuid.UUID
		must(h.store.Pool.QueryRow(ctx, "SELECT id FROM actors WHERE workspace_id=$1 AND role='owner'", w).Scan(&actor))
		approve := func(project uuid.UUID, want int) {
			buf, _ := json.Marshal(map[string]any{"Request": req.Object, "Device": device, "Project": project, "Action": "approve_request"})
			r := httptest.NewRequest("POST", "/app/board/vault", bytes.NewReader(buf))
			r.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h.vaultOwner(rec, r, actor)
			if rec.Code != want {
				t.Fatalf("owner decision got %d want %d", rec.Code, want)
			}
		}
		approve(uuid.New(), 409)
		approve(p, 200)
		approve(p, 409)
		if bytes.Contains(send("manage", key, read, 200).Context, []byte("code_hash")) {
			t.Fatal("pair secret")
		}
		exec(`UPDATE vault_pairs SET project_id=$2,token_hash='test',code_hash=NULL,codex=true WHERE device=$1`, device, p)
		req = remote.Request{Kind: "vault_dispatch", Ticket: next, Object: id, Key: uuid.New(), Task: json.RawMessage(`{"File":"README.md","Prompt":"read","Device":"` + device.String() + `"}`)}
		run(409)
		exec("UPDATE vault_pairs SET seen=now() WHERE device=$1", device)
		req.Key = uuid.New()
		run(200)
		run(200)
		if bytes.Contains(send("manage", peer, read, 200).Context, []byte(id.String())) {
			t.Fatal("foreign run")
		}
		assertVault := func(state, observation string) {
			t.Helper()
			var status struct {
				Runs []struct {
					ID                 uuid.UUID
					State, Observation string
				}
			}
			must(json.Unmarshal(send("manage", key, read, 200).Context, &status))
			if len(status.Runs) != 1 || status.Runs[0].ID != id || status.Runs[0].State != state || status.Runs[0].Observation != observation {
				t.Fatal(status)
			}
		}
		exec("UPDATE vault_pairs SET seen=now()-interval '31 minutes' WHERE device=$1", device)
		exec("UPDATE vault_runs SET created=now()-interval '31 minutes',expires=now()-interval '1 minute' WHERE id=$1", id)
		assertVault("expired", "expired_unsent")
		exec("UPDATE vault_runs SET created=now(),expires=now()+interval '30 minutes' WHERE id=$1", id)
		trusted := send("status", key, remote.Request{}, 200).Session
		for range 2 {
			must(pgx.BeginFunc(ctx, h.store.Pool, func(tx pgx.Tx) error {
				reply := map[string]any{}
				if err := vaultNext(ctx, tx, w, device, reply); err != nil {
					return err
				}
				order, ok := reply["request"].(map[string]any)
				if !ok || order["session"] != trusted.String() || order["id"] != id.String() {
					t.Fatal("missing or untrusted session")
				}
				return nil
			}))
		}
		assertVault("queued", "unconfirmed")
		exec("UPDATE vault_runs SET created=now()-interval '31 minutes',expires=now()-interval '1 minute' WHERE id=$1", id)
		assertVault("expired", "unconfirmed")
		exec("UPDATE vault_runs SET state='running' WHERE id=$1", id)
		assertVault("running", "observation_lost")
		exec("UPDATE vault_pairs SET seen=now() WHERE device=$1", device)
		assertVault("running", "")
		req = remote.Request{Kind: "vault_control", Object: id, Key: uuid.New(), Source: "stop"}
		send("manage", peer, req, 409)
		for _, pair := range [][2]string{{"running", "pause"}, {"paused", "resume"}} {
			exec("UPDATE vault_runs SET state=$2,offered=true,control=NULL WHERE id=$1", id, pair[0])
			req.Source = pair[1]
			req.Key = uuid.New()
			run(200)
		}
		req.Source = "stop"
		req.Key = uuid.New()
		run(200)
		exec("UPDATE vault_pairs SET revoked=true WHERE device=$1", device)
		req.Key = uuid.New()
		run(409)
		if !bytes.Contains(send("manage", key, read, 200).Context, []byte("paused")) {
			t.Fatal("control did not await device")
		}
		exec("DELETE FROM vault_runs WHERE id=$1", id)
		must(grants.RevokeGrant(ctx, owner, g))
		must(grants.RevokeGrant(ctx, owner, g2))
	})
	t.Run("project calendar", func(t *testing.T) {
		sid, _ := registerBoundSession(t, ctx, db.New(h.store.Pool), w, p, "native", "test")
		gid, key, err := grants.Issue(ctx, owner, db.GrantRequest{Session: sid, Project: p, Scopes: []authority.Scope{authority.Read, authority.CalendarRead, authority.CalendarWrite}, Expires: time.Now().Add(time.Hour)})
		must(err)
		defer func() { must(grants.RevokeGrant(ctx, owner, gid)) }()
		id := uuid.New()
		read := remote.Request{Kind: "calendar", Object: id, Key: uuid.New()}
		send("manage", reader, read, 403)
		req := remote.Request{Kind: "create_entry", Object: id, Key: uuid.New(), Task: json.RawMessage(`{"Kind":"personal_task","Title":"London","Zone":"Europe/London","Start":"2030-07-12T10:00:00Z"}`)}
		send("manage", token, req, 403)
		run := func(want int) remote.Response { return send("manage", key, req, want) }
		run(200)
		run(200)
		req.Kind = "edit_entry"
		req.Version = 1
		req.Key = uuid.New()
		run(200)
		req.Key = uuid.New()
		run(409)
		req.Kind = "create_reminder"
		req.Version = 2
		req.Key = uuid.New()
		req.Task = json.RawMessage(`{"Due":"2030-07-12T09:00:00+01:00"}`)
		var res struct{ Reminder uuid.UUID }
		must(json.Unmarshal(run(200).Context, &res))
		run(200)
		for _, kind := range []string{"edit_reminder", "cancel_reminder"} {
			req.Kind = kind
			req.Key = uuid.New()
			req.Task = json.RawMessage(`{"Due":"2030-07-12T08:30:00Z","JobVersion":1,"Reminder":"` + res.Reminder.String() + `"}`)
			out := run(200)
			if kind == "edit_reminder" {
				must(json.Unmarshal(out.Context, &res))
			}
		}
		var entries []struct {
			Reminders []struct {
				State    string
				Delivery struct {
					Channel, Consumer string
					LastAttempt       *struct{} `json:"last_attempt"`
				}
			}
		}
		must(json.Unmarshal(send("manage", key, read, 200).Context, &entries))
		if len(entries) != 1 || len(entries[0].Reminders) != 2 {
			t.Fatal("missing cancelled jobs")
		}
		for _, job := range entries[0].Reminders {
			if job.State != "dead" || job.Delivery.Channel != "local-preview" || job.Delivery.Consumer != "none" || job.Delivery.LastAttempt != nil {
				t.Fatal("unexpected preview status", job)
			}
		}
		req.Kind = "cancel_entry"
		req.Key = uuid.New()
		run(200)
		if !bytes.Contains(send("manage", key, read, 200).Context, []byte("true")) {
			t.Fatal("archive")
		}
		private := uuid.New()
		exec(`INSERT INTO calendar_items(workspace_id,owner_id,id,kind,title,time_zone,local_start,all_day) SELECT workspace_id,owner_id,$2,kind,title,time_zone,local_start,all_day FROM calendar_items WHERE id=$1`, id, private)
		window := remote.Request{Kind: "occurrences", Object: private, Task: json.RawMessage(`{"From":"2030-07-12","Days":2}`)}
		send("manage", reader, window, 403)
		send("manage", key, window, 404)
		read.Object = private
		if string(send("manage", key, read, 200).Context) != "[]" {
			t.Fatal("private item")
		}
		req.Object = private
		req.Version = 1
		req.Key = uuid.New()
		run(409)
	})
	t.Run("owner access decisions", func(t *testing.T) {
		requester := issue(authority.Read)
		status := send("status", requester, remote.Request{}, 200)
		if !bytes.Contains(status.Context, []byte("project_scopes")) {
			t.Fatal("missing capabilities")
		}
		for _, test := range []string{"deny", "expired", "issue", "revoke"} {
			req := remote.Request{Kind: "request_access", Object: uuid.New(), Key: uuid.New(), Source: "revoke", Summary: "owner review"}
			if test == "issue" {
				req.Source = "issue"
				req.Task, _ = json.Marshal(db.GrantRequest{Session: status.Session, Project: p, Scopes: []authority.Scope{authority.Read}, Expires: time.Now().Add(time.Hour)})
			}
			send("manage", requester, req, 200)
			send("manage", requester, req, 200)
			if _, err := grants.ReviewAccess(ctx, status.Session, req.Object, "approve"); err == nil {
				t.Fatal("self approval")
			}
			_, err := grants.ReviewAccess(ctx, owner, req.Object, "inspect")
			must(err)
			decision := "approve"
			if test == "expired" {
				exec("UPDATE access_requests SET expires_at=now() WHERE id=$1", req.Object)
			}
			if test == "deny" {
				decision = "deny"
			}
			_, err = grants.ReviewAccess(ctx, owner, req.Object, decision)
			if (err != nil) != (test == "expired") {
				t.Fatalf("%s: %v", test, err)
			}
			if _, err := grants.ReviewAccess(ctx, owner, req.Object, "approve"); err == nil {
				t.Fatal("decision replay")
			}
			if test != "revoke" {
				out := send("history", requester, remote.Request{Object: req.Object}, 200)
				if bytes.Contains(out.Context, []byte("wu2_")) {
					t.Fatal("secret in history")
				}
			}
		}
		send("status", requester, remote.Request{}, 401)
		exec("DELETE FROM access_requests WHERE project_id=$1", p)
	})
	t.Run("scoped projects", func(t *testing.T) {
		newID := uuid.New()
		create := remote.Request{Kind: "create_project", Object: newID, Key: uuid.New(), Source: "REMOTE1", Title: "Created"}
		send("manage", token, create, 403)
		creator := issue(authority.Read, authority.ProjectCreate)
		send("manage", creator, create, 200)
		send("manage", creator, create, 200)
		create.Key = uuid.New()
		send("manage", creator, create, 409)
		sid, _ := registerBoundSession(t, ctx, db.New(h.store.Pool), w, p, "native", "test")
		gid, editor, err := grants.Issue(ctx, owner, db.GrantRequest{Session: sid, Project: p, Scopes: []authority.Scope{authority.Read, authority.ProjectManage}, Expires: time.Now().Add(time.Hour)})
		must(err)
		req := remote.Request{Kind: "edit_project", Object: newID, Version: 1, Key: uuid.New(), Title: "Rename"}
		send("manage", editor, req, 400)
		req.Object = p
		req.Key = uuid.New()
		req.Source = "REMOTE1"
		send("manage", editor, req, 409)
		req.Key = uuid.New()
		req.Source = "1bad"
		send("manage", editor, req, 400)
		req.Key = uuid.New()
		req.Source = "RENAME"
		send("manage", creator, req, 403)
		send("manage", editor, req, 200)
		send("manage", editor, req, 200)
		req.Source = ""
		req.Key = uuid.New()
		send("manage", editor, req, 409)
		for i, kind := range []string{"archive_project", "restore_project"} {
			req.Kind = kind
			req.Key = uuid.New()
			req.Version = int64(2 + i)
			send("manage", editor, req, 200)
			var data struct {
				Project struct {
					Archived bool
					Key      string
					Name     string
				}
			}
			must(json.Unmarshal(send("history", reader, remote.Request{}, 200).Context, &data))
			if data.Project.Archived != (i == 0) || data.Project.Name != "Rename" || data.Project.Key != "RENAME" {
				t.Fatal("wrong project state")
			}
		}
		must(grants.RevokeGrant(ctx, owner, gid))
		exec("DELETE FROM projects WHERE id=$1", newID)
	})
	t.Run("document publication", func(t *testing.T) {
		sid, _ := registerBoundSession(t, ctx, db.New(h.store.Pool), w, p, "native", "test")
		gid, publisher, err := grants.Issue(ctx, owner, db.GrantRequest{Session: sid, Project: p, Scopes: []authority.Scope{authority.Read, authority.SpecPublish}, Expires: time.Now().Add(time.Hour)})
		must(err)
		doc := uuid.New()
		draft := remote.Request{Kind: "spec", Object: doc, Key: uuid.New(), Title: "Proposal", Summary: "草稿"}
		first := send("manage", token, draft, 200)
		only := send("manage", reader, remote.Request{Kind: "document_sources", Task: json.RawMessage(`{"hub_only":true,"query":"Proposal"}`)}, 200)
		if !bytes.Contains(only.Context, []byte(doc.String())) || bytes.Contains(only.Context, []byte("草稿")) {
			t.Fatalf("unexpected metadata %s", only.Context)
		}
		view := remote.Request{Kind: "foundations", Object: doc}
		send("manage", reader, view, 404)
		send("manage", reader, remote.Request{Kind: "foundations", Key: uuid.New()}, 400)
		pub := remote.Request{Kind: "publish_spec", Object: doc, Key: uuid.New(), Version: first.Version, Summary: "批准发布"}
		send("manage", token, pub, 403)
		wrong := pub
		wrong.Kind = "publish_instruction"
		send("manage", publisher, wrong, 403)
		send("manage", issue(authority.Read, authority.InstructionPublish), wrong, 409)
		saved := send("manage", publisher, pub, 200)
		send("manage", publisher, pub, 200)
		pub.Key = uuid.New()
		send("manage", publisher, pub, 409)
		send("history", reader, remote.Request{HistoryPage: "revisions", Object: doc, BeforeRevision: -1}, 400)
		send("history", reader, remote.Request{HistoryPage: "sessions", Object: doc}, 400)
		index := send("history", reader, remote.Request{HistoryPage: "index", Object: doc}, 200).Context
		if strings.Contains(string(index), "草稿") || !strings.Contains(string(index), "body_sha256") {
			t.Fatal("invalid index")
		}
		exact := send("history", reader, remote.Request{HistoryPage: "revisions", Object: doc, ExactRevision: 1}, 200).Context
		if !strings.Contains(string(exact), "草稿") {
			t.Fatal("missing published text")
		}
		send("history", reader, remote.Request{HistoryPage: "sessions"}, 200)
		for _, in := range []remote.Request{{HistoryPage: "document"}, {HistoryPage: "export", Object: doc}, {HistoryPage: "document", Object: doc, BeforeRevision: 1}, {Task: json.RawMessage(`{}`)}} {
			send("history", reader, in, 400)
		}
		for _, page := range []string{"", "candidates", "export"} {
			var fields map[string]json.RawMessage
			must(json.Unmarshal(send("history", reader, remote.Request{HistoryPage: page}, 200).Context, &fields))
			if fields["project"] == nil || (fields["sessions"] != nil) != (page == "export") || (fields["tasks"] != nil) != (page != "") {
				t.Fatalf("wrong projection %q", page)
			}
		}
		send("history", reader, remote.Request{HistoryPage: "export", Task: json.RawMessage(`{}`)}, 400)
		send("history", reader, remote.Request{HistoryPage: "export", TicketKey: "missing"}, 404)
		var page struct {
			Next string `json:"next_cursor"`
		}
		export := remote.Request{HistoryPage: "export", Task: json.RawMessage(`{"limit":1}`)}
		must(json.Unmarshal(send("history", reader, export, 200).Context, &page))
		if page.Next == "" {
			t.Fatal("missing export cursor")
		}
		export.Task, _ = json.Marshal(map[string]any{"limit": 1, "cursor": page.Next})
		send("history", reader, export, 200)
		selected := send("manage", reader, remote.Request{Kind: "capabilities", Task: json.RawMessage(`{"operations":["board.history_document"]}`)}, 200)
		var report capabilityReport
		must(json.Unmarshal(selected.Context, &report))
		if len(report.Operations) != 1 || report.Operations["board.history_document"].Entry != "history document" {
			t.Fatal("capability projection")
		}
		send("manage", reader, remote.Request{Kind: "capabilities", Task: json.RawMessage(`{"operations":[]}`)}, 400)
		draft.Version = saved.Version
		draft.Key = uuid.New()
		draft.Summary = "后续修订"
		send("manage", token, draft, 200)
		var result struct {
			Revisions []db.DocumentRevision
			Documents []db.Document
		}
		must(json.Unmarshal(send("history", reader, remote.Request{Object: doc}, 200).Context, &result))
		limited := send("history", reader, remote.Request{HistoryPage: "document", Object: doc, ExactRevision: 1}, 200)
		result.Revisions = nil
		result.Documents = nil
		must(json.Unmarshal(limited.Context, &result))
		if len(result.Revisions) != 1 || result.Revisions[0].Body != "草稿" || len(result.Documents) != 1 || result.Documents[0].Body != draft.Summary {
			t.Fatal("draft and publication not isolated")
		}
		body := string(send("manage", reader, view, 200).Context)
		if strings.Contains(body, draft.Summary) || strings.Contains(body, "草稿") || !strings.Contains(body, doc.String()) || !strings.Contains(body, result.Revisions[0].BodySha256) {
			t.Fatal("expected only the published spec reference", body)
		}
		send("manage", reader, remote.Request{Kind: "foundations", Object: uuid.New()}, 404)
		must(grants.RevokeGrant(ctx, owner, gid))
		send("manage", publisher, view, 401)
	})
	for _, kind := range []string{"spec", "reference", "task", "message"} {
		m := remote.Request{Kind: kind, Object: uuid.New(), Key: uuid.New(), Title: "Remote record", Source: "docs", Summary: "hello", Recipient: send("status", peerWriter, remote.Request{}, 200).Session, Task: json.RawMessage(`{"Title":"Remote record","Tags":[]}`)}
		if kind == "spec" {
			m.Summary = string(bytes.Repeat([]byte("中文长文"), 1024))
		}
		send("manage", reader, m, 403)
		result := send("manage", token, m, 200)
		replay := send("manage", token, m, 200)
		identity := send("status", token, remote.Request{}, 200)
		for _, receipt := range []remote.Response{result, replay} {
			if receipt.Device == uuid.Nil || receipt.Device != identity.Device || receipt.Session != identity.Session || receipt.Version != result.Version {
				t.Fatal("management receipt lost authenticated identity or version")
			}
		}
		conflict := m
		conflict.Title += " changed"
		send("manage", token, conflict, 409)
		if kind == "spec" && !bytes.Contains(send("history", token, remote.Request{Object: m.Object}, 200).Context, []byte(m.Summary)) {
			t.Fatal("long draft did not round trip")
		}
		m.Key = uuid.New()
		m.Version = result.Version
		if kind == "message" {
			m.Kind = "receipt"
			send("manage", token, m, 400)
			send("manage", peerWriter, m, 200)
			if bytes.Contains(send("history", reader, remote.Request{Object: m.Object}, 200).Context, []byte("hello")) {
				t.Fatal("private message leaked")
			}
		} else {
			m.Title = "Updated"
			m.Task = json.RawMessage(`{"Title":"Updated","Tags":[]}`)
			send("manage", token, m, 200)
		}
		history := send("history", token, remote.Request{Object: m.Object}, 200)
		want := "Updated"
		if kind == "message" {
			want = "receipt"
		}
		if !bytes.Contains(history.Context, []byte(want)) {
			t.Fatalf("missing %s %s", kind, history.Context)
		}
		if kind == "task" {
			_, err := h.store.Pool.Exec(ctx, "DELETE FROM owner_captures WHERE id=$1", m.Object)
			must(err)
		}
	}

	t.Run("headless board", func(t *testing.T) {
		parent, a, b := uuid.New(), uuid.New(), uuid.New()
		write := func(id uuid.UUID, version int64, extra map[string]any, status int) int64 {
			extra["Title"] = "Headless " + id.String()
			extra["Tags"] = []string{"Headless"}
			body, err := json.Marshal(extra)
			must(err)
			req := remote.Request{Kind: "task", Object: id, Key: uuid.New(), Version: version, Task: body}
			send("manage", reader, req, 403)
			result := send("manage", token, req, status)
			if status == 200 && version == 0 {
				replay := send("manage", token, req, status)
				checkTask := func(page string, task any, status int) json.RawMessage {
					b, err := json.Marshal(task)
					must(err)
					return send("history", reader, remote.Request{HistoryPage: page, Task: b}, status).Context
				}
				brief := checkTask("brief", map[string]any{"keys": []string{result.TicketKey, "OTHER-321", result.TicketKey}}, 200)
				var batchBrief struct {
					Items []struct {
						Key    string
						Ticket *struct {
							Title string
							ID    uuid.UUID
						}
					}
				}
				must(json.Unmarshal(brief, &batchBrief))
				if len(batchBrief.Items) != 3 || batchBrief.Items[0].Ticket == nil || batchBrief.Items[0].Ticket.Title != extra["Title"] || batchBrief.Items[1].Ticket != nil || batchBrief.Items[2].Ticket == nil || batchBrief.Items[2].Ticket.ID != id {
					t.Fatal("invalid batch brief", string(brief))
				}
				checkTask("tickets", map[string]any{"limit": 101}, 400)
				checkTask("verify", map[string]any{"items": []any{}}, 400)
				checkTask("tickets", map[string]any{"titles": []string{}}, 400)
				titles := checkTask("tickets", map[string]any{"titles": []string{extra["Title"].(string)}}, 200)
				if !bytes.Contains(titles, []byte(id.String())) || bytes.Contains(titles, []byte("description")) {
					t.Fatalf("invalid filtered projection %s", titles)
				}
				batch := []any{map[string]any{"id": id, "expected": map[string]any{"version": result.Version, "tags": extra["Tags"], "title": extra["Title"]}},
					map[string]any{"id": uuid.New(), "expected": map[string]any{"version": 2}},
					map[string]any{"id": id, "expected": map[string]any{"title": "wrong", "acceptance": []string{"injected"}}}}
				var verified struct {
					Items []struct {
						Status string
						Fields []string
					}
				}
				raw := checkTask("verify", map[string]any{"items": batch}, 200)
				must(json.Unmarshal(raw, &verified))
				if len(verified.Items) != 3 || verified.Items[0].Status != "match" || verified.Items[1].Status != "unavailable" || verified.Items[2].Status != "different" || strings.Join(verified.Items[2].Fields, ",") != "acceptance,title" {
					t.Fatalf("bad verification %s", raw)
				}
				if result.TicketKey == "" || replay.TicketKey != result.TicketKey {
					t.Fatal("missing or unstable key")
				}
				lookup := send("history", token, remote.Request{TicketKey: strings.ToLower(result.TicketKey)}, 200)
				if lookup.Ticket == nil || *lookup.Ticket != id || !strings.Contains(string(lookup.Context), result.TicketKey) {
					t.Fatal("wrong key lookup")
				}
				page := send("history", reader, remote.Request{TicketKey: result.TicketKey, HistoryPage: "events", Task: json.RawMessage(`{"limit":3}`)}, 200)
				var filtered struct {
					Project uuid.UUID
					Events  []json.RawMessage
				}
				if json.Unmarshal(page.Context, &filtered) != nil || filtered.Project != p || filtered.Events == nil || len(filtered.Events) > 3 {
					t.Fatal("bad history page")
				}
				send("history", token, remote.Request{TicketKey: result.TicketKey, Object: id}, 400)
				send("context", token, remote.Request{TicketKey: "UNKNOWN-999999"}, 404)
			}
			return result.Version
		}
		read := func(id uuid.UUID, parent *uuid.UUID, version int64, state string, archived bool) {
			var data struct {
				Tasks []struct {
					ID       uuid.UUID
					Parent   *uuid.UUID `json:"parent_id"`
					Version  int64
					State    string
					Archived bool
				}
			}
			must(json.Unmarshal(send("history", token, remote.Request{Object: id}, 200).Context, &data))
			if len(data.Tasks) != 1 {
				t.Fatal("missing card")
			}
			card := data.Tasks[0]
			if card.ID != id || card.Version != version || card.State != state || card.Archived != archived || (card.Parent == nil) != (parent == nil) || parent != nil && *card.Parent != *parent {
				t.Fatalf("unexpected readback %+v", card)
			}
		}
		t.Run("ticket delta", func(t *testing.T) {
			root, child := uuid.New(), uuid.New()
			defer exec("DELETE FROM owner_captures WHERE id=ANY($1)", []uuid.UUID{root, child})
			type index struct {
				Baseline, Digest, Reason string
				Cursor                   string `json:"next_cursor"`
				Items                    []struct {
					ID           uuid.UUID
					Parent       *uuid.UUID `json:"parent_id"`
					Archived     bool
					Dependencies []uuid.UUID `json:"depends_on_ids"`
				}
				Removed []uuid.UUID
				Reset   bool
			}
			filter := map[string]any{"titles": []string{"Headless " + root.String(), "Headless " + child.String()}, "limit": 1}
			fetch := func(auth string, status int) index {
				raw, e := json.Marshal(filter)
				must(e)
				result := send("history", auth, remote.Request{HistoryPage: "tickets", Task: raw}, status)
				var page index
				if status == 200 {
					must(json.Unmarshal(result.Context, &page))
				}
				return page
			}
			initial := fetch(reader, 200)
			if initial.Baseline == "" || len(initial.Items) != 0 || len(initial.Digest) != 64 {
				t.Fatal("missing empty baseline")
			}
			filter["baseline"] = initial.Baseline
			filter["digest"] = initial.Digest
			if next := fetch(reader, 200); next.Baseline != initial.Baseline || next.Reset {
				t.Fatal("unchanged baseline")
			}
			if next := fetch(token, 200); !next.Reset || next.Reason != "invalid_baseline" {
				t.Fatal("different grant reused baseline")
			}
			filter["query"] = "different"
			if !fetch(reader, 200).Reset {
				t.Fatal("different filter reused baseline")
			}
			delete(filter, "query")
			filter["digest"] = "tampered"
			if !fetch(reader, 200).Reset {
				t.Fatal("tampered digest accepted")
			}
			filter["digest"] = initial.Digest
			write(root, 0, map[string]any{}, 200)
			version := write(child, 0, map[string]any{"Move": true, "Parent": root}, 200)
			first := fetch(reader, 200)
			if first.Cursor == "" || first.Baseline != "" || len(first.Items) != 1 {
				t.Fatal("missing continuation")
			}
			filter["cursor"] = first.Cursor
			second := fetch(reader, 200)
			if second.Baseline == "" || second.Cursor != "" || len(second.Items) != 1 || second.Items[0].ID == first.Items[0].ID {
				t.Fatal("invalid last page")
			}
			if replay := fetch(reader, 200); replay.Digest != second.Digest || replay.Items[0].ID != second.Items[0].ID {
				t.Fatal("replay changed page")
			}
			filter["cursor"] = "bogus"
			fetch(reader, 400)
			filter["cursor"] = first.Cursor
			version = write(child, version, map[string]any{"Move": true, "Parent": nil, "Plan": map[string]any{"Type": "general", "Dependencies": []uuid.UUID{root}}}, 200)
			if changed := fetch(reader, 200); !changed.Reset || changed.Reason != "view_changed" || len(changed.Items) != 0 {
				t.Fatal("mixed snapshots")
			}
			delete(filter, "cursor")
			filter["baseline"] = second.Baseline
			filter["digest"] = second.Digest
			moved := fetch(reader, 200)
			if len(moved.Items) != 1 || moved.Items[0].ID != child || moved.Items[0].Parent != nil || len(moved.Items[0].Dependencies) != 1 || moved.Items[0].Dependencies[0] != root {
				t.Fatalf("move %+v", moved)
			}
			filter["state"] = "todo"
			delete(filter, "baseline")
			delete(filter, "digest")
			active := fetch(reader, 200)
			filter["cursor"] = active.Cursor
			active = fetch(reader, 200)
			delete(filter, "cursor")
			delete(filter, "state")
			filter["baseline"] = moved.Baseline
			filter["digest"] = moved.Digest
			version = write(child, version, map[string]any{"State": "cancelled"}, 200)
			send("manage", token, remote.Request{Kind: "task", Object: child, Key: uuid.New(), Version: version, Task: json.RawMessage(`{"Archived":true}`)}, 200)
			archived := fetch(reader, 200)
			if len(archived.Items) != 1 || !archived.Items[0].Archived {
				t.Fatalf("missing archive %+v", archived)
			}
			filter["state"] = "todo"
			filter["baseline"] = active.Baseline
			filter["digest"] = active.Digest
			deleted := fetch(reader, 200)
			if len(deleted.Removed) != 1 || deleted.Removed[0] != child || len(deleted.Items) != 0 {
				t.Fatalf("missing tombstone %+v", deleted)
			}
			delete(filter, "baseline")
			delete(filter, "digest")
			if all := fetch(reader, 200); all.Digest != deleted.Digest || len(all.Items) != 1 {
				t.Fatal("different from clean rebuild")
			}
		})
		t.Run("cancel parent after all descendants are cancelled", func(t *testing.T) {
			root, child, leaf := uuid.New(), uuid.New(), uuid.New()
			defer exec("DELETE FROM owner_captures WHERE id=ANY($1)", []uuid.UUID{root, child, leaf})
			vr := write(root, 0, map[string]any{}, 200)
			vc := write(child, 0, map[string]any{"Move": true, "Parent": root}, 200)
			vl := write(leaf, 0, map[string]any{"Move": true, "Parent": child}, 200)
			cancel := func(id uuid.UUID, version int64, status int) int64 {
				return write(id, version, map[string]any{"State": "cancelled"}, status)
			}
			cancel(root, vr, 409)
			exec("UPDATE ticket_work SET state='cancelled' WHERE id=$1", child)
			exec("UPDATE ticket_work SET state='in_progress' WHERE id=$1", leaf)
			cancel(root, vr, 409)
			exec("UPDATE ticket_work SET state='todo' WHERE id=ANY($1)", []uuid.UUID{child, leaf})
			vl = cancel(leaf, vl, 200)
			vc = cancel(child, vc, 200)
			vr = cancel(root, vr, 200)
			read(root, nil, vr, "cancelled", false)
			read(child, &root, vc, "cancelled", false)
			read(leaf, &child, vl, "cancelled", false)
		})
		t.Run("parent only", func(t *testing.T) {
			dest, root, leaf := uuid.New(), uuid.New(), uuid.New()
			defer exec("DELETE FROM owner_captures WHERE id=ANY($1)", []uuid.UUID{dest, root, leaf})
			vd := write(dest, 0, map[string]any{}, 200)
			vr := write(root, 0, map[string]any{}, 200)
			vl := write(leaf, 0, map[string]any{"Move": true, "Parent": root}, 200)
			move := func(id uuid.UUID, version int64, parent *uuid.UUID) remote.Request {
				raw, err := json.Marshal(map[string]any{"Move": true, "Parent": parent})
				must(err)
				return remote.Request{Kind: "task", Object: id, Key: uuid.New(), Version: version, Task: raw}
			}
			send("manage", token, move(root, vr, &leaf), 409)
			for _, state := range []string{"backlog", "in_progress", "blocked", "done", "cancelled", "todo"} {
				exec("UPDATE ticket_work SET state=$2 WHERE id=$1", root, state)
				req := move(root, vr, &dest)
				send("manage", reader, req, 403)
				vr = send("manage", token, req, 200).Version
				send("manage", token, req, 200)
				req.Key = uuid.New()
				send("manage", token, req, 409)
				read(root, &dest, vr, state, false)
				read(leaf, &root, vl, "todo", false)
				vr = send("manage", token, move(root, vr, nil), 200).Version
				read(root, nil, vr, state, false)
			}
			exec("UPDATE ticket_work SET state='done' WHERE id=$1", dest)
			req := move(root, vr, &dest)
			var preview db.ReopenRequired
			must(json.Unmarshal(send("manage", token, req, 409).Context, &preview))
			if preview.Preview == "" || len(preview.Ancestors) != 1 || preview.Ancestors[0].ID != dest {
				t.Fatal("missing move impact")
			}
			read(root, nil, vr, "todo", false)
			read(dest, nil, vd, "done", false)
			req.Task, _ = json.Marshal(map[string]any{"Move": true, "Parent": dest, "Reopen": map[uuid.UUID]int64{dest: vd}})
			send("manage", token, req, 409)
			req.Source, req.Summary = preview.Preview, "Confirmed move and reopening"
			vr = send("manage", token, req, 200).Version
			read(dest, nil, vd+1, "in_progress", false)
			read(root, &dest, vr, "todo", false)
		})
		t.Run("last child leaves accepted group", func(t *testing.T) {
			group, child, dependent := uuid.New(), uuid.New(), uuid.New()
			defer exec("DELETE FROM owner_captures WHERE id=ANY($1)", []uuid.UUID{group, child, dependent})
			write(group, 0, map[string]any{"Plan": map[string]any{"Type": "general"}}, 200)
			version := write(child, 0, map[string]any{"Move": true, "Parent": group, "State": "cancelled"}, 200)
			current := send("context", token, remote.Request{Ticket: group}, 200)
			keyed := send("context", token, remote.Request{TicketKey: current.TicketKey}, 200)
			if keyed.Ticket == nil || *keyed.Ticket != group || *keyed.Snapshot != *current.Snapshot {
				t.Fatal("key changed execution snapshot")
			}
			send("complete", token, remote.Request{Ticket: group, Key: uuid.New(), Version: current.Version, Snapshot: *current.Snapshot, Summary: "accepted group"}, 200)
			write(dependent, 0, map[string]any{"Description": "dependent", "Plan": map[string]any{"Type": "general", "Prepared": true, "Criteria": []string{"ok"}, "Dependencies": []uuid.UUID{group}}}, 200)
			before := send("context", token, remote.Request{Ticket: dependent}, 200)
			send("manage", token, remote.Request{Kind: "task", Object: child, Version: version, Key: uuid.New(), Task: json.RawMessage(`{"Move":true,"Parent":null}`)}, 200)
			after := send("context", token, remote.Request{Ticket: dependent}, 200)
			var req db.Requirements
			must(json.Unmarshal(after.Context, &req))
			if req.Ready == nil || !*req.Ready || *before.Snapshot != *after.Snapshot {
				t.Fatal("lost accepted group proof")
			}
		})
		t.Run("combined wait cycles", func(t *testing.T) {
			x, y, i, j := uuid.New(), uuid.New(), uuid.New(), uuid.New()
			defer exec("DELETE FROM owner_captures WHERE id=ANY($1)", []uuid.UUID{x, y, i, j})
			dep := func(id uuid.UUID) map[string]any {
				return map[string]any{"Plan": map[string]any{"Type": "general", "Dependencies": []uuid.UUID{id}}}
			}
			write(x, 0, map[string]any{}, 200)
			write(y, 0, map[string]any{}, 200)
			bad := dep(x)
			bad["Move"], bad["Parent"] = true, x
			write(i, 0, bad, 400)
			vi := write(i, 0, dep(y), 200)
			write(i, vi, map[string]any{"Move": true, "Parent": y}, 400)
			read(i, nil, vi, "todo", false)
			vi = write(i, vi, map[string]any{"Move": true, "Parent": x}, 200)
			vj := write(j, 0, map[string]any{"Move": true, "Parent": y}, 200)
			write(j, vj, dep(x), 400)
			read(j, &y, vj, "todo", false)
			write(i, vi, dep(x), 400)
			good := dep(i)
			good["Move"], good["Parent"] = true, x
			write(j, vj, good, 200)
		})
		manual := uuid.New()
		v := write(manual, 0, map[string]any{"Description": "manual", "Plan": map[string]any{"Type": "general", "Prepared": true, "Criteria": []string{"ok"}}}, 200)
		defer exec("DELETE FROM owner_captures WHERE id=$1", manual)
		exec("INSERT INTO owner_board_moves(workspace_id,project_id,ticket_id,version,actor_id,previous_state,state,note) SELECT $1,$2,$3,$4,id,'todo','in_progress','manual' FROM actors WHERE workspace_id=$1 AND role='owner' LIMIT 1", w, p, manual, v+1)
		exec("UPDATE ticket_work SET state='in_progress',row_version=row_version+1 WHERE id=$1", manual)
		v = write(manual, v+1, map[string]any{"Description": "first change"}, 200)
		v = write(manual, v, map[string]any{"Description": "second change"}, 200)
		ctxManual := send("context", token, remote.Request{Ticket: manual}, 200)
		send("claim", token, remote.Request{Ticket: manual, Snapshot: *ctxManual.Snapshot, Version: v, Key: uuid.New()}, 409)
		vp := write(parent, 0, map[string]any{}, 200)
		va := write(a, 0, map[string]any{"Move": true, "Parent": parent}, 200)
		vb := write(b, 0, map[string]any{}, 200)
		vb = write(b, vb, map[string]any{"Move": true, "Parent": parent}, 200)
		read(b, &parent, vb, "todo", false)
		write(parent, vp, map[string]any{"Move": true, "Parent": a}, 409)
		write(a, va-1, map[string]any{"State": "cancelled"}, 409)
		write(a, va, map[string]any{"State": "done"}, 400)
		va = write(a, va, map[string]any{"Rank": 10}, 200)
		order := map[string]any{"Placement": map[string]any{"Expected": []uuid.UUID{b, a}, "Anchor": b}}
		if write(a, va, order, 200) != va {
			t.Fatal("sort advanced version")
		}
		write(a, va, order, 409)
		va = write(a, va, map[string]any{"Archived": true}, 200)
		read(a, &parent, va, "todo", true)
		va = write(a, va, map[string]any{"Description": "archived correction"}, 200)
		read(a, &parent, va, "todo", true)
		va = write(a, va, map[string]any{"Archived": false}, 200)
		va = write(a, va, map[string]any{"State": "cancelled"}, 200)
		va = write(a, va, map[string]any{"Description": "cancelled correction"}, 200)
		read(a, &parent, va, "cancelled", false)
		va = write(a, va, map[string]any{"State": "todo", "Move": true}, 200)
		read(a, nil, va, "todo", false)
		// Owner creation may reopen a completed parent. A planning grant must not.
		exec("UPDATE ticket_work SET state='done' WHERE project_id=$1 AND id=$2", p, parent)
		write(uuid.New(), 0, map[string]any{"Move": true, "Parent": parent}, 409)
		vp = write(parent, vp, map[string]any{"Description": "completed correction"}, 200)
		vb = write(b, vb, map[string]any{"Description": "closed ancestor"}, 200)
		read(b, &parent, vb, "todo", false)
		read(parent, nil, vp, "done", false)
		exec("DELETE FROM board_positions WHERE project_id=$1", p)
		exec("DELETE FROM owner_captures WHERE project_id=$1 AND id=ANY($2)", p, []uuid.UUID{parent, a, b})
	})
	send("manage", token, remote.Request{Kind: "approved", Object: uuid.New(), Key: uuid.New()}, 400)
	before := send("context", token, remote.Request{Ticket: next}, 200)
	send("claim", token, remote.Request{Ticket: next, Version: before.Version, Snapshot: *before.Snapshot, Key: uuid.New()}, 409)
	c := send("context", token, remote.Request{Ticket: ticket}, 200)
	req := remote.Request{Ticket: ticket, Snapshot: *c.Snapshot, Version: c.Version, Key: uuid.New()}
	checkAncestors := func(state string) {
		t.Helper()
		for _, parent := range groups {
			if got := send("context", token, remote.Request{Ticket: parent}, 200); got.State != state {
				t.Fatalf("ancestor %s: got %s, want %s", parent, got.State, state)
			}
		}
	}
	checkAncestors("todo")
	got := send("claim", token, req, 200)
	checkAncestors("todo")
	req.Version = got.Version
	req.Key = uuid.New()
	req.Workspace = json.RawMessage(`{"checkout":"isolated test"}`)
	verifySpace := spaceFixture(t, ctx, h, p)
	started := send("start", token, req, 200)
	verifySpace(*started.Execution)
	checkAncestors("in_progress")
	event := remote.Request{Ticket: ticket, Execution: *started.Execution, Version: started.Version, Snapshot: *c.Snapshot, Key: uuid.New(), Summary: "waiting on fixture"}
	blocked := send("block", token, event, 200)
	if blocked.State != "blocked" {
		t.Fatal("missing child block")
	}
	checkAncestors("in_progress")
	event.Key, event.Version, event.Summary = uuid.New(), blocked.Version, "fixture ready"
	resumed := send("resume", token, event, 200)
	started.Version = resumed.Version
	checkAncestors("in_progress")
	live := send("context", token, remote.Request{Ticket: ticket}, 200)
	if !live.Assigned || live.Execution == nil || *live.Execution != *started.Execution {
		t.Fatal("missing execution readback")
	}
	for _, tc := range []struct {
		id    uuid.UUID
		body  string
		count int
	}{{uuid.New(), "new spec", 0}, {p, "active instructions", 0}, {p, "changed instructions", 1}} {
		var count int
		must(h.store.Pool.QueryRow(ctx, "SELECT count(*) FROM ("+documentImpact+") d", w, p, tc.id, false, true, tc.body).Scan(&count))
		if count != tc.count {
			t.Fatal("incorrect impact", count)
		}
	}
	exec(`INSERT INTO document_revisions SELECT $1,$2,$2,2,'','active instructions',encode(sha256(convert_to('active instructions','UTF8')),'hex'),id,'updated note',now() FROM actors WHERE workspace_id=$1 AND role='owner'`, w, p)
	exec("UPDATE documents SET published=2 WHERE workspace_id=$1 AND project_id=$2 AND id=$2", w, p)
	peer := send("context", reader, remote.Request{Ticket: ticket}, 200)
	if peer.Assigned || peer.Execution != nil {
		t.Fatal("peer execution exposed")
	}
	req.Execution = *started.Execution
	req.Version = started.Version
	req.Key = uuid.New()
	req.Summary = "verified"
	req.Workspace = nil
	send("report", token, req, 200)
	req.Key = uuid.New()
	send("complete", reader, req, 403)
	send("complete", token, req, 400)
	req.Key = uuid.New()
	req.Evidence = map[string]string{"AC-1": "verified in disposable schema"}
	wrong := req
	wrong.Execution = uuid.New()
	wrong.Key = uuid.New()
	send("complete", token, wrong, 409)
	for range 2 {
		if send("complete", token, req, 200).State != "done" {
			t.Fatal("completion")
		}
	}
	// Hold the original read transaction while a separate connection commits
	// a parent edit or changes a finished child's version without changing state.
	for _, changed := range []uuid.UUID{groups[0], ticket, uuid.Nil} {
		tx, err := h.store.Pool.Begin(ctx)
		must(err)
		q := db.New(tx)
		target := db.RemoteContextParams{WorkspaceID: w, ProjectID: p, ID: groups[0]}
		before, err := q.LiveContext(ctx, target)
		must(err)
		if changed == uuid.Nil {
			// Add a resolved child. Ordinary eligibility still passes, but
			// this result was absent from the caller's reviewed snapshot.
			child := uuid.New()
			raw, _ := json.Marshal(map[string]any{"id": child, "project_id": p, "state": "cancelled", "type": "general"})
			exec(`INSERT INTO workspace_evidence VALUES($1,'tickets',399,$2,$3::text::json,encode(sha256(convert_to($3,'UTF8')),'hex'))`, w, child.String(), string(raw))
			exec("INSERT INTO ticket_work(workspace_id,project_id,id,state) VALUES($1,$2,$3,'cancelled')", w, p, child)
			exec("INSERT INTO board_parent_edges VALUES($1,$2,$3,$4)", w, p, child, groups[0])
		} else {
			exec("UPDATE ticket_work SET row_version=row_version+1 WHERE id=$1", changed)
		}
		err = q.CloseGroups(ctx, target, before, uuid.New(), "stale", nil, nil)
		must(tx.Rollback(ctx))
		if err != pgx.ErrNoRows {
			t.Fatalf("stale group closure: %v", err)
		}
	}
	for _, parent := range groups {
		c := send("context", token, remote.Request{Ticket: parent}, 200)
		if c.State == "done" {
			t.Fatal("child completion automatically closed parent")
		}
		closed := send("complete", token, remote.Request{Ticket: parent, Version: c.Version, Snapshot: *c.Snapshot, Key: uuid.New(), Summary: "AI verified child results"}, 200)
		var stored int64
		must(h.store.Pool.QueryRow(ctx, "SELECT row_version FROM ticket_work WHERE id=$1", parent).Scan(&stored))
		if closed.Version != stored || stored != c.Version+1 {
			t.Fatal("closure receipt version mismatch")
		}
	}
	var reviewer uuid.UUID
	must(h.store.Pool.QueryRow(ctx, "SELECT id FROM actors WHERE workspace_id=$1 AND role='owner'", h.store.Workspace).Scan(&reviewer))
	testMove := func(target uuid.UUID, defect bool) {
		t.Helper()
		tx, err := h.store.Pool.Begin(ctx)
		must(err)
		defer tx.Rollback(ctx)
		place := &db.Placement{Lane: "in_progress", SourceLane: "todo"}
		e := db.BoardEdit{ID: target, Project: p, Request: uuid.New(), Placement: place}
		must(tx.QueryRow(ctx, "SELECT row_version FROM ticket_work WHERE id=$1", target).Scan(&e.Version))
		must(tx.QueryRow(ctx, db.BoardView+`SELECT ARRAY(SELECT w.id FROM ticket_work w
 LEFT JOIN edits ed ON ed.ticket_id=w.id
 LEFT JOIN workspace_evidence r ON r.workspace_id=w.workspace_id AND r.collection='tickets' AND r.source_id=w.id::text
 LEFT JOIN owner_captures c ON (c.workspace_id,c.project_id,c.id)=(w.workspace_id,w.project_id,w.id)`+db.PositionJoin+`
 WHERE w.workspace_id=$1 AND w.project_id=$2 AND `+db.BoardLane+`='in_progress' ORDER BY `+db.PositionOrder+`)`, h.store.Workspace, p).Scan(&place.Expected))
		move := func() error {
			_, _, err := db.New(tx).ArrangeOwnerCard(ctx, h.store.Workspace, reviewer, e)
			return err
		}
		if !defect {
			must(move())
			return
		}
		conflict, ok := move().(*db.MoveWarning)
		if !ok || !strings.Contains(strings.Join(conflict.Warnings, ","), ":defect:") {
			t.Fatal("missing defect warning", conflict)
		}
		place.ConfirmedWarnings = []string{"obsolete"}
		if move() == nil {
			t.Fatal("stale confirmation allowed")
		}
		place.ConfirmedWarnings = conflict.Warnings
		must(move())
		var note string
		must(tx.QueryRow(ctx, "SELECT note FROM owner_board_moves WHERE ticket_id=$1 AND version=$2", target, e.Version+1).Scan(&note))
		if !strings.Contains(note, ":defect:") {
			t.Fatal("missing override audit")
		}
	}
	t.Run("group dependency", func(t *testing.T) {
		parent := groups[2]
		id := uuid.New()
		body, err := json.Marshal(db.BoardEdit{Title: "Depends on group", Description: "check", Tags: []string{}, Plan: &db.BoardPlan{Type: "general", Prepared: true, Criteria: []string{"ok"}, Dependencies: []uuid.UUID{parent}}})
		must(err)
		send("manage", token, remote.Request{Kind: "task", Object: id, Key: uuid.New(), Task: body}, 200)
		defer exec("DELETE FROM owner_captures WHERE id=$1", id)
		check := func(ready bool) remote.Response {
			t.Helper()
			r := send("context", token, remote.Request{Ticket: id}, 200)
			var data struct {
				Ready        bool
				Dependencies []map[string]any
			}
			must(json.Unmarshal(r.Context, &data))
			if data.Ready != ready || len(data.Dependencies) != 1 {
				t.Fatal("group readiness", data)
			}
			var expected any
			if ready {
				var decision string
				must(h.store.Pool.QueryRow(ctx, "SELECT id::text FROM group_decisions WHERE ticket_id=$1 ORDER BY version DESC LIMIT 1", parent).Scan(&decision))
				expected = decision
			}
			if data.Dependencies[0]["completion_id"] != expected {
				t.Fatal("wrong decision", data)
			}
			return r
		}
		for i, k := range []string{"defect", "verified"} {
			must(pgx.BeginFunc(ctx, h.store.Pool, func(tx pgx.Tx) error {
				return reviewResult(ctx, tx, h.store.Workspace, reviewer, panelCommand{ID: parent, Project: p, Key: uuid.NewString(), Kind: k, Note: "group " + k, Version: int64(i)})
			}))
			check(k == "verified")
			testMove(id, k == "defect")
		}
		// Consecutive moves of a completed group retain its dependency proof.
		dest := uuid.New()
		defer exec("DELETE FROM owner_captures WHERE id=$1", dest)
		send("manage", token, remote.Request{Kind: "task", Object: dest, Key: uuid.New(), Task: json.RawMessage(`{"Title":"Destination","Tags":[]}`)}, 200)
		for _, target := range []*uuid.UUID{&dest, nil} {
			current := send("context", token, remote.Request{Ticket: parent}, 200)
			raw, _ := json.Marshal(map[string]any{"Move": true, "Parent": target})
			send("manage", token, remote.Request{Kind: "task", Object: parent, Version: current.Version, Key: uuid.New(), Task: raw}, 200)
			check(true)
		}
		old := check(true)
		forged, err := json.Marshal(db.BoardEdit{Title: "No self approval", Tags: []string{}, Parent: &parent, Move: true, Reopen: map[uuid.UUID]int64{parent: send("context", token, remote.Request{Ticket: parent}, 200).Version}})
		must(err)
		child := uuid.New()
		request := remote.Request{Kind: "task", Object: child, Key: uuid.New(), Task: forged}
		var preview db.ReopenRequired
		must(json.Unmarshal(send("manage", token, request, 409).Context, &preview))
		if preview.Preview == "" || len(preview.Ancestors) != 1 {
			t.Fatal("missing preview")
		}
		request.Source = preview.Preview
		send("manage", token, request, 400)
		request.Summary = "用户确认新增并重开所列父任务"
		changed := request
		changed.Object = uuid.New()
		send("manage", token, changed, 409)
		send("manage", reader, request, 403)
		result := send("manage", token, request, 200)
		send("manage", token, request, 200)
		history := send("history", reader, remote.Request{Object: child}, 200)
		if bytes.Count(history.Context, []byte(request.Summary)) != 1 {
			t.Fatal("missing or duplicate confirmation")
		}
		defer exec("DELETE FROM owner_captures WHERE id=$1", child)
		send("manage", token, remote.Request{Kind: "task", Object: child, Key: uuid.New(), Version: result.Version, Task: json.RawMessage(`{"Title":"No self approval","Tags":[],"State":"cancelled"}`)}, 200)
		check(false)
		c := send("context", token, remote.Request{Ticket: parent}, 200)
		send("complete", token, remote.Request{Ticket: parent, Version: c.Version, Snapshot: *c.Snapshot, Key: uuid.New(), Summary: "renewed decision"}, 200)
		now := check(true)
		if *now.Snapshot == *old.Snapshot {
			t.Fatal("stale snapshot")
		}
		send("claim", token, remote.Request{Ticket: id, Version: old.Version, Snapshot: *old.Snapshot, Key: uuid.New()}, 409)
		claimed := send("claim", token, remote.Request{Ticket: id, Version: now.Version, Snapshot: *now.Snapshot, Key: uuid.New()}, 200)
		// Omitted dependency arrays must survive a plan update after claim.
		change := remote.Request{Kind: "task", Object: id, Key: uuid.New(), Version: claimed.Version, Task: json.RawMessage(`{"Title":"Claimed revision","Tags":[],"Description":"Corrected","Plan":{"Type":"general","Prepared":true,"Criteria":["ok"]}}`)}
		saved := send("manage", token, change, 200)
		send("manage", token, change, 200)
		change.Key = uuid.New()
		send("manage", token, change, 409)
		updated := check(true)
		if !updated.Assigned || updated.Version != saved.Version || *updated.Snapshot == *now.Snapshot {
			t.Fatal("lost claim or unchanged snapshot")
		}
		audit := send("history", reader, remote.Request{Object: id}, 200)
		var log struct {
			Edits []struct {
				Actor   uuid.UUID
				Session uuid.UUID
				Title   string
				Change  struct {
					From, To int64
					Fields   []string
				}
			} `json:"ticket_edits"`
		}
		must(json.Unmarshal(audit.Context, &log))
		if len(log.Edits) != 2 || log.Edits[0].Actor == uuid.Nil || log.Edits[0].Session == uuid.Nil || log.Edits[0].Change.To != saved.Version || log.Edits[0].Change.From != claimed.Version || len(log.Edits[0].Change.Fields) == 0 {
			t.Fatal("missing or duplicate edit history")
		}
		var snapshots struct {
			Edits []struct{ Snapshot uuid.UUID } `json:"ticket_edits"`
		}
		must(json.Unmarshal(audit.Context, &snapshots))
		revision := send("history", reader, remote.Request{Object: snapshots.Edits[0].Snapshot}, 200)
		for _, value := range []string{"Depends on group", "Claimed revision", "depends_on_ids"} {
			if !bytes.Contains(revision.Context, []byte(value)) {
				t.Fatal("missing before/after record", value)
			}
		}
	})
	for i, k := range []string{"addition", "defect", "verified"} {
		cmd := panelCommand{ID: ticket, Project: p, Key: uuid.NewString(), Kind: k, Note: "AC-1 " + k, Version: int64(i)}
		for range 2 {
			if err := pgx.BeginFunc(ctx, h.store.Pool, func(tx pgx.Tx) error { return reviewResult(ctx, tx, h.store.Workspace, reviewer, cmd) }); err != nil {
				t.Fatal(err)
			}
		}
		check := send("context", token, remote.Request{Ticket: next}, 200)
		var reqs db.Requirements
		if json.Unmarshal(check.Context, &reqs) != nil || reqs.Ready == nil || *reqs.Ready != (k != "defect") {
			t.Fatal("dependency review mismatch", k)
		}
		testMove(next, k == "defect")
	}
	tag, cleanErr := h.store.Pool.Exec(ctx, "DELETE FROM owner_captures WHERE project_id=$1 AND title='AC-1 addition'", p)
	if cleanErr != nil || tag.RowsAffected() != 1 {
		t.Fatal("expected exactly one separate task", cleanErr)
	}
	after := send("context", token, remote.Request{Ticket: next}, 200)
	if *after.Snapshot == *before.Snapshot {
		t.Fatal("stale dependency")
	}
	send("claim", token, remote.Request{Ticket: next, Version: before.Version, Snapshot: *before.Snapshot, Key: uuid.New()}, 409)
	claim := send("claim", token, remote.Request{Ticket: next, Version: after.Version, Snapshot: *after.Snapshot, Key: uuid.New()}, 200)
	start := send("start", token, remote.Request{Ticket: next, Version: claim.Version, Snapshot: *after.Snapshot, Key: uuid.New(), Workspace: json.RawMessage(`{"test":true}`)}, 200)
	send("report", token, remote.Request{Ticket: next, Version: start.Version, Snapshot: *after.Snapshot, Key: uuid.New(), Execution: *start.Execution, Summary: "partial checks", Evidence: map[string]string{"AC-1": "1", "AC-2": "2", "AC-3": "3"}}, 200)
	scopeRead := func(closed bool) {
		t.Helper()
		rr := httptest.NewRecorder()
		h.board(rr, httptest.NewRequest("GET", boardPath+"/"+p.String()+"/"+next.String(), nil), reviewer)
		var rows []struct {
			Scope struct {
				Closed bool
				Items  []struct{ Evidence *string }
			}
		}
		if rr.Code != 200 || json.Unmarshal(rr.Body.Bytes(), &rows) != nil || len(rows) != 1 || rows[0].Scope.Closed != closed || len(rows[0].Scope.Items) != 5 {
			t.Fatal("scope readback", rr.Code)
		}
		passed := 0
		for _, ac := range rows[0].Scope.Items {
			if ac.Evidence != nil {
				passed++
			}
		}
		if passed != 3 {
			t.Fatal("scope count", passed)
		}
	}
	scopeRead(false)
	must(pgx.BeginFunc(ctx, h.store.Pool, func(tx pgx.Tx) error { return db.StopAsIs(ctx, tx, w, p, next, reviewer, start.Version, "") }))
	scopeRead(true)
	stopped := send("context", token, remote.Request{Ticket: next}, 200)
	send("manage", token, remote.Request{Kind: "task", Object: next, Version: stopped.Version, Key: uuid.New(), Task: json.RawMessage(`{"Title":"Historical edit","Description":"Preserve closure evidence","Tags":[]}`)}, 200)
	scopeRead(true)
	testRecords(t, h, reviewer, p, ticket)
	testContinuation(t, ctx, h, reviewer, p, send, owner)
	testCodeTicket(t, ctx, h, reviewer, p, send, token, owner)
	t.Run("large publication", func(t *testing.T) {
		id, doc := uuid.New(), uuid.New()
		sid, _ := registerBoundSession(t, ctx, db.New(h.store.Pool), w, p, "native", "test")
		gid, publisher, err := grants.Issue(ctx, owner, db.GrantRequest{Session: sid, Project: p, Scopes: []authority.Scope{authority.Read, authority.SpecPublish}, Expires: time.Now().Add(time.Hour)})
		must(err)
		defer func() { must(grants.RevokeGrant(ctx, owner, gid)) }()
		defer exec("DELETE FROM owner_captures WHERE id=$1", id)
		publish := func(body string, v int64) int64 {
			draft := send("manage", token, remote.Request{Kind: "spec", Title: "Long", Summary: body, Version: v, Key: uuid.New(), Object: doc}, 200)
			return send("manage", publisher, remote.Request{Kind: "publish_spec", Summary: "new", Object: doc, Key: uuid.New(), Version: draft.Version}, 200).Version
		}
		original := string(bytes.Repeat([]byte("中文"), 102400))
		version := publish(original, 0)
		parent := uuid.New()
		defer exec("DELETE FROM owner_captures WHERE id=$1", parent)
		group, err := json.Marshal(db.BoardEdit{Title: "Parent", Tags: []string{}, Plan: &db.BoardPlan{Type: "general", Specs: []uuid.UUID{doc}}})
		must(err)
		send("manage", token, remote.Request{Kind: "task", Object: parent, Key: uuid.New(), Task: group}, 200)
		task, err := json.Marshal(db.BoardEdit{Title: "Large", Move: true, Parent: &parent, Description: "check", Tags: []string{}, Plan: &db.BoardPlan{Type: "general", Prepared: true, Criteria: []string{"ok"}}})
		must(err)
		send("manage", token, remote.Request{Kind: "task", Object: id, Key: uuid.New(), Task: task}, 200)
		current := send("context", reader, remote.Request{Ticket: id}, 200)
		if !bytes.Contains(current.Context, []byte("body_bytes")) || len(current.Context) > 524288 {
			t.Fatal("not compacted")
		}
		take := send("claim", token, remote.Request{Ticket: id, Version: current.Version, Snapshot: *current.Snapshot, Key: uuid.New()}, 200)
		send("start", token, remote.Request{Ticket: id, Version: take.Version, Snapshot: *current.Snapshot, Key: uuid.New(), Workspace: json.RawMessage(`{"test":true}`)}, 200)
		req := remote.Request{Ticket: id, Kind: "publication", Snapshot: *current.Snapshot, Object: doc}
		bad := req
		var impacts int
		must(h.store.Pool.QueryRow(ctx, "SELECT count(*) FROM ("+documentImpact+") x", w, p, doc, false, true, original).Scan(&impacts))
		if impacts != 0 {
			t.Fatal("unchanged reference counted as changed")
		}
		bad.Ticket = next
		send("context", reader, bad, 404)
		var got bytes.Buffer
		for {
			var page struct {
				Body string
				Next *int
			}
			must(json.Unmarshal(send("context", reader, req, 200).Context, &page))
			got.WriteString(page.Body)
			if req.Offset == 0 {
				publish("changed", version)
			}
			if page.Next == nil {
				break
			}
			if *page.Next <= req.Offset {
				t.Fatal("offset")
			}
			req.Offset = *page.Next
		}
		if got.String() != original {
			t.Fatal("mixed publication")
		}
		changed := send("context", reader, remote.Request{Ticket: id}, 200)
		if *changed.Snapshot == req.Snapshot || !bytes.Contains(changed.Context, []byte("changed")) {
			t.Fatal("stale")
		}
		dest := uuid.New()
		defer exec("DELETE FROM owner_captures WHERE id=$1", dest)
		send("manage", token, remote.Request{Kind: "task", Object: dest, Key: uuid.New(), Task: json.RawMessage(`{"Title":"New ancestor","Tags":[]}`)}, 200)
		for _, moving := range []uuid.UUID{parent, id} {
			before := send("context", token, remote.Request{Ticket: id}, 200)
			source := send("context", token, remote.Request{Ticket: moving}, 200)
			raw, _ := json.Marshal(map[string]any{"Move": true, "Parent": dest})
			send("manage", token, remote.Request{Kind: "task", Object: moving, Version: source.Version, Key: uuid.New(), Task: raw}, 200)
			after := send("context", token, remote.Request{Ticket: id}, 200)
			if after.State != "in_progress" || !after.ContextChanged || !after.Assigned || after.Execution == nil || *after.Execution != *before.Execution || *after.Snapshot == *before.Snapshot || !bytes.Contains(after.Context, []byte(dest.String())) || !bytes.Contains(after.Context, []byte("Large")) {
				t.Fatal("lost execution, content or lineage")
			}
		}

	})
	var passed, total int
	must(h.store.Pool.QueryRow(ctx, `SELECT count(ac->>'evidence'),count(*) FROM owner_stops st CROSS JOIN LATERAL jsonb_array_elements(criteria) ac WHERE st.ticket_id=$1`, next).Scan(&passed, &total))
	if passed != 3 || total != 5 {
		t.Fatal(passed, total)
	}
}
