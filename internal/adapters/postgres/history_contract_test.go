package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"github.com/zxy920319/WuMode-Hub/migrations"
)

// Capture the actual repository statement rather than reproducing it in
// EXPLAIN. All DDL and data below are transaction-local synthetic fixtures.
type historyProbe struct {
	DBTX
	calls int
	sql   string
	args  []any
}

func (p *historyProbe) QueryRow(ctx context.Context, s string, args ...any) pgx.Row {
	p.calls++
	p.sql, p.args = s, args
	return p.DBTX.QueryRow(ctx, s, args...)
}
func (p *historyProbe) Query(ctx context.Context, s string, args ...any) (pgx.Rows, error) {
	p.calls++
	p.sql, p.args = s, args
	return p.DBTX.Query(ctx, s, args...)
}

type historyPlan struct {
	Name     string `json:"Node Type"`
	Table    string `json:"Relation Name"`
	Rows     int    `json:"Actual Rows"`
	Loops    int    `json:"Actual Loops"`
	Rejected int    `json:"Rows Removed by Filter"`
	Shared   int    `json:"Shared Hit Blocks"`
	Local    int    `json:"Local Hit Blocks"`
	Spills   int    `json:"Temp Written Blocks"`
	Plans    []historyPlan
}

func (p historyPlan) scans(rows map[string]int) {
	if p.Table != "" {
		rows[p.Table] += (p.Rows + p.Rejected) * p.Loops
	}
	for _, child := range p.Plans {
		child.scans(rows)
	}
}

