package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/zxy920319/WuMode-Hub/migrations"
	"os"
	"strings"
	"testing"
)

func TestReceiptInventory(t *testing.T) {
	ctx, pool := isolatedPool(t)
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	provider, err := migrations.Provider(db)
	check(t, err)
	_, err = provider.Up(ctx)
	check(t, err)
	q := New(pool)
	w, p, a, id, other := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	check(t, q.CreateWorkspace(ctx, w))
	_, err = q.CreateProject(ctx, CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: "DEMO", Name: "Demo", DefaultTicketType: "general"})
	check(t, err)
	exec := func(sql string, args ...any) { t.Helper(); _, err := pool.Exec(ctx, sql, args...); check(t, err) }
	exec("INSERT INTO actors(workspace_id,id,role) VALUES($1,$2,'owner')", w, a)
	for _, ticket := range []uuid.UUID{id, other} {
		check(t, q.RegisterTicket(ctx, RegisterTicketParams{WorkspaceID: w, ProjectID: p, ID: ticket}))
		exec("INSERT INTO owner_captures(workspace_id,project_id,id,owner_id,title) VALUES($1,$2,$3,$4,'original')", w, p, ticket, a)
	}
	report, err := os.ReadFile("../../../deploy/receipt-inventory.sql")
	check(t, err)
	inventory := func() string {
		tx, err := pool.Begin(ctx)
		check(t, err)
		defer tx.Rollback(ctx)
		_, err = tx.Exec(ctx, "SELECT set_config('wumode.workspace',$1,true),set_config('wumode.project',$2,true)", w.String(), p.String())
		check(t, err)
		var data string
		check(t, tx.QueryRow(ctx, "SELECT json_agg(r)::text FROM ("+strings.TrimSuffix(strings.TrimSpace(string(report)), ";")+") r").Scan(&data))
		return data
	}
	var cmd Command
	var snap uuid.UUID
	effects := 0
	for i := 1; i <= 100; i++ {
		snap = uuid.New()
		cmd = Command{WorkspaceID: w, ProjectID: p, ActorID: a, Operation: "POST /app/board/edit/" + id.String(), Key: uuid.New(), Payload: []byte(fmt.Sprintf(`{"n":%d}`, i))}
		_, replay, err := ExecuteOnce(ctx, pool, cmd, func(ctx context.Context, q *Queries) (Reply, []Message, error) {
			effects++
			raw := fmt.Sprintf(`{"ticket":{"id":"%s","task_version":%d,"title":"edit %d","board_rank":-7}}`, id, i, i)
			_, err := q.db.Exec(ctx, `INSERT INTO context_snapshots(workspace_id,project_id,ticket_id,id,canonical_json,digest) VALUES($1,$2,$3,$4,$5,encode(sha256(convert_to($5,'UTF8')),'hex'))`, w, p, id, snap, raw)
			return Reply{Status: 200, Body: cmd.Payload, ETag: snap.String()}, []Message{{Topic: "test", DeliveryKey: snap.String(), Payload: cmd.Payload, MaxAttempts: 1}}, err
		})
		check(t, err)
		if replay {
			t.Fatal("unexpected replay")
		}
		if i == 1 || i == 10 || i == 100 {
			var rows []struct {
				Current     bool   `json:"current_definition"`
				Audit       bool   `json:"edit_audit"`
				Snapshot    string `json:"snapshot_id"`
				Idempotency bool
				Jobs        int
				Source      string
			}
			check(t, json.Unmarshal([]byte(inventory()), &rows))
			if len(rows) != i+1 {
				t.Fatal("inventory length", len(rows))
			}
			for _, r := range rows {
				if r.Source == "capture" && r.Current && !r.Idempotency {
					continue
				}
				if !r.Audit || !r.Idempotency || r.Jobs != 1 || r.Current != (r.Snapshot == snap.String()) {
					t.Fatal("wrong protection", r)
				}
			}
		}
	}
	board := func() string {
		var data string
		check(t, pool.QueryRow(ctx, BoardView+"SELECT json_agg(json_build_array(w.id,ed.ticket) ORDER BY "+EffectiveRank+",w.id)::text FROM ticket_work w LEFT JOIN edits ed ON ed.ticket_id=w.id "+PositionJoin+" WHERE w.workspace_id=$1 AND w.project_id=$2", w, p).Scan(&data))
		return data
	}
	legacy := func() string {
		tx, err := pool.Begin(ctx)
		check(t, err)
		defer tx.Rollback(ctx)
		_, err = tx.Exec(ctx, "SELECT set_config('wumode.workspace',$1,true),set_config('wumode.project',$2,true)", w.String(), p.String())
		check(t, err)
		var data string
		check(t, tx.QueryRow(ctx, "SELECT json_agg(r)::text FROM ("+strings.TrimSuffix(strings.TrimSpace(string(report)), ";")+") r").Scan(&data))
		return data
	}
	before, original := inventory(), board()
	if legacy() != before {
		t.Fatal("legacy receipt settings diverged")
	}
	if !strings.Contains(original, "edit 100") || strings.Index(original, id.String()) > strings.Index(original, other.String()) {
		t.Fatal("wrong initial order")
	}
	exec("UPDATE projects SET archived=true WHERE workspace_id=$1 AND id=$2", w, p)
	if inventory() != before {
		t.Fatal("archive lost references")
	}
	exec("UPDATE projects SET archived=false WHERE workspace_id=$1 AND id=$2", w, p)
	reply, replay, err := ExecuteOnce(ctx, pool, cmd, func(context.Context, *Queries) (Reply, []Message, error) {
		effects++
		return Reply{}, nil, ErrInvalidCommand
	})
	check(t, err)
	if !replay || effects != 100 || reply.ETag != snap.String() || string(reply.Body) != string(cmd.Payload) || before != inventory() || original != board() {
		t.Fatal("restore changed replay, board or audit")
	}
}
