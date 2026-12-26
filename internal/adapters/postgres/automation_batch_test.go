package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
)

func (f automationFixture) batchRecipe(t *testing.T, mode string) uuid.UUID {
	f.recipe.Projects = map[string]a.Mapping{f.p.String(): {Mode: mode, MaxChildren: 5, OnLabel: "Planned"}}
	f.recipe.Steps = append(f.recipe.Steps[:2], a.Operation{ID: "similar", Kind: "lookup", Input: "judge"}, a.Operation{ID: "propose", Kind: "plan", Input: "similar", Prompt: f.prompt}, a.Operation{ID: "children", Kind: "create", Input: "propose"}, a.Operation{ID: "tag", Kind: "label", Input: "children"})
	f.definition(t, "draft", 0, uuid.Nil, "")
	rev := f.publish(t, 1).Revision
	f.activate(t, rev)
	return rev
}
func fivePlan() json.RawMessage {
	var plan a.Plan
	for i := range 5 {
		plan.Items = append(plan.Items, a.PlanItem{Title: fmt.Sprintf("Build part %d", i), Acceptance: []string{"Works"}, DuplicateReason: "distinct"})
	}
	data, _ := json.Marshal(plan)
	return data
}
func (f automationFixture) beginBatch(t *testing.T, access RunAccess, id uuid.UUID) a.View {
	t.Helper()
	r, err := RunAutomation(f.ctx, f.pool, access, uuid.New(), a.Request{Action: "invoke", Definition: f.id, Ticket: id})
	check(t, err)
	for _, data := range []json.RawMessage{json.RawMessage(readyAnalysis), fivePlan()} {
		v, err := ReadAutomation(f.ctx, f.pool, access, r.ID, 0, true)
		check(t, err)
		_, err = RunAutomation(f.ctx, f.pool, access, uuid.New(), a.Request{Action: "submit", Run: r.ID, Submission: &a.Submission{Step: v.Progress.Assignment.Step, Output: data}})
		check(t, err)
	}
	v, err := ReadAutomation(f.ctx, f.pool, access, r.ID, 0, false)
	check(t, err)
	return v
}
func (f automationFixture) countBatch(t *testing.T, id uuid.UUID, n int) {
	t.Helper()
	var got int
	check(t, f.pool.QueryRow(f.ctx, BoardView+`SELECT count(*) FROM board_links l JOIN edits e USING(ticket_id) WHERE l.parent_ticket_id=$3 AND e.ticket->'definition'->'acceptance'->0->>'text'='Works'`, f.w, f.p, id).Scan(&got))
	if got != n {
		t.Fatalf("got %d children want %d", got, n)
	}
}
func (f automationFixture) advanceBatch(t *testing.T, access RunAccess, v a.View, op string) a.View {
	t.Helper()
	key := uuid.New()
	req := a.Request{Action: op, Run: v.ID, Cursor: v.Progress.Cursor, Reason: "test"}
	for range 2 {
		_, err := RunAutomation(f.ctx, f.pool, access, key, req)
		check(t, err)
	}
	next, err := ReadAutomation(f.ctx, f.pool, access, v.ID, 0, false)
	check(t, err)
	return next
}

type batchProcess struct {
	W, P, Actor, Session, Run uuid.UUID
	Schema                    string
}