func TestHistoryContractV1(t *testing.T) {
	ctx, pool := isolatedPool(t)
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	m, err := migrations.Provider(db)
	check(t, err)
	_, err = m.Up(ctx)
	check(t, err)
	tx, err := pool.Begin(ctx)
	check(t, err)
	defer tx.Rollback(ctx)
	exec := func(sql string, args ...any) {
		_, err := tx.Exec(ctx, sql, args...)
		check(t, err)
	}
	exec(`CREATE TEMP TABLE documents(workspace_id uuid,project_id uuid,id uuid,published bigint,body text,PRIMARY KEY(workspace_id,project_id,id));
 CREATE TEMP TABLE document_revisions(workspace_id uuid,project_id uuid,document_id uuid,revision bigint,body text,PRIMARY KEY(workspace_id,project_id,document_id,revision));
 CREATE TEMP TABLE ticket_work(workspace_id uuid,project_id uuid,id uuid,row_version bigint,state text,PRIMARY KEY(workspace_id,project_id,id));
 CREATE TEMP TABLE ticket_numbers(workspace_id uuid,project_id uuid,ticket_id uuid,ticket_key text,PRIMARY KEY(workspace_id,project_id,ticket_id));
 CREATE TEMP TABLE owner_captures(workspace_id uuid,project_id uuid,id uuid,title text,task_type text,created_at timestamptz,PRIMARY KEY(workspace_id,project_id,id))`)
	w, sid, doc := uuid.New(), uuid.New(), uuid.New()
	project := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	ticket := uuid.MustParse("22222222-2222-4222-8222-222222222222")
	exec("INSERT INTO documents VALUES ($1,$2,$3,2,'draft')", w, project, doc)
	exec("INSERT INTO document_revisions VALUES ($1,$2,$3,1,'original'), ($1,$2,$3,2,'published')", w, project, doc)
	exec("INSERT INTO ticket_work VALUES ($1,$2,$3,3,'todo')", w, project, ticket)
	exec("INSERT INTO ticket_numbers VALUES ($1,$2,$3,'SAMPLE-001')", w, project, ticket)
	exec("INSERT INTO owner_captures VALUES ($1,$2,$3,'Résumé 目录','general',now())", w, project, ticket)
	probe := &historyProbe{DBTX: tx}
	q := New(probe)
	var fixture struct {
		Version int
		Cases   []struct {
			Request remote.Request
			Status  int
			Context map[string]any
		}
	}
	data, err := os.ReadFile("../../../api/history-v1.json")
	check(t, err)
	check(t, json.Unmarshal(data, &fixture))
	if fixture.Version != 1 || len(fixture.Cases) != 5 {
		t.Fatal("missing v1 history examples")
	}
	var views TicketViews
	run := func() {
		var opaque string
		const sample = "33333333-3333-4333-8333-333333333333"
		for i, c := range fixture.Cases {
			in := c.Request
			in.Project = project
			if opaque != "" {
				in.Task = bytes.ReplaceAll(in.Task, []byte(sample), []byte(opaque))
			}
			probe.calls = 0
			raw, e := q.TicketHistory(ctx, w, sid, in, &views, nil)
			if c.Status == 400 && errors.Is(e, ErrHistoryPage) && probe.calls == 0 {
				continue
			}
			check(t, e)
			var got map[string]any
			check(t, json.Unmarshal(raw, &got))
			if i == 0 {
				opaque, _ = got["baseline"].(string)
				if opaque == "" {
					t.Fatal("missing baseline")
				}
			}
			if got["baseline"] == opaque {
				got["baseline"] = sample
			}
			if c.Status != 200 || !reflect.DeepEqual(got, c.Context) || probe.calls > 1 {
				t.Fatalf("history case %d response=%s calls=%d", i, raw, probe.calls)
			}
		}
	}
	run()
	read := func(full bool) json.RawMessage {
		probe.calls = 0
		var raw json.RawMessage
		var e error
		if full {
			raw, e = q.ProjectHistory(ctx, w, project, sid, uuid.Nil)
		} else {
			raw, e = q.HistoryPage(ctx, w, remote.Request{HistoryPage: "document", Project: project, Object: doc})
		}
		check(t, e)
		if probe.calls != 1 {
			t.Fatalf("SQL calls: %d", probe.calls)
		}
		return raw
	}
	first := read(false)
	if !bytes.Contains(first, []byte("published")) || bytes.Contains(first, []byte("original")) {
		t.Fatal("incorrect revision")
	}
	exec("INSERT INTO documents SELECT $1,$2,gen_random_uuid(),1,repeat('b',1024) FROM generate_series(1,1000)", w, project)
	exec("INSERT INTO document_revisions SELECT $1,$2,id,1,'other' FROM documents WHERE id<>$3", w, project, doc)
	exec("ANALYZE documents; ANALYZE document_revisions")
	run()
	audit := read(true)
	var exported struct{ Documents, Tasks []json.RawMessage }
	check(t, json.Unmarshal(audit, &exported))
	if len(exported.Documents) != 1001 || len(exported.Tasks) != 1 {
		t.Fatal("incomplete audit")
	}
	if !bytes.Equal(first, read(false)) {
		t.Fatal("unrelated history affected document")
	}
	for _, full := range []bool{true, false} {
		raw := read(full)
		var plans []struct{ Plan historyPlan }
		check(t, tx.QueryRow(ctx, "EXPLAIN (ANALYZE,BUFFERS,FORMAT JSON) "+probe.sql, probe.args...).Scan(&plans))
		plan := plans[0].Plan
		rows := map[string]int{}
		plan.scans(rows)
		t.Logf("audit=%t SQL=%d bytes=%d plan=%s output_rows=%d shared_hits=%d local_hits=%d spill=%d scans=%v", full, probe.calls, len(raw), plan.Name, plan.Rows, plan.Shared, plan.Local, plan.Spills, rows)
		if !full && (plan.Spills != 0 || len(rows) != 2 || rows["documents"] != 1 || rows["document_revisions"] != 1) {
			t.Fatal("unexpected read amplification")
		}
	}
	var latencies [2][]time.Duration
	for i := range 20 {
		for _, arm := range []int{i % 2, 1 - i%2} {
			before := time.Now()
			read(arm == 0)
			latencies[arm] = append(latencies[arm], time.Since(before))
		}
	}
	for i, d := range latencies {
		slices.Sort(d)
		t.Logf("audit=%t calls=%d errors=0 p50=%s p95=%s", i == 0, len(d), d[9], d[18])
	}
	if latencies[1][18] > 2*latencies[0][18]+100*time.Millisecond {
		t.Fatal("p95 outside paired tolerance")
	}
	// A second load isolates ticket cardinality. Retain the same title
	// in another project and compare the complete ordered key set.
	exec("SAVEPOINT growth")
	exec("INSERT INTO ticket_work SELECT $1,$2,gen_random_uuid(),4,'todo' FROM generate_series(1,256)", w, project)
	exec("INSERT INTO ticket_numbers SELECT workspace_id,project_id,id,'OTHER-'||row_number() OVER () FROM ticket_work WHERE id<>$1", ticket)
	other := uuid.New()
	exec("INSERT INTO ticket_work VALUES ($1,$2,$3,4,'todo')", w, other, ticket)
	exec("INSERT INTO ticket_numbers VALUES ($1,$2,$3,'FOREIGN-777')", w, other, ticket)
	exec("INSERT INTO owner_captures VALUES ($1,$2,$3,'Résumé 目录','general',now())", w, other, ticket)
	run()
	type entry struct {
		ID                uuid.UUID
		Key, Title, State string
		Version           int
	}
	type page struct {
		Items            []entry
		Removed          []uuid.UUID
		Cursor           string `json:"next_cursor"`
		Digest, Baseline string
	}
	list := func(baseline string) (map[uuid.UUID]entry, page) {
		out := map[uuid.UUID]entry{}
		var result page
		calls, total := 0, 0
		for i := 0; i < 10; i++ {
			task, e := json.Marshal(ticketFilter{Limit: 37, Cursor: result.Cursor, Baseline: baseline})
			check(t, e)
			probe.calls = 0
			raw, e := q.TicketHistory(ctx, w, sid, remote.Request{HistoryPage: "tickets", Project: project, Task: task}, &views, nil)
			check(t, e)
			calls += probe.calls
			total += len(raw)
			result = page{}
			check(t, json.Unmarshal(raw, &result))
			if len(result.Items)+len(result.Removed) > 37 {
				t.Fatal("unbounded page")
			}
			for _, row := range result.Items {
				if _, seen := out[row.ID]; seen || row.Key == "FOREIGN-777" {
					t.Fatal("duplicate or foreign ticket")
				}
				out[row.ID] = row
			}
			if result.Cursor == "" {
				if result.Baseline == "" || result.Digest == "" {
					t.Fatal("missing final baseline")
				}
				t.Logf("ticket delta=%t items=%d removals=%d pages=%d SQL=%d bytes=%d", baseline != "", len(out), len(result.Removed), i+1, calls, total)
				return out, result
			}
		}
		t.Fatal("no final page")
		return nil, page{}
	}
	all, base := list("")
	var reference struct{ Tasks []entry }
	check(t, json.Unmarshal(read(true), &reference))
	if len(reference.Tasks) != 257 || len(all) != len(reference.Tasks) {
		t.Fatal("page loss")
	}
	for _, row := range reference.Tasks {
		if all[row.ID] != row {
			t.Fatal("audit mismatch")
		}
	}
	if unchanged, reply := list(base.Baseline); len(unchanged) != 0 || len(reply.Removed) != 0 || reply.Digest != base.Digest || probe.sql != ticketMatches+" "+ticketFingerprint {
		t.Fatal("unchanged read expanded")
	}
	exec("DELETE FROM ticket_work WHERE project_id=$1 AND id=$2", project, ticket)
	changes, reply := list(base.Baseline)
	if len(changes) != 0 || !slices.Equal(reply.Removed, []uuid.UUID{ticket}) {
		t.Fatal("missing or foreign deletion")
	}
	delete(all, ticket)
	rebuilt, current := list("")
	if current.Digest != reply.Digest || !reflect.DeepEqual(rebuilt, all) {
		t.Fatal("deletion and rebuild diverged")
	}
	exec("ROLLBACK TO growth")
	// Re-run the prior full reader after scoped reads and a rolled-back edit.
	exec("SAVEPOINT change")
	exec("UPDATE ticket_work SET row_version=row_version+1, state='done' WHERE id=$1", ticket)
	if bytes.Equal(audit, read(true)) {
		t.Fatal("change not visible")
	}
	exec("ROLLBACK TO change")
	if !bytes.Equal(audit, read(true)) {
		t.Fatal("audit changed after rollback")
	}
	run()
}
