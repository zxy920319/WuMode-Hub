package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
)

func (f automationFixture) card(t *testing.T) uuid.UUID {
	id := uuid.New()
	e := BoardEdit{Project: f.p, ID: id, Title: "需求", Description: "scope", Tags: []string{"original"}, Priority: "P1", Version: 1, Create: true, Request: uuid.New()}
	check(t, f.q.CaptureBoardTask(f.ctx, f.w, f.owner, e))
	payload, err := json.Marshal(e)
	check(t, err)
	_, _, err = ExecuteOnce(f.ctx, f.pool, Command{WorkspaceID: f.w, ProjectID: f.p, ActorID: f.owner, Key: e.Request, Operation: "POST /app/board/edit/" + id.String(), Payload: payload}, func(ctx context.Context, q *Queries) (Reply, []Message, error) { return q.ApplyBoardEdit(ctx, f.w, e) })
	check(t, err)
	return id
}

func (f automationFixture) caller(t *testing.T) RunAccess {
	actor := uuid.New()
	_, err := f.q.CreateActor(f.ctx, CreateActorParams{WorkspaceID: f.w, ID: actor, Role: "agent"})
	check(t, err)
	session := deviceFixture(t, f.ctx, f.q, f.w, f.p, actor, uuid.New(), uuid.New(), "/test")
	_, err = f.q.RegisterSession(f.ctx, session)
	check(t, err)
	return RunAccess{Workspace: f.w, Project: f.p, Actor: actor, Session: &session.ID, Lease: time.Hour, Check: func(_ context.Context, _ *Queries, r a.Run, action string) error {
		if r.Actor != actor || r.Session == nil || *r.Session != session.ID {
			return a.Denied
		}
		return nil
	}}
}

func TestAutomationRun(t *testing.T) {
	f := setupAutomation(t)
	f.definition(t, "draft", 0, uuid.Nil, "")
	f.activate(t, f.publish(t, 1).Revision)
	access := f.caller(t)
	call := func(req a.Request) a.Receipt {
		t.Helper()
		r, err := RunAutomation(f.ctx, f.pool, access, uuid.New(), req)
		check(t, err)
		return r
	}
	read := func(r a.Receipt) a.View {
		t.Helper()
		v, err := ReadAutomation(f.ctx, f.pool, access, r.ID, 0, true)
		check(t, err)
		return v
	}
	input := func() a.Request { return a.Request{Action: "invoke", Definition: f.id, Ticket: f.card(t)} }
	submit := func(v a.View) a.Request {
		return a.Request{Run: v.ID, Action: "submit", Submission: &a.Submission{Step: v.Progress.Assignment.Step, Output: json.RawMessage(`{"ready":true,"missing":[],"reason":"ok"}`)}}
	}
	req := input()
	key := uuid.New()
	r, err := RunAutomation(f.ctx, f.pool, access, key, req)
	check(t, err)
	if r.Status != "waiting_ai" {
		t.Fatal(r)
	}
	// New connections see the same wait. Neither re-delivery nor a fresh
	// wake-up may replace an unexpired lease.
	other, err := pgxpool.NewWithConfig(f.ctx, f.pool.Config())
	check(t, err)
	defer other.Close()
	replay, err := RunAutomation(f.ctx, other, access, key, req)
	check(t, err)
	if replay != r {
		t.Fatal(replay)
	}
	req.Ticket = uuid.New()
	_, err = RunAutomation(f.ctx, other, access, key, req)
	if !errors.Is(err, a.Conflict) {
		t.Fatal(err)
	}
	if call(a.Request{Run: r.ID, Action: "next"}) != r {
		t.Fatal("duplicate wake")
	}
	v := read(r)
	if v.Title != "需求" || v.Description != "scope" || v.Prompt[0].Body != "original" {
		t.Fatal(v)
	}
	send := submit(v)
	denied := access
	denied.Check = func(context.Context, *Queries, a.Run, string) error { return a.Denied }
	_, err = RunAutomation(f.ctx, other, denied, key, req)
	if !errors.Is(err, a.Denied) {
		t.Fatal("replay authorization", err)
	}
	results := make(chan error, 2)
	for _, pool := range []*pgxpool.Pool{other, f.pool} {
		go func() { _, err := RunAutomation(f.ctx, pool, access, uuid.New(), send); results <- err }()
	}
	first, second := <-results, <-results
	if first == nil {
		first, second = second, first
	}
	if !errors.Is(first, a.Stale) || second != nil {
		t.Fatal(first, second)
	}
	got := read(r)
	if got.Progress.Status != "succeeded" || len(got.Events) != 6 || got.Events[4].Effect == nil {
		t.Fatal(got)
	}
	current, err := f.q.LiveContext(f.ctx, RemoteContextParams{WorkspaceID: f.w, ProjectID: f.p, ID: v.Ticket})
	check(t, err)
	var data struct{ Ticket BoardEdit }
	check(t, json.Unmarshal([]byte(current.CanonicalJson), &data))
	if current.RowVersion != 3 || len(data.Ticket.Tags) != 2 || data.Ticket.Tags[0] != "original" || data.Ticket.Tags[1] != "Done" || data.Ticket.Priority != "P1" {
		t.Fatal(data, current.RowVersion)
	}
	_, err = RunAutomation(f.ctx, f.pool, access, uuid.New(), a.Request{Run: r.ID, Action: "cancel", Cursor: r.Cursor, Reason: "late"})
	if !errors.Is(err, a.Stale) || read(r).Events[4].Effect == nil {
		t.Fatal("lost effect", err)
	}
	r = call(input())
	old := submit(read(r))
	pause := call(a.Request{Action: "pause", Run: r.ID, Reason: "hold", Cursor: r.Cursor})
	resumed := call(a.Request{Action: "resume", Run: r.ID, Reason: "continue", Cursor: pause.Cursor})
	_, err = RunAutomation(f.ctx, other, access, uuid.New(), old)
	if !errors.Is(err, a.Stale) {
		t.Fatal(err)
	}
	late := submit(read(resumed))
	call(a.Request{Action: "cancel", Run: r.ID, Cursor: resumed.Cursor, Reason: "stop"})
	_, err = RunAutomation(f.ctx, other, access, uuid.New(), late)
	if !errors.Is(err, a.Stale) || read(r).Progress.Status != "cancelled" {
		t.Fatal(err)
	}
	r = call(input())
	_, err = f.pool.Exec(f.ctx, `UPDATE automation_runs SET progress=jsonb_set(progress,'{assignment,expires_at}','"2001-01-01T00:00:00Z"') WHERE id=$1`, r.ID)
	check(t, err)
	r = call(a.Request{Action: "next", Run: r.ID})
	if read(r).Progress.Attempt != 2 {
		t.Fatal("expired lease")
	}
	missing := submit(read(r))
	missing.Submission.Output = json.RawMessage(`{"ready":false,"missing":["target"],"reason":"clarify"}`)
	r = call(missing)
	if r.Status != "needs_input" {
		t.Fatal(r)
	}
	r = call(a.Request{Action: "retry", Run: r.ID, Cursor: r.Cursor, Reason: "updated"})
	if call(submit(read(r))).Status != "succeeded" {
		t.Fatal("retry")
	}
}

