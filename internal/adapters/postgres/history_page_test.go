package postgres

import (
	"bytes"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"testing"
)

func TestHistorySessionPages(t *testing.T) {
	ctx, pool := isolatedPool(t)
	tx, err := pool.Begin(ctx)
	check(t, err)
	defer tx.Rollback(ctx)
	// Synthetic read model with the production key, isolated from grants and session triggers.
	_, err = tx.Exec(ctx, `CREATE TEMP TABLE collaboration_sessions(workspace_id uuid,project_id uuid,id uuid,ended_at timestamptz, PRIMARY KEY(workspace_id,project_id,id)) ON COMMIT DROP`)
	check(t, err)
	w, p := uuid.New(), uuid.New()
	_, err = tx.Exec(ctx, `INSERT INTO collaboration_sessions SELECT $1,$2,gen_random_uuid(),NULL FROM generate_series(1,100000)`, w, p)
	check(t, err)
	q := New(tx)
	req := remote.Request{Project: p, HistoryPage: "sessions"}
	last := ""
	for i := 0; i < 1000; i++ {
		raw, err := q.HistoryPage(ctx, w, req)
		check(t, err)
		var page struct {
			Sessions []struct{ ID string }
			Next     *uuid.UUID `json:"next_after_session"`
		}
		check(t, json.Unmarshal(raw, &page))
		if len(page.Sessions) != 100 || len(raw) > 10000 {
			t.Fatal("unexpected session page", i)
		}
		for _, s := range page.Sessions {
			if s.ID <= last {
				t.Fatal("session order")
			}
			last = s.ID
		}
		if (page.Next == nil) != (i == 999) || page.Next != nil && page.Next.String() != last {
			t.Fatal("unexpected cursor")
		}
		req.AfterSession = page.Next
	}
}

func TestDocumentReadStaysBounded(t *testing.T) {
	ctx, pool := isolatedPool(t)
	tx, err := pool.Begin(ctx)
	check(t, err)
	defer tx.Rollback(ctx)
	w, p, id := uuid.New(), uuid.New(), uuid.New()
	_, err = tx.Exec(ctx, `CREATE TEMP TABLE documents(workspace_id uuid,project_id uuid,id uuid,published bigint,body text,PRIMARY KEY(workspace_id,project_id,id));
 CREATE TEMP TABLE document_revisions(workspace_id uuid,project_id uuid,document_id uuid,revision bigint,body text,PRIMARY KEY(workspace_id,project_id,document_id,revision));`)
	check(t, err)
	_, err = tx.Exec(ctx, `INSERT INTO documents VALUES ($1,$2,$3,2,'draft')`, w, p, id)
	check(t, err)
	_, err = tx.Exec(ctx, `INSERT INTO document_revisions VALUES ($1,$2,$3,1,'first'),($1,$2,$3,2,'active')`, w, p, id)
	check(t, err)
	q := New(tx)
	req := remote.Request{Project: p, HistoryPage: "document", Object: id}
	before, err := q.HistoryPage(ctx, w, req)
	check(t, err)
	_, err = tx.Exec(ctx, `INSERT INTO documents SELECT $1,$2,gen_random_uuid(),NULL,'other' FROM generate_series(1,10000)`, w, p)
	check(t, err)
	_, err = tx.Exec(ctx, `INSERT INTO document_revisions SELECT $1,$2,gen_random_uuid(),1,'other' FROM generate_series(1,10000)`, w, p)
	check(t, err)
	_, err = tx.Exec(ctx, "ANALYZE documents; ANALYZE document_revisions")
	check(t, err)
	after, err := q.HistoryPage(ctx, w, req)
	check(t, err)
	if !bytes.Equal(before, after) || !bytes.Contains(after, []byte("active")) || bytes.Contains(after, []byte("first")) {
		t.Fatal("unrelated records changed scoped output")
	}
	var plan []byte
	check(t, tx.QueryRow(ctx, "EXPLAIN (ANALYZE,FORMAT JSON) "+readOneDocument, w, p, id, int64(0)).Scan(&plan))
	if bytes.Contains(plan, []byte("Seq Scan")) || !bytes.Contains(plan, []byte("Index")) {
		t.Fatal("expected keyed lookups", string(plan))
	}
	t.Logf("10000 unrelated documents + revisions, %d => %d bytes; indexed plan %s", len(before), len(after), plan)
	req.ExactRevision = 1
	exact, err := q.HistoryPage(ctx, w, req)
	check(t, err)
	if !bytes.Contains(exact, []byte("first")) || bytes.Contains(exact, []byte("active")) {
		t.Fatal("wrong revision")
	}
	other, err := q.HistoryPage(ctx, uuid.New(), req)
	check(t, err)
	if bytes.Contains(other, []byte("draft")) || bytes.Contains(other, []byte("first")) {
		t.Fatal("cross-workspace leak")
	}
}
