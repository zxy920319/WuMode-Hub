package postgres

import (
	"encoding/json"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"testing"
)

func TestHistoryEvents(t *testing.T) {
	ctx, pool := isolatedPool(t)
	tx, e := pool.Begin(ctx)
	check(t, e)
	defer tx.Rollback(ctx)
	_, e = tx.Exec(ctx, `CREATE TEMP TABLE project_records(workspace_id uuid,project_id uuid,id uuid,version bigint,kind text,created_at timestamptz,recipient uuid,session_id uuid,title text,body text);
 CREATE TEMP TABLE execution_results(workspace_id uuid,project_id uuid,id uuid,recorded_at timestamptz,payload json,execution_id uuid);
 CREATE TEMP TABLE remote_progress(workspace_id uuid,project_id uuid,execution_id uuid,request_id uuid,recorded_at timestamptz,summary text);
 CREATE TEMP TABLE executions(workspace_id uuid,project_id uuid,id uuid,ticket_id uuid);
 CREATE TEMP TABLE ticket_numbers(workspace_id uuid,project_id uuid,ticket_id uuid,ticket_key text);
 CREATE TEMP TABLE context_snapshots(workspace_id uuid,project_id uuid,id uuid,ticket_id uuid,canonical_json text);
 CREATE TEMP TABLE command_receipts(workspace_id uuid,project_id uuid,etag text,recorded_at timestamptz,operation text)`)
	check(t, e)
	w, p, s := uuid.New(), uuid.New(), uuid.New()
	_, e = tx.Exec(ctx, `INSERT INTO project_records SELECT $1,$2,gen_random_uuid(),1,'note',now(),CASE WHEN i>1000 THEN gen_random_uuid() END,null,'entry','needle' FROM generate_series(1,1002) i`, w, p)
	check(t, e)
	q := New(tx)
	req := remote.Request{Project: p}
	seen := map[string]bool{}
	f := eventFilter{Limit: 25, Search: "NEEDLE", Type: "record.note"}
	for i := 0; i < 40; i++ {
		req.Task, _ = json.Marshal(f)
		raw, err := q.HistoryEvents(ctx, w, s, req)
		check(t, err)
		var page struct {
			Events []historyEvent
			Next   string `json:"next_cursor"`
		}
		check(t, json.Unmarshal(raw, &page))
		if len(page.Events) != 25 || (page.Next == "") != (i == 39) {
			t.Fatal(i, string(raw))
		}
		for _, x := range page.Events {
			if seen[x.ID] || x.Body != "" {
				t.Fatal(x)
			}
			seen[x.ID] = true
		}
		f.Cursor = page.Next
		if i == 0 {
			_, e = tx.Exec(ctx, `INSERT INTO project_records VALUES($1,$2,gen_random_uuid(),1,'note',now()+interval '1 second',null,null,'later','needle')`, w, p)
			check(t, e)
			req.Task, _ = json.Marshal(f)
			req.Project = uuid.New()
			if _, err = q.HistoryEvents(ctx, w, s, req); err != ErrHistoryPage {
				t.Fatal(err)
			}
			req.Project = p
		}
	}
	if len(seen) != 1000 {
		t.Fatal(len(seen))
	}
	ticket, run := uuid.New(), uuid.New()
	_, e = tx.Exec(ctx, "INSERT INTO ticket_numbers VALUES($1,$2,$3,'DEMO-1')", w, p, ticket)
	check(t, e)
	_, e = tx.Exec(ctx, "INSERT INTO executions VALUES($1,$2,$3,$4)", w, p, run, ticket)
	check(t, e)
	_, e = tx.Exec(ctx, "INSERT INTO remote_progress VALUES($1,$2,$3,gen_random_uuid(),now(),'safe fixture')", w, p, run)
	check(t, e)
	req.Object = ticket
	req.Task = []byte(`{"limit":1,"expand":true,"type":"progress"}`)
	raw, err := q.HistoryEvents(ctx, w, s, req)
	check(t, err)
	var page struct{ Events []historyEvent }
	check(t, json.Unmarshal(raw, &page))
	if len(page.Events) != 1 || page.Events[0].Body != "safe fixture" || page.Events[0].Ticket != "DEMO-1" {
		t.Fatal(string(raw))
	}
	req.Project = uuid.New()
	if _, err = q.HistoryEvents(ctx, w, s, req); err != ErrHistoryPage {
		t.Fatal("cross-project ticket", err)
	}

}
