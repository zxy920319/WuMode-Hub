package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/zxy920319/WuMode-Hub/migrations"
)

func TestBoardEditIntent(t *testing.T) {
	const parent = "fa7e9ef0-cc4c-42d2-8bb7-4af5498afacd"
	type wantEdit struct{ keepState, keepResult, requirement, review bool }
	for _, tc := range []struct {
		name, body string
		kind       editKind
		changed    string
		wantEdit
	}{
		{"move", `{"Move":true,"Parent":"` + parent + `"}`, editParent, "board_parent", wantEdit{keepState: true, keepResult: true, requirement: true, review: true}},
		{"detach", `{"Move":true}`, editParent, "board_parent", wantEdit{keepState: true, keepResult: true, requirement: true}},
		{"confirmed reopen", `{"Move":true,"Parent":"` + parent + `","Reopen":{"` + parent + `":4}}`, editParent, "board_parent", wantEdit{keepState: true, keepResult: true, requirement: true, review: true}},
		{"create below parent", `{"Create":true,"Title":"A","Tags":[],"Move":true,"Parent":"` + parent + `"}`, editCreate, "title", wantEdit{requirement: true, review: true}},
		{"edit and move", `{"Title":"A","Tags":[],"Move":true,"Parent":"` + parent + `"}`, editContent, "title", wantEdit{requirement: true}},
		{"cancel and archive", `{"Title":"A","Tags":[],"State":"cancelled","Archived":true}`, editContent, "board_archive", wantEdit{}},
		{"archive", `{"Archived":true}`, editArchive, "board_archive", wantEdit{keepState: true, keepResult: true}},
		{"type", `{"Plan":{"Type":"milestone"}}`, editType, "type", wantEdit{keepState: true, requirement: true}},
		{"presentation", `{"Title":"A","Tags":["red"]}`, editContent, "tags", wantEdit{keepState: true}},
		{"content", `{"Title":"B","Tags":[]}`, editContent, "title", wantEdit{keepState: true, requirement: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := BoardEdit{Project: uuid.New(), ID: uuid.New(), Request: uuid.New(), Version: 7}
			check(t, json.Unmarshal([]byte(tc.body), &e))
			i := e.intent()
			if !e.Valid() || i.kind != tc.kind || i.reviewAncestors != tc.review {
				t.Fatal(i)
			}
			ticket := map[string]json.RawMessage{"board_row_version": []byte("7"), "board_state_version": []byte("3"), "board_result_version": []byte("2")}
			i.writeVersions(ticket, 7, 5, "done", []string{tc.changed})
			bound := string(ticket["board_row_version"]) == "8"
			resultKept := bound && string(ticket["board_result_version"]) == "2"
			requirementChanged := string(ticket["automation_requirement"]) == "8"
			if string(ticket["task_version"]) != "6" || bound != tc.keepState ||
				(bound && string(ticket["board_state_version"]) != "3") ||
				resultKept != tc.keepResult || requirementChanged != tc.requirement {
				t.Fatalf("versions %s", ticket)
			}
		})
	}
	for _, raw := range []string{`{"Move":true,"Archived":true}`, `{"Move":true,"Tags":[]}`, `{"Move":true,"Plan":{"Type":"milestone"}}`, `{"Placement":{"Lane":"done","SourceLane":"todo"},"Title":"edit"}`, `{"Move":true,"Reopen":{"` + parent + `":4}}`} {
		e := BoardEdit{Project: uuid.New(), ID: uuid.New(), Request: uuid.New(), Version: 7}
		check(t, json.Unmarshal([]byte(raw), &e))
		if e.Valid() {
			t.Errorf("accepted ambiguous command %s", raw)
		}
	}
}

