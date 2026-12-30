package main

import (
	"bytes"
	"encoding/json"
	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/compat"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHomeBoardPostgres(t *testing.T) {
	pool := migratedTestPool(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	q := db.New(pool)
	ws, p, owner := uuid.New(), uuid.New(), uuid.New()
	must(q.CreateWorkspace(ctx, ws))
	_, err := q.CreateActor(ctx, db.CreateActorParams{WorkspaceID: ws, ID: owner, Role: "owner"})
	must(err)
	_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: ws, ID: p, ProjectKey: "TEST", Name: "Hub", DefaultTicketType: "code"})
	must(err)
	s := ownerServer{store: db.Owners{Pool: pool, Workspace: ws}, app: &installedCalendar{project: p}}
	read := func(path string) []byte {
		t.Helper()
		rec := httptest.NewRecorder()
		s.board(rec, httptest.NewRequest("GET", boardPath+path, nil), owner)
		if rec.Code != 200 {
			t.Fatal(rec.Code, path)
		}
		return rec.Body.Bytes()
	}
	type summary struct {
		ID    uuid.UUID
		Cards []struct {
			ID                uuid.UUID
			State, Title, Due string
			Approval          bool
		}
	}
	var projects []summary
	done, blocked := uuid.New(), uuid.New()
	_, err = pool.Exec(ctx, `INSERT INTO ticket_work(workspace_id,project_id,id,state,due_date)
 VALUES($1,$2,$3,'done',null),($1,$2,$4,'blocked',null),($1,$2,gen_random_uuid(),'cancelled',date '2026-01-01'),($1,$2,gen_random_uuid(),'todo',date '2026-01-02')`, ws, p, done, blocked)
	must(err)
	find := func(query string) []byte {
		data, _ := json.Marshal(map[string]string{"query": query})
		req := httptest.NewRequest("POST", boardPath+"/find", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.board(rec, req, owner)
		if rec.Code != 200 {
			t.Fatal(rec.Code)
		}
		return rec.Body.Bytes()
	}
	var key string
	must(pool.QueryRow(ctx, "SELECT ticket_key FROM ticket_numbers WHERE workspace_id=$1 AND ticket_id=$2", ws, blocked).Scan(&key))
	if raw := string(find(strings.Replace(strings.ToLower(key), "-00", "-", 1))); !strings.Contains(raw, blocked.String()) || !strings.Contains(raw, p.String()) || !strings.Contains(raw, "blocked") {
		t.Fatal(raw)
	}
	if raw := string(find("hub")); !strings.Contains(raw, p.String()) || !strings.Contains(raw, "project") {
		t.Fatal(raw)
	}
	if raw := string(find("TEST-9999")); raw != "[]" {
		t.Fatal(raw)
	}
	path := "/home/2026-01-01"
	must(json.Unmarshal(read(path), &projects))
	if len(projects) != 1 || len(projects[0].Cards) != 1 || projects[0].Cards[0].ID != blocked {
		t.Fatal(projects)
	}
	must(json.Unmarshal(read("/home/2026-01-02/"+done.String()), &projects))
	if len(projects[0].Cards) != 3 {
		t.Fatal(projects)
	}
	// A pending release can require action even after the underlying ticket closed.
	event := func(revision int, action string) {
		_, err := pool.Exec(ctx, `INSERT INTO fulfillment_events(workspace_id,project_id,revision,actor_id,recorded_at,change)
 VALUES($1,$2,$3,$4,now(),jsonb_build_object('Action',$5::text,'Release','batch','Tickets',jsonb_build_array($6::uuid)))`, ws, p, revision, owner, action, done)
		must(err)
	}
	checkPending := func(approval bool) {
		t.Helper()
		var raw json.RawMessage
		must(pool.QueryRow(ctx, pendingSQL, ws, "2026-01-01", []uuid.UUID{}, p).Scan(&raw))
		var list []struct {
			ID   uuid.UUID
			Kind int
		}
		must(json.Unmarshal(raw, &list))
		if approval {
			if len(list) != 2 || list[0].ID != done || list[0].Kind != 3 {
				t.Fatal(string(raw))
			}
			list = list[1:]
		}
		if len(list) != 1 || list[0].ID != blocked || list[0].Kind != 1 {
			t.Fatal(string(raw))
		}
	}
	checkPending(false)
	event(1, "request")
	checkPending(true)
	must(json.Unmarshal(read(path), &projects))
	if len(projects[0].Cards) != 2 || !(projects[0].Cards[0].Approval || projects[0].Cards[1].Approval) {
		t.Fatal(projects)
	}
	event(2, "decision")
	checkPending(false)
	must(json.Unmarshal(read(path), &projects))
	if len(projects[0].Cards) != 1 || projects[0].Cards[0].Approval {
		t.Fatal(projects)
	}
	_, err = pool.Exec(ctx, "UPDATE projects SET archived=true WHERE workspace_id=$1 AND id=$2", ws, p)
	must(err)
	must(json.Unmarshal(read(path+"/"+done.String()), &projects))
	if len(projects) != 0 {
		t.Fatal("archived project leaked")
	}
	if compat.Getenv("WUMODE_TEST_HOME_SCALE") != "1" {
		return
	}
	for _, count := range []int{1, 10, 100} {
		for _, n := range []int{1000, 10000} {
			w := uuid.New()
			must(q.CreateWorkspace(ctx, w))
			s.store.Workspace = w
			_, err = pool.Exec(ctx, `INSERT INTO projects(workspace_id,id,project_key,name,default_ticket_type)
 SELECT $1,gen_random_uuid(),'HOME'||i,'Home '||i,'general' FROM generate_series(1,$2::int)i`, w, count)
			must(err)
			_, err = pool.Exec(ctx, `WITH tickets AS (
 INSERT INTO ticket_work(workspace_id,project_id,id,state)
 SELECT $1,p.id,gen_random_uuid(),CASE WHEN i%10=0 THEN 'in_progress' ELSE 'done' END
 FROM projects p CROSS JOIN generate_series(1,$2::int)i WHERE p.workspace_id=$1 RETURNING id)
 SELECT count(*) FROM tickets`, w, n/count)
			must(err)
			start := time.Now()
			payload := read(path)
			elapsed := time.Since(start)
			must(json.Unmarshal(payload, &projects))
			if len(projects) != count {
				t.Fatal("project count")
			}
			old := len(read(""))
			for _, pr := range projects {
				if len(pr.Cards) != n/count/10 {
					t.Fatal("active count")
				}
				old += len(read("/" + pr.ID.String()))
			}
			t.Logf("HOME_SCALE projects=%d cards=%d bytes=%d->%d summary=%s", count, n, old, len(payload), elapsed)
		}
	}
}
