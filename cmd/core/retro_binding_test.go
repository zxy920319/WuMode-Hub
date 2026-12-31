package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

func TestRetroBindingPostgres(t *testing.T) {
	pool := migratedTestPool(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	q := db.New(pool)
	ws, p, other, owner, ticket, foreign, second := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	must(q.CreateWorkspace(ctx, ws))
	_, err := q.CreateActor(ctx, db.CreateActorParams{WorkspaceID: ws, ID: owner, Role: "owner"})
	must(err)
	for id, key := range map[uuid.UUID]string{p: "ONE", other: "TWO"} {
		_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: ws, ID: id, ProjectKey: key, Name: key, DefaultTicketType: "code"})
		must(err)
	}
	_, err = pool.Exec(ctx, "INSERT INTO ticket_work(workspace_id,project_id,id) VALUES ($1,$2,$3),($1,$4,$5),($1,$2,$6)", ws, p, ticket, other, foreign, second)
	must(err)
	s := ownerServer{store: db.Owners{Pool: pool, Workspace: ws}, app: &installedCalendar{project: p}}
	t.Run("project timeline isolates events", func(t *testing.T) {
		id := uuid.New()
		tx, err := pool.Begin(ctx)
		must(err)
		defer tx.Rollback(ctx)
		_, err = tx.Exec(ctx, "INSERT INTO ticket_work(workspace_id,project_id,id) VALUES ($1,$2,$3)", ws, p, id)
		must(err)
		_, err = tx.Exec(ctx, "INSERT INTO owner_captures(workspace_id,project_id,id,owner_id,title) VALUES ($1,$2,$3,$4,'Captured')", ws, p, id, owner)
		must(err)
		must(tx.Commit(ctx))
		_, err = pool.Exec(ctx, `WITH moved AS (UPDATE ticket_work SET state='in_progress',row_version=row_version+1
 WHERE workspace_id=$1 AND project_id=$2 AND id=$3 RETURNING row_version)
 INSERT INTO owner_board_moves(workspace_id,project_id,ticket_id,version,actor_id,previous_state,state,note)
 SELECT $1,$2,$3,row_version,$4,'todo','in_progress','private-needle' FROM moved`, ws, p, id, owner)
		must(err)
		rec := httptest.NewRecorder()
		s.workspacePanel(rec, httptest.NewRequest("GET", boardPath+"/workspace/timeline/"+p.String(), nil), owner)
		if rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte(ticket.String())) || bytes.Contains(rec.Body.Bytes(), []byte(foreign.String())) {
			t.Fatalf("timeline %d %s", rec.Code, rec.Body.String())
		}
		var rows []struct {
			Action, Ticket string
			Batch          int
		}
		must(json.Unmarshal(rec.Body.Bytes(), &rows))
		byAction := map[string]int{}
		for _, row := range rows {
			if row.Ticket == id.String() {
				byAction[row.Action] = row.Batch
			}
		}
		if len(byAction) != 4 || byAction["ticket.capture"] != byAction["ticket.registered"] ||
			byAction["ticket.changed"] != byAction["ticket.move"] || byAction["ticket.move"] == byAction["ticket.capture"] ||
			bytes.Contains(rec.Body.Bytes(), []byte("private-needle")) {
			t.Fatal(byAction)
		}
	})
	save := func(c panelCommand) int {
		data, _ := json.Marshal(c)
		req := httptest.NewRequest("POST", boardPath+"/workspace", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.workspacePanel(rec, req, owner)
		return rec.Code
	}
	c := panelCommand{Action: "retro", Kind: "retro", Project: p, ID: uuid.New(), Title: "review", Body: "first"}
	expect := func(code int) {
		t.Helper()
		if got := save(c); got != code {
			t.Fatalf("got %d want %d", got, code)
		}
	}
	expect(204)
	c.Version = 1
	c.TicketID = foreign
	expect(409)
	c.TicketID = ticket
	exec := func(query string, args ...any) { t.Helper(); _, err := pool.Exec(ctx, query, args...); must(err) }
	agent, device, profile, session, snapshot := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	_, err = q.CreateActor(ctx, db.CreateActorParams{WorkspaceID: ws, ID: agent, Role: "agent"})
	must(err)
	exec("INSERT INTO execution_devices(workspace_id,id,label,public_id) VALUES($1,$2,'test',gen_random_uuid())", ws, device)
	exec("INSERT INTO agent_instances(workspace_id,device_id,id,actor_id,provider,profile_label) VALUES($1,$2,$3,$4,'test','test')", ws, device, profile, agent)
	binding := uuid.New()
	exec("INSERT INTO workspace_bindings(workspace_id,project_id,device_id,id,local_path,branch,worktree) VALUES($1,$2,$3,$4,'/test','main',true)", ws, p, device, binding)
	exec("INSERT INTO collaboration_sessions(workspace_id,project_id,id,actor_id,device_id,profile_id,native_id,binding_id) VALUES($1,$2,$3,$4,$5,$6,'review',$7)", ws, p, session, agent, device, profile, binding)
	exec("INSERT INTO context_snapshots(workspace_id,project_id,ticket_id,id,canonical_json,digest) VALUES ($1,$2,$3,$4,$5,encode(sha256(convert_to($5,'UTF8')),'hex'))", ws, p, ticket, snapshot, `{"ticket":{"id":"`+ticket.String()+`"}}`)
	run := func(pr int) {
		id := uuid.New()
		exec("INSERT INTO executions(workspace_id,project_id,id,ticket_id,session_id,assignment_epoch,snapshot_id,workspace_report,state,started_at,ended_at) VALUES($1,$2,$3,$4,$5,1,$6,'{}','completed',now(),now())", ws, p, id, ticket, session, snapshot)
		exec("INSERT INTO execution_results(workspace_id,project_id,id,execution_id,payload) VALUES($1,$2,gen_random_uuid(),$3,json_build_object('git',json_build_object('Merges',json_build_array(json_build_object('pr',$4::int)))))", ws, p, id, pr)
	}
	run(217)
	c.RetroKind = "comparison"
	expect(204)
	expect(409)
	c.Version = 2
	c.TicketID = second
	expect(409)
	c.TicketID = uuid.Nil
	expect(409)
	c.TicketID = ticket
	c.RetroKind = ""
	expect(409)
	c.RetroKind = "comparison"
	run(231)
	c.Body = "revised"
	expect(204)
	c.ID = uuid.New()
	c.Version = 0
	c.TicketID = ticket
	expect(409)
	codes := make(chan int, 2)
	for range 2 {
		c.ID = uuid.New()
		c.TicketID = second
		go func(input panelCommand) { codes <- save(input) }(c)
	}
	a, b := <-codes, <-codes
	if !(a == 204 && b == 409 || a == 409 && b == 204) {
		t.Fatal(a, b)
	}
	rec := httptest.NewRecorder()
	s.workspacePanel(rec, httptest.NewRequest("GET", boardPath+"/workspace/activity/"+p.String(), nil), owner)
	var data struct {
		Reports []struct {
			Ticket     string `json:"ticket_id"`
			Revision   int
			Kind, Body string
			Runs       []struct{ Merges []struct{ PR int } }
		}
	}
	must(json.Unmarshal(rec.Body.Bytes(), &data))
	if len(data.Reports) != 4 {
		t.Fatal(data)
	}
	for _, r := range data.Reports {
		if r.Revision >= 2 && (len(r.Runs) != r.Revision-1 || len(r.Runs[0].Merges) != 1 || r.Runs[0].Merges[0].PR != 217 || (r.Revision == 3 && (len(r.Runs[1].Merges) != 1 || r.Runs[1].Merges[0].PR != 231))) {
			t.Fatal(r)
		}
		if r.Revision == 3 && (r.Ticket != ticket.String() || r.Kind != "comparison" || r.Body != "revised") {
			t.Fatal(r)
		}
		if r.Revision == 1 && r.Ticket == ticket.String() {
			t.Fatal("history changed")
		}
	}
	for _, suffix := range []string{"", "/" + p.String(), "/" + other.String()} {
		rec := httptest.NewRecorder()
		s.workspacePanel(rec, httptest.NewRequest("GET", boardPath+"/workspace/retrospectives"+suffix, nil), owner)
		var rows []struct {
			Project  uuid.UUID
			Ticket   string
			Revision int
		}
		must(json.Unmarshal(rec.Body.Bytes(), &rows))
		if suffix == "/"+other.String() {
			if len(rows) != 0 {
				t.Fatal(rows)
			}
			continue
		}
		if len(rows) != 4 {
			t.Fatal(rows)
		}
		for _, r := range rows {
			if r.Project != p || r.Revision == 3 && r.Ticket != ticket.String() {
				t.Fatal(r)
			}
		}
	}
}