func TestAutomationBatchProcess(t *testing.T) {
	if os.Getenv("WUMODE_FOUR_ONLY") != "1" {
		t.Skip("subprocess only")
	}
	var in batchProcess
	check(t, json.NewDecoder(os.Stdin).Decode(&in))
	cfg, err := pgxpool.ParseConfig(os.Getenv("WUMODE_TEST_POSTGRES"))
	check(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = in.Schema
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	check(t, err)
	defer pool.Close()
	f := automationFixture{w: in.W, p: in.P, pool: pool, ctx: t.Context()}
	access := RunAccess{Workspace: in.W, Project: in.P, Actor: in.Actor, Session: &in.Session, Lease: time.Minute, Check: func(_ context.Context, _ *Queries, r a.Run, _ string) error {
		if r.Session == nil || *r.Session != in.Session || r.Actor != in.Actor {
			return a.Denied
		}
		return nil
	}}
	v, err := ReadAutomation(f.ctx, pool, access, in.Run, 0, false)
	check(t, err)
	for range 4 {
		v = f.advanceBatch(t, access, v, "next")
	}
}
func TestAutomationBatchRestart(t *testing.T) {
	f := setupAutomation(t)
	f.batchRecipe(t, "auto")
	access := f.caller(t)
	id := f.card(t)
	v := f.beginBatch(t, access, id)
	f.countBatch(t, id, 0)
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestAutomationBatchProcess$")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), "WUMODE_FOUR_ONLY=1")
	input, err := cmd.StdinPipe()
	check(t, err)
	check(t, cmd.Start())
	check(t, json.NewEncoder(input).Encode(batchProcess{f.w, f.p, access.Actor, *access.Session, v.ID, f.pool.Config().ConnConfig.RuntimeParams["search_path"]}))
	check(t, input.Close())
	check(t, cmd.Wait())
	f.countBatch(t, id, 4)
	reread, err := ReadAutomation(f.ctx, f.pool, access, v.ID, 0, false)
	check(t, err)
	next := f.advanceBatch(t, access, reread, "next")
	f.countBatch(t, id, 5)
	for i, item := range next.Progress.Batch.Items {
		if item.Receipt == nil || item.Ticket != v.Progress.Batch.Items[i].Ticket {
			t.Fatal(item)
		}
	}
	next = f.advanceBatch(t, access, next, "next")
	if next.Progress.Status != "succeeded" || next.Progress.Batch.Label != "added" {
		t.Fatal(next.Progress)
	}
	var count int
	check(t, f.pool.QueryRow(f.ctx, "SELECT count(DISTINCT effect_id) FROM automation_events WHERE run_id=$1", v.ID).Scan(&count))
	if count != 6 {
		t.Fatal(count)
	}
	var tags []string
	check(t, f.pool.QueryRow(f.ctx, BoardView+"SELECT ticket->'tags' FROM edits WHERE ticket_id=$3", f.w, f.p, id).Scan(&tags))
	if len(tags) != 2 || tags[0] != "original" || tags[1] != "Done" {
		t.Fatal(tags)
	}
	t.Logf("run %s fifth %s receipts %d", v.ID, next.Progress.Batch.Items[4].Ticket, count)
}
func TestAutomationBatchPolicy(t *testing.T) {
	for _, mode := range []string{"confirm", "suggest", "auto"} {
		t.Run(mode, func(t *testing.T) {
			f := setupAutomation(t)
			f.batchRecipe(t, mode)
			access := f.caller(t)
			id := f.card(t)
			v := f.beginBatch(t, access, id)
			if mode != "auto" {
				_, err := RunAutomation(f.ctx, f.pool, access, uuid.New(), a.Request{Action: "confirm", Run: v.ID, Reason: "self", Cursor: v.Progress.Cursor})
				if err == nil {
					t.Fatal("self approved")
				}
				f.countBatch(t, id, 0)
				if mode == "suggest" {
					if v.Progress.Status != "plan_ready" {
						t.Fatal(v.Progress)
					}
					return
				}
				owner := RunAccess{Workspace: f.w, Project: f.p, Actor: f.owner, Lease: time.Minute, Check: func(context.Context, *Queries, a.Run, string) error { return nil }}
				v = f.advanceBatch(t, owner, v, "confirm")
			}
			v = f.advanceBatch(t, access, v, "pause")
			f.countBatch(t, id, 0)
			v = f.advanceBatch(t, access, v, "resume")
			if mode == "confirm" {
				v = f.advanceBatch(t, access, v, "next")
				f.countBatch(t, id, 1)
				f.editLabel(t, id, 2, "changed")
				v = f.advanceBatch(t, access, v, "next")
				if v.Progress.Wait != "requirements_changed" {
					t.Fatal(v.Progress)
				}
			}
			v = f.advanceBatch(t, access, v, "cancel")
			_, err := RunAutomation(f.ctx, f.pool, access, uuid.New(), a.Request{Action: "next", Run: v.ID, Cursor: v.Progress.Cursor})
			if !errors.Is(err, a.Stale) {
				t.Fatal(err)
			}
			if mode == "auto" {
				f.countBatch(t, id, 0)
			} else {
				f.countBatch(t, id, 1)
			}
		})
	}
}
func TestAutomationBatchDevice(t *testing.T) {
	f := setupAutomation(t)
	rev := f.batchRecipe(t, "auto")
	c := f.device(t)
	enabled := true
	check(t, pgx.BeginFunc(f.ctx, f.pool, func(tx pgx.Tx) error {
		_, _, err := New(tx).SetGrant(f.ctx, Command{WorkspaceID: f.w, ProjectID: f.p, ActorID: f.owner}, DefinitionRequest{ID: f.id, Revision: rev}, AutomationGrant{Device: c.Device, Provider: "local", Model: "test", Fields: []string{"title", "prompt", "instructions", "description", "requirements", "relations", "candidates"}, Actions: []string{"load", "analyze", "lookup", "plan", "create", "label"}, Enabled: &enabled, Until: time.Now().Add(time.Hour)})
		return err
	}))
	id := f.card(t)
	f.editLabel(t, id, 2, "scope", "Planned", "Done")
	_, err := RunAutomation(f.ctx, f.pool, f.caller(t), uuid.New(), a.Request{Action: "invoke", Definition: f.id, Ticket: id})
	if !errors.Is(err, duplicateRequirement) {
		t.Fatal(err)
	}
	for _, data := range []json.RawMessage{json.RawMessage(readyAnalysis), fivePlan()} {
		c.Key = uuid.New()
		v, err := f.step(c)
		check(t, err)
		s := deviceSubmit(c, v.Assignment.Step)
		s.Request.Submission.Output = data
		_, err = f.step(s)
		check(t, err)
	}
	for range 6 {
		c.Key = uuid.New()
		_, err = f.step(c)
		check(t, err)
	}
	f.countBatch(t, id, 5)
	var label string
	check(t, f.pool.QueryRow(f.ctx, "SELECT progress->'batch'->>'label_result' FROM automation_runs WHERE ticket_id=$1", id).Scan(&label))
	if label != "unchanged" {
		t.Fatal(label)
	}
}

func TestAutomationBatchRace(t *testing.T) {
	f := setupAutomation(t)
	f.batchRecipe(t, "auto")
	access := f.caller(t)
	id := f.card(t)
	v := f.beginBatch(t, access, id)
	_, err := f.pool.Exec(f.ctx, `UPDATE board_properties SET data='{"Labels":[]}' WHERE project_id=$1`, f.p)
	check(t, err)
	v = f.advanceBatch(t, access, v, "next")
	if v.Progress.Wait != "missing_label" {
		t.Fatal(v.Progress)
	}
	f.countBatch(t, id, 0)
	_, err = f.pool.Exec(f.ctx, `UPDATE board_properties SET data='{"Labels":[{"Name":"Done"},{"Name":"Planned"}]}' WHERE project_id=$1`, f.p)
	check(t, err)
	v = f.advanceBatch(t, access, v, "retry")
	result := make(chan error, 2)
	for _, op := range []string{"cancel", "next"} {
		go func() {
			_, err := RunAutomation(f.ctx, f.pool, access, uuid.New(), a.Request{Run: v.ID, Action: op, Cursor: v.Progress.Cursor, Reason: "race"})
			result <- err
		}()
	}
	x, y := <-result, <-result
	if (x == nil) == (y == nil) {
		t.Fatal(x, y)
	}
	now, err := ReadAutomation(f.ctx, f.pool, access, v.ID, 0, false)
	check(t, err)
	if now.Progress.Status == "cancelled" {
		f.countBatch(t, id, 0)
	} else {
		f.countBatch(t, id, 1)
		f.advanceBatch(t, access, now, "cancel")
		f.countBatch(t, id, 1)
	}

	id = f.card(t)
	started := make(chan error, 1)
	go func() {
		_, err := RunAutomation(f.ctx, f.pool, access, uuid.New(), a.Request{Action: "invoke", Definition: f.id, Ticket: id})
		started <- err
	}()
	f.editLabel(t, id, 2, "scope", "Planned")
	if err := <-started; err != nil && !errors.Is(err, duplicateRequirement) {
		t.Fatal(err)
	}
	var count int
	check(t, f.pool.QueryRow(f.ctx, "SELECT count(*) FROM automation_runs WHERE ticket_id=$1", id).Scan(&count))
	if count != 1 {
		t.Fatal(count)
	}
}
