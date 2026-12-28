package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

func TestContextPilotObsolescence(t *testing.T) {
	// The label concerns the entire original ticket. Partial overlap needs review.
	cases := []struct {
		name, title, successor, relation, coverage string
		obsolete                                   bool
		want                                       string
	}{
		{"replacement", "Export XML", "Use JSON instead", "supersedes", "full", true, "superseded_by"},
		{"duplicate", "Download receipts", "Export purchase records", "duplicates", "full", true, "duplicate_of"},
		{"partial", "Export CSV and PDF", "Replace CSV with JSON", "supersedes", "partial", false, "review_superseded_by"},
		{"similar", "Save model", "Save model", "", "", false, ""},
		{"idle", "Annual audit", "Monthly audit", "", "", false, ""},
		{"prose replacement", "Ship desktop app", "Replace desktop app entirely with web app", "", "", true, ""},
		{"prose duplicate", "Send invoice to buyer", "Same task as sending invoice to buyer", "", "", true, ""},
	}
	pool := migratedTestPool(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	w, p := uuid.New(), uuid.New()
	must((db.Owners{Pool: pool, Workspace: w}).Bootstrap(ctx, uuid.NewString()))
	q := db.New(pool)
	_, err := q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: "PILOT", Name: "Pilot", DefaultTicketType: "code"})
	must(err)
	sid, _ := registerBoundSession(t, ctx, q, w, p, "pilot", "/pilot")
	var actor uuid.UUID
	must(pool.QueryRow(ctx, "SELECT actor_id FROM collaboration_sessions WHERE id=$1", sid).Scan(&actor))
	seed := func(n int, title string, at time.Time) (uuid.UUID, uuid.UUID) {
		t.Helper()
		id, snap := uuid.New(), uuid.New()
		_, err := pool.Exec(ctx, "INSERT INTO ticket_numbers(workspace_id,project_id,ticket_id,ticket_key) VALUES($1,$2,$3,$4)", w, p, id, fmt.Sprintf("PILOT-%03d", n))
		must(err)
		must(q.RegisterTicket(ctx, db.RegisterTicketParams{WorkspaceID: w, ProjectID: p, ID: id}))
		_, err = pool.Exec(ctx, "INSERT INTO owner_captures(workspace_id,project_id,id,owner_id,title,created_at) VALUES($1,$2,$3,$4,$5,$6)", w, p, id, actor, title, at)
		must(err)
		data := fmt.Sprintf(`{"ready":true,"leaf":true,"ticket":{"type":"code","id":"%s","title":%q}}`, id, title)
		must(q.StoreSnapshot(ctx, db.StoreSnapshotParams{WorkspaceID: w, ProjectID: p, TicketID: id, ID: snap, CanonicalJson: data, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(data))), CreatedAt: pgtype.Timestamptz{Time: at, Valid: true}}))
		return id, snap
	}
	var tp, fn, fp, tn int
	var elapsed time.Duration
	for i, c := range cases {
		now := time.Now()
		at := now
		if c.name == "idle" {
			at = now.AddDate(-2, 0, 0)
		}
		id, snap := seed(2*i+1, c.title, at)
		target, _ := seed(2*i+2, c.successor, now)
		if c.relation != "" {
			task, err := json.Marshal(map[string]any{"successor": target, "successor_version": 1, "relation": c.relation, "coverage": c.coverage, "scope": c.title})
			must(err)
			_, _, err = q.ManageProject(ctx, db.Command{WorkspaceID: w, ProjectID: p, SessionID: &sid, ActorID: actor}, remote.Request{Kind: "requirement_link", Object: id, Version: 1, Task: task, Source: "pilot@1", Summary: c.name})
			must(err)
		}
		var outcome, revision string
		for repeat := 0; repeat < 2; repeat++ {
			start := time.Now()
			must(pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
				f, err := db.New(tx).ContextFacts(ctx, db.RemoteContextParams{WorkspaceID: w, ProjectID: p, ID: id}, snap, 1, uuid.Nil)
				if err != nil {
					return err
				}
				if f.State != "todo" || f.RowVersion != 1 || f.Revision == "" || repeat > 0 && f.Revision != revision {
					t.Errorf("%s unstable read", c.name)
				}
				revision = f.Revision
				outcome = ""
				for _, r := range f.Records {
					if r.Kind != "requirement_link" {
						continue
					}
					if r.Source != "requirement_decision" || r.RelatedTicket != target.String() || r.Historical || outcome != "" {
						t.Errorf("%s wrong decision", c.name)
					}
					outcome = r.Outcome
				}
				if outcome != c.want {
					t.Errorf("%s: got %q want %q", c.name, outcome, c.want)
				}
				return nil
			}))
			elapsed += time.Since(start)
		}
		hit := outcome == "superseded_by" || outcome == "duplicate_of"
		switch {
		case hit && c.obsolete:
			tp++
		case c.obsolete:
			fn++
		case hit:
			fp++
		default:
			tn++
		}
		t.Logf("%s obsolete=%t outcome=%q", c.name, c.obsolete, outcome)
	}
	var intact int
	must(pool.QueryRow(ctx, "SELECT count(*) FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND state='todo' AND row_version=1", w, p).Scan(&intact))
	if intact != 2*len(cases) {
		t.Fatal("ticket state changed")
	}
	t.Logf("TP=%d FN=%d FP=%d TN=%d reads=%d elapsed=%s unchanged=%d", tp, fn, fp, tn, 2*len(cases), elapsed, intact)
}
