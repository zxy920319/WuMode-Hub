package main

import (
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/migrations"
	"strings"
	"testing"
)

func testHistoricalDowngrade(t *testing.T) {
	pool := migratedTestPool(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string, args ...any) { t.Helper(); _, err := pool.Exec(ctx, sql, args...); must(err) }
	sql := stdlib.OpenDBFromPool(pool)
	defer sql.Close()
	provider, err := migrations.Provider(sql)
	must(err)
	w, p, id, snap, run := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	store := db.Owners{Pool: pool, Workspace: w}
	must(store.Bootstrap(ctx, uuid.NewString()))
	q := db.New(pool)
	_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: "HIST", Name: "History", DefaultTicketType: "general"})
	must(err)
	sid, _ := registerBoundSession(t, ctx, q, w, p, uuid.NewString(), "history")
	verify := spaceFixture(t, ctx, &ownerServer{store: store}, p)
	must(q.RegisterTicket(ctx, db.RegisterTicketParams{WorkspaceID: w, ProjectID: p, ID: id}))
	exec("INSERT INTO context_snapshots(workspace_id,project_id,ticket_id,id,canonical_json,digest) VALUES($1,$2,$3,$4,$5,encode(sha256(convert_to($5,'UTF8')),'hex'))", w, p, id, snap, `{"ticket":{"id":"`+id.String()+`"}}`)
	exec("INSERT INTO executions(workspace_id,project_id,id,ticket_id,session_id,assignment_epoch,snapshot_id,workspace_report) VALUES($1,$2,$3,$4,$5,1,$6,'{}')", w, p, run, id, sid, snap)
	verify(run)
	exec("INSERT INTO group_decisions(workspace_id,project_id,ticket_id,session_id,summary,evidence,children,version,git) VALUES($1,$2,$3,$4,'delivery','{}','[]',1,'{}')", w, p, id, sid)
	exec("INSERT INTO project_records(workspace_id,project_id,id,version,kind,actor_id,title,body) SELECT $1,$2,$3,1,'note',id,'record','body' FROM actors WHERE workspace_id=$1 AND role='owner'", w, p, uuid.New())
	exec("INSERT INTO run_events(workspace_id,project_id,ticket_id,version,execution_id,session_id,kind,reason,previous_target) VALUES($1,$2,$3,1,$4,$5,'block','fixture','main')", w, p, id, run, sid)
	exec("TRUNCATE ticket_numbers")
	for _, g := range []struct {
		version             int64
		table, guard, clear string
	}{
		{55, "space_charters", "empty_before_downgrade", "TRUNCATE execution_charters,space_charters"},
		{45, "group_decisions", "preserve_group_delivery", "TRUNCATE group_decisions"},
		{31, "project_records", "empty_before_downgrade", "TRUNCATE project_records"},
		{30, "run_events", "empty_events", "TRUNCATE run_events"},
	} {
		if _, err := provider.DownTo(ctx, g.version); err == nil || !strings.Contains(err.Error(), g.guard) || !strings.Contains(err.Error(), g.table) {
			t.Fatalf("%s guard: %v", g.table, err)
		}
		exec(g.clear)
	}
	_, err = provider.DownTo(ctx, 0)
	must(err)
}