func TestAutomationLocalActions(t *testing.T) {
	f := setupAutomation(t)
	f.recipe.Steps = []a.Operation{{Kind: "load", ID: "data"}, {Kind: "label", ID: "apply", Input: "data"}, {Kind: "label", ID: "again", Input: "data"}}
	f.definition(t, "draft", 0, uuid.Nil, "")
	f.activate(t, f.publish(t, 1).Revision)
	access := RunAccess{Workspace: f.w, Project: f.p, Actor: f.owner, Lease: time.Hour, Check: func(context.Context, *Queries, a.Run, string) error { return nil }}
	r, err := RunAutomation(f.ctx, f.pool, access, uuid.New(), a.Request{Action: "invoke", Definition: f.id, Ticket: f.card(t)})
	check(t, err)
	v, err := ReadAutomation(f.ctx, f.pool, access, r.ID, 0, false)
	check(t, err)
	if r.Status != "succeeded" || v.Events[2].Kind != "label_added" || v.Events[3].Kind != "unchanged" {
		t.Fatal(v)
	}
	var count int
	check(t, f.pool.QueryRow(f.ctx, "SELECT count(*) FROM outbox_jobs").Scan(&count))
	if count != 0 {
		t.Fatal("leaked wakeups")
	}
}

func TestAutomationPartialAndCancel(t *testing.T) {
	f := setupAutomation(t)
	f.recipe.Steps = []a.Operation{{Kind: "load", ID: "data"}, {Kind: "label", ID: "first", Input: "data"}, f.recipe.Steps[1], {Kind: "label", ID: "skip", Input: "data", When: "!judge"}}
	f.definition(t, "draft", 0, uuid.Nil, "")
	f.activate(t, f.publish(t, 1).Revision)
	access := f.caller(t)
	call := func(req a.Request) a.Receipt {
		t.Helper()
		r, err := RunAutomation(f.ctx, f.pool, access, uuid.New(), req)
		check(t, err)
		return r
	}
	id := uuid.New()
	check(t, f.q.CaptureBoardTask(f.ctx, f.w, f.owner, BoardEdit{Project: f.p, ID: id, Title: "Partial"}))
	r := call(a.Request{Action: "invoke", Definition: f.id, Ticket: id})
	p := call(a.Request{Action: "pause", Run: r.ID, Cursor: r.Cursor, Reason: "hold"})
	call(a.Request{Action: "resume", Run: r.ID, Cursor: p.Cursor, Reason: "resume"})
	v, err := ReadAutomation(f.ctx, f.pool, access, r.ID, 0, true)
	check(t, err)
	if v.Events[2].Effect == nil || v.Progress.Attempt != 2 {
		t.Fatal(v)
	}
	req := a.Request{Run: r.ID, Action: "submit", Submission: &a.Submission{Step: v.Progress.Assignment.Step, Output: json.RawMessage(`{"ready":true,"missing":[],"reason":"ok"}`)}}
	key := uuid.New()
	done, err := RunAutomation(f.ctx, f.pool, access, key, req)
	check(t, err)
	replay, err := RunAutomation(f.ctx, f.pool, access, key, req)
	check(t, err)
	if done != replay || done.Status != "succeeded" {
		t.Fatal(done, replay)
	}
	v, err = ReadAutomation(f.ctx, f.pool, access, r.ID, 0, false)
	check(t, err)
	effects, skips := 0, 0
	for _, e := range v.Events {
		if e.Effect != nil {
			effects++
		}
		if e.Kind == "skipped" {
			skips++
		}
	}
	if effects != 1 || skips != 1 {
		t.Fatal(v)
	}
}
