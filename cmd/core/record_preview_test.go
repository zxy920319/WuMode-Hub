package main

import (
	"bytes"
	"encoding/json"
	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"net/http/httptest"
	"testing"
)

func TestRecordPreviewPostgres(t *testing.T) {
	ctx := t.Context()
	w, p, id, i := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	pool := migratedTestPool(t)
	s := ownerServer{store: db.Owners{Pool: pool, Workspace: w}}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.store.Bootstrap(ctx, uuid.NewString()))
	_, err := db.New(pool).CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: "TEST", Name: "Hub", DefaultTicketType: "code"})
	must(err)
	owner := workCaller{owner: true, actor: w}
	_, err = pool.Exec(ctx, `INSERT INTO personal_memory_versions(workspace_id,id,revision,request_id,category,title,body,disabled)
 SELECT $1::uuid,$2::uuid,1,gen_random_uuid(),'note','First','Secret',false
 UNION ALL SELECT $1,$3::uuid,1,gen_random_uuid(),'note','Hidden','Secret',false
 UNION ALL SELECT $1,$3,2,gen_random_uuid(),'note','Hidden','Secret',true`, w, id, uuid.New())
	must(err)
	cmd := memoryCommand{personalRequest: personalRequest{Action: "note_titles", Query: "secret"}}
	raw, err := s.runMemory(ctx, cmd, owner)
	must(err)
	if !bytes.Contains(raw, []byte("First")) || bytes.Contains(raw, []byte("Secret")) || bytes.Contains(raw, []byte("Hidden")) {
		t.Fatal(string(raw))
	}
	if _, err = s.runMemory(ctx, cmd, workCaller{actor: uuid.New()}); err == nil {
		t.Fatal("notebook exposed")
	}
	cmd.Action = "open_note"
	cmd.ID = id
	cmd.Query = ""
	raw, err = s.runMemory(ctx, cmd, owner)
	must(err)
	if !bytes.Contains(raw, []byte("Secret")) {
		t.Fatal(string(raw))
	}
	_, err = pool.Exec(ctx, `INSERT INTO ideas(workspace_id,id,version,data,updated_at) VALUES($1,$2,1,'{"title":"Local","status":"Inbox"}',now()-interval '1 day'),($1,gen_random_uuid(),1,'{"title":"Newest","status":"Inbox"}',now())`, w, i)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO idea_links(workspace_id,src,kind,target,project_id,label,address,since_version) VALUES($1,$2,'project',$3,$3,'','',1)`, w, i, p)
	must(err)
	for project, want := range map[uuid.UUID]string{p: "Local", uuid.Nil: "Newest", uuid.New(): ""} {
		data, _ := json.Marshal(map[string]any{"kind": "idea_recent", "project_id": p, "task": map[string]any{"project": project}})
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", boardPath+"/ideas", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		s.ownerIdeas(rec, req, w)
		var rows []struct{ Title string }
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &rows) != nil || want == "" && len(rows) != 0 || want != "" && (len(rows) != 1 || rows[0].Title != want) {
			t.Fatal(rec.Code, rec.Body.String(), want)
		}
	}
}
