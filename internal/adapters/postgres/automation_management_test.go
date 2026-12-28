package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
)

func TestAutomationManagementTrace(t *testing.T) {
	f := setupAutomation(t)
	f.batchRecipe(t, "auto")
	caller := f.caller(t)
	parent := f.card(t)
	v := f.beginBatch(t, caller, parent)
	v = f.advanceBatch(t, caller, v, "next")
	item := v.Progress.Batch.Items[0]
	if item.Receipt == nil {
		t.Fatal("missing receipt")
	}
	cursor := v.Progress.Cursor
	for range 101 {
		for _, op := range []string{"pause", "resume"} {
			r, err := RunAutomation(f.ctx, f.pool, caller, uuid.New(), a.Request{Action: op, Run: v.ID, Cursor: cursor, Reason: "history"})
			check(t, err)
			cursor = r.Cursor
		}
	}
	first, err := ReadAutomation(f.ctx, f.pool, caller, v.ID, 0, false)
	check(t, err)
	if len(first.Events) != 200 {
		t.Fatal(len(first.Events))
	}
	last, err := ReadAutomation(f.ctx, f.pool, caller, v.ID, first.Events[199].Seq, false)
	check(t, err)
	if len(last.Events) == 0 || last.Events[len(last.Events)-1].Seq != cursor {
		t.Fatal("incomplete page")
	}
	trace, err := f.q.TicketRuns(f.ctx, f.w, f.p, item.Ticket, 0)
	check(t, err)
	for _, event := range v.Events {
		if event.Effect != nil {
			for _, key := range []string{v.ID.String(), parent.String(), event.Step, event.Effect.String()} {
				if !bytes.Contains(trace, []byte(key)) {
					t.Fatal(key, string(trace))
				}
			}
			return
		}
	}
	t.Fatal("no child effect")
}

func TestAutomationManagementSupplement(t *testing.T) {
	f := setupAutomation(t)
	f.planning(t)
	caller := f.caller(t)
	parent := f.card(t)
	r, err := RunAutomation(f.ctx, f.pool, caller, uuid.New(), a.Request{Action: "invoke", Definition: f.id, Ticket: parent})
	check(t, err)
	v, err := ReadAutomation(f.ctx, f.pool, caller, r.ID, 0, true)
	check(t, err)
	r, err = RunAutomation(f.ctx, f.pool, caller, uuid.New(), a.Request{Action: "submit", Run: r.ID, Submission: &a.Submission{Step: v.Progress.Assignment.Step, Output: json.RawMessage(`{"ready":false,"missing":["format"],"reason":"clarify"}`)}})
	check(t, err)
	owner := RunAccess{Workspace: f.w, Project: f.p, Actor: f.owner, Lease: time.Minute, Check: func(context.Context, *Queries, a.Run, string) error { return nil }}
	r, err = RunAutomation(f.ctx, f.pool, owner, uuid.New(), a.Request{Action: "supplement", Run: r.ID, Cursor: r.Cursor, Reason: "CSV"})
	check(t, err)
	v, err = ReadAutomation(f.ctx, f.pool, owner, r.ID, 0, false)
	check(t, err)
	if r.Status != "ready_ai" || v.Progress.Assignment != nil || len(v.Prompt) > 0 {
		t.Fatal("unexpected reassignment")
	}
	_, err = RunAutomation(f.ctx, f.pool, caller, uuid.New(), a.Request{Action: "next", Run: r.ID, Cursor: r.Cursor})
	check(t, err)
	v, err = ReadAutomation(f.ctx, f.pool, caller, r.ID, 0, true)
	check(t, err)
	if v.Progress.Assignment == nil || !bytes.Contains(v.Context, []byte(`"supplement":"CSV"`)) {
		t.Fatal("missing supplement")
	}
}