func TestBoardEditReceipts(t *testing.T) {
	ctx, pool := isolatedPool(t)
	sql := stdlib.OpenDBFromPool(pool)
	defer sql.Close()
	provider, err := migrations.Provider(sql)
	check(t, err)
	_, err = provider.Up(ctx)
	check(t, err)
	w, p, owner, a, b := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	q := New(pool)
	check(t, q.CreateWorkspace(ctx, w))
	_, err = q.CreateActor(ctx, CreateActorParams{WorkspaceID: w, ID: owner, Role: "owner"})
	check(t, err)
	_, err = q.CreateProject(ctx, CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: "EDIT", Name: "Edits", DefaultTicketType: "general"})
	check(t, err)
	for _, id := range []uuid.UUID{a, b} {
		check(t, q.CaptureBoardTask(ctx, w, owner, BoardEdit{ID: id, Project: p, Title: "Original"}))
	}
	apply := func(e BoardEdit) (Reply, bool, error) {
		raw, err := json.Marshal(e)
		if err != nil {
			return Reply{}, false, err
		}
		cmd := Command{WorkspaceID: w, ProjectID: p, ActorID: owner, Key: e.Request,
			Operation: "POST /app/board/edit/" + e.ID.String(), Payload: raw}
		return ExecuteOnce(ctx, pool, cmd, func(ctx context.Context, q *Queries) (Reply, []Message, error) {
			return q.ApplyBoardEdit(ctx, w, e)
		})
	}
	move := BoardEdit{ID: a, Project: p, Request: uuid.New(), Version: 1, Move: true, Parent: &b}
	// A fresh request cannot silently invalidate a closed parent. Neither
	// a stale confirmation nor an unconfirmed retry may leave side effects.
	_, err = pool.Exec(ctx, "UPDATE ticket_work SET state='done' WHERE id=$1", b)
	check(t, err)
	for _, version := range []int64{0, 99} {
		probe := move
		probe.Request = uuid.New()
		if version != 0 {
			probe.Reopen = map[uuid.UUID]int64{b: version}
		}
		var impact *ReopenRequired
		if _, _, err := apply(probe); !errors.As(err, &impact) || len(impact.Ancestors) != 1 || impact.Ancestors[0].ID != b || impact.Ancestors[0].Version != 1 {
			t.Fatalf("unexpected reopen impact %v", err)
		}
	}
	move.Reopen = map[uuid.UUID]int64{b: 1}
	r, replayed, err := apply(move)
	check(t, err)
	if replayed || r.Status != 204 || r.ETag == "" {
		t.Fatal(r)
	}
	again, replayed, err := apply(move)
	check(t, err)
	if !replayed || again.ETag != r.ETag {
		t.Fatal("different receipt")
	}
	var reopened bool
	check(t, pool.QueryRow(ctx, "SELECT state='in_progress' AND row_version=2 FROM ticket_work WHERE id=$1", b).Scan(&reopened))
	if !reopened {
		t.Fatal("parent not reopened exactly once")
	}
	cycle := BoardEdit{ID: b, Project: p, Request: uuid.New(), Version: 2, Move: true, Parent: &a}
	if _, _, err = apply(cycle); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("accepted parent cycle")
	}
	edit := BoardEdit{ID: a, Project: p, Version: 2, Tags: []string{}, Request: uuid.New()}
	results := make(chan error, 2)
	for _, title := range []string{"First", "Second"} {
		e := edit
		e.Title, e.Request = title, uuid.New()
		go func() { _, _, err := apply(e); results <- err }()
	}
	first, second := <-results, <-results
	if second == nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, pgx.ErrNoRows) {
		t.Fatalf("concurrent edits %v %v", first, second)
	}
	var version, count int
	var prior string
	check(t, pool.QueryRow(ctx, `SELECT row_version,(SELECT count(*) FROM command_receipts WHERE operation=$2),
 (SELECT canonical_json::json->'ticket'->>'title' FROM context_snapshots WHERE id=$3)
 FROM ticket_work WHERE id=$1`, a, "POST /app/board/edit/"+a.String(), uuid.MustParse(r.ETag)).Scan(&version, &count, &prior))
	if version != 3 || count != 2 || prior != "Original" {
		t.Fatal(version, count, prior)
	}
}
