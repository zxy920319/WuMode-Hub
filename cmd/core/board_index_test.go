package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBoardIndexPostgres(t *testing.T) {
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
	path := "/" + p.String()
	overviewSize := func() int {
		t.Helper()
		o, err := s.overview(ctx, p)
		must(err)
		raw, err := json.Marshal(o)
		must(err)
		return len(raw)
	}
	emptySize := overviewSize()
	for _, n := range []int{10, 100} {
		_, err = pool.Exec(ctx, `INSERT INTO ticket_work(workspace_id,project_id,id,state)
 SELECT $1,$2,gen_random_uuid(),CASE WHEN i%10=0 THEN 'todo' ELSE 'done' END FROM generate_series(1,$3::int)i`, ws, p, n)
		must(err)
		_, err = pool.Exec(ctx, `INSERT INTO owner_captures(workspace_id,project_id,id,owner_id,title)
 SELECT $1,$2,id,$3,'Example '||id::text FROM ticket_work WHERE project_id=$2 ON CONFLICT DO NOTHING`, ws, p, owner)
		must(err)
		_, err = pool.Exec(ctx, `INSERT INTO owner_board_moves(workspace_id,project_id,ticket_id,version,actor_id,previous_state,state,note,at)
SELECT $1,$2,id,1,$3,'todo','done','',now()+row_number() OVER (ORDER BY id)*interval '1 minute'
 FROM ticket_work WHERE project_id=$2 AND state='done' ON CONFLICT DO NOTHING`, ws, p, owner)
		must(err)
		// A revision counter can gain digits, but the result must not grow per ticket.
		if size := overviewSize(); size > emptySize+16 {
			t.Fatalf("overview grew from %d to %d bytes after adding %d tickets", emptySize, size, n)
		}
		var entries []boardEntry
		for _, suffix := range []string{"", "?index=1"} {
			read(path + suffix)
			start := time.Now()
			var data []byte
			for i := 0; i < 5; i++ {
				data = read(path + suffix)
			}
			t.Logf("added=%d mode=%s bytes=%d mean=%v", n, suffix, len(data), time.Since(start)/5)
			if suffix != "" {
				must(json.Unmarshal(data, &entries))
			}
		}
		if len(entries) < n {
			t.Fatal(len(entries))
		}
		shown := 0
		var oldest time.Time
		for _, e := range entries {
			if e.State != "done" {
				if e.Preview == nil {
					t.Fatal("missing active card")
				}
				continue
			}
			if e.CompletedBy != "Owner" {
				t.Fatal("missing manual completion actor", e.ID, e.CompletedBy)
			}
			if e.CompletedAt == nil {
				t.Fatal("missing completion")
			}
			if e.Preview != nil {
				shown++
				if oldest.IsZero() || e.CompletedAt.Before(oldest) {
					oldest = *e.CompletedAt
				}
			}
		}
		if shown != min(10, len(entries)*9/10) {
			t.Fatal(shown)
		}
		for _, e := range entries {
			if e.Preview == nil && e.CompletedAt.After(oldest) {
				t.Fatal("newer card omitted")
			}
		}
		var ids []uuid.UUID
		must(json.Unmarshal(read(path+"?index=1&q="+strings.ToLower(entries[0].Key)), &ids))
		if len(ids) != 1 || ids[0] != entries[0].ID {
			t.Fatal(ids)
		}
		var previews []cardPreview
		must(json.Unmarshal(read(path+"?index=1&page="+ids[0].String()), &previews))
		if len(previews) != 1 {
			t.Fatal(previews)
		}
	}
	_, err = pool.Exec(ctx, `INSERT INTO legacy_imports VALUES($1,now(),repeat('0',64),'{}')`, ws)
	must(err)
	t.Run("calendar feed", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		conn, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Release()
		if _, err = conn.Exec(ctx, "LISTEN wumode_live"); err != nil {
			t.Fatal(err)
		}
		defer conn.Exec(ctx, "UNLISTEN *")
		// LISTEN is database-wide, even when parallel packages use distinct
		// schemas. Keep a dedicated sender so we can assert the exact sequence
		// (including workspace IDs) for every event from these three writes.
		sender, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer sender.Release()
		updates := db.New(sender)
		var ticket uuid.UUID
		if err = sender.QueryRow(ctx, "SELECT id FROM ticket_work WHERE project_id=$1 AND state='todo' LIMIT 1", p).Scan(&ticket); err != nil {
			t.Fatal(err)
		}
		expect := func(channel, domain string) {
			t.Helper()
			for {
				n, err := conn.Conn().WaitForNotification(ctx)
				if err != nil {
					t.Fatalf("waiting for %s %s: %v", channel, domain, err)
				}
				if n.PID != sender.Conn().PgConn().PID() {
					continue
				}
				if n.Channel != channel || n.Payload != ws.String()+":"+domain {
					t.Fatalf("%v want %s %s", n, channel, domain)
				}
				return
			}
		}
		args := db.SetTicketDueParams{WorkspaceID: ws, ProjectID: p, ID: ticket, RowVersion: 1, DueDate: pgtype.Date{Time: time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC), Valid: true}}
		if _, err = updates.SetTicketDue(ctx, args); err != nil {
			t.Fatal(err)
		}
		expect("wumode_live", "due:"+p.String()+":"+ticket.String()+":2:2026-12-30")
		args.RowVersion++
		args.DueDate = pgtype.Date{}
		if _, err = updates.SetTicketDue(ctx, args); err != nil {
			t.Fatal(err)
		}
		expect("wumode_live", "due:"+p.String()+":"+ticket.String()+":3:")
		if _, err = sender.Exec(ctx, "UPDATE ticket_work SET row_version=row_version+1,due_date=current_date WHERE project_id=$1 AND id=$2", p, ticket); err != nil {
			t.Fatal(err)
		}
		expect("wumode_live", "board")
	})
	var hidden uuid.UUID
	must(pool.QueryRow(ctx, `SELECT ticket_id FROM owner_board_moves WHERE project_id=$1 ORDER BY at LIMIT 1`, p).Scan(&hidden))
	_, err = pool.Exec(ctx, `INSERT INTO workspace_evidence SELECT $1,'tickets',0,$2::uuid::text,x,encode(sha256(convert_to(x::text,'UTF8')),'hex') FROM (SELECT json_build_object('project_id',$3::uuid,'definition',json_build_object('description','Needle 100%')) x) src`, ws, hidden, p)
	must(err)
	var found []uuid.UUID
	must(json.Unmarshal(read(path+"?index=1&q=needle%20100%25"), &found))
	if len(found) != 1 || found[0] != hidden {
		t.Fatal(found)
	}
	must(json.Unmarshal(read("/"+uuid.NewString()+"?index=1&q=needle"), &found))
	if len(found) != 0 {
		t.Fatal("cross-project match")
	}
	rec := httptest.NewRecorder()
	s.board(rec, httptest.NewRequest("GET", boardPath+path+"?index=1&page="+strings.Repeat(hidden.String()+",", 10)+hidden.String(), nil), owner)
	if rec.Code != 400 {
		t.Fatal("oversize page", rec.Code)
	}
	t.Run("only latest authorized snapshot supplies index fields", func(t *testing.T) {
		_, err := pool.Exec(ctx, `INSERT INTO board_parent_edges
 SELECT workspace_id,project_id,$3,id FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id<>$3 LIMIT 1`, ws, p, hidden)
		if err != nil {
			t.Fatal(err)
		}
		_, err = pool.Exec(ctx, `WITH snap AS (
 INSERT INTO context_snapshots(workspace_id,project_id,ticket_id,id,canonical_json,digest)
 SELECT $1,$2,$3,gen_random_uuid(),doc,encode(sha256(convert_to(doc,'UTF8')),'hex')
 FROM (SELECT json_build_object('ticket',json_build_object('id',$3::uuid,'task_version',v,
 'title','Version '||v,'board_parent',NULL,'definition',json_build_object('description',repeat('x',32768))))::text doc
 FROM unnest(ARRAY[10,2,11]) v) src RETURNING id,ticket_id,canonical_json)
 INSERT INTO command_receipts(id,workspace_id,project_id,actor_id,operation,request_key,request_hash,status_code,response,etag)
 SELECT gen_random_uuid(),$1,$2,$4,'POST /app/board/edit/'||ticket_id,gen_random_uuid(),decode(repeat('00',32),'hex'),200,'{}',id::text
 FROM snap WHERE canonical_json::json#>>'{ticket,task_version}' <> '11'`, ws, p, hidden, owner)
		if err != nil {
			t.Fatal(err)
		}
		var entries []boardEntry
		must(json.Unmarshal(read(path+"?index=1"), &entries))
		for _, e := range entries {
			if e.ID == hidden && e.Title == "Version 10" && e.Parent == nil {
				return
			}
		}
		t.Fatal("missing authorized version")
	})
}

func TestBoardIndexOwnerRoute(t *testing.T) {
	server := ownerServer{host: "hub.test", origin: "https://hub.test"}
	path := boardPath + "/" + uuid.NewString()
	for suffix, want := range map[string]bool{"?index=1": true, "?index=1&q=word": true, "?page=" + uuid.NewString() + "&index=1": true, "?index=1&q=x&page=y": false, "?index=1&extra=x": false, "/delivery?index=1": false, "?index=1&index=1": false, "?q=x": false} {
		req := httptest.NewRequest("GET", path+suffix, nil)
		req.Host = server.host
		req.TLS = &tls.ConnectionState{}
		if server.trusted(req) != want {
			t.Errorf("unexpected owner route decision %s", suffix)
		}
		req.Method = "POST"
		if server.trusted(req) {
			t.Error("board query allowed on write")
		}
	}
}
