package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
	"strings"
	"testing"
	"time"
)

func (f automationFixture) planning(t *testing.T) uuid.UUID {
	f.recipe.Steps = append(f.recipe.Steps[:2], a.Operation{ID: "similar", Kind: "lookup", Input: "judge"}, a.Operation{ID: "propose", Kind: "plan", Input: "similar", Prompt: f.prompt})
	f.recipe.Projects[f.p.String()] = a.Mapping{OnLabel: "Planned", OnCreate: true}
	f.definition(t, "draft", 0, uuid.Nil, "")
	rev := f.publish(t, 1).Revision
	f.activate(t, rev)
	return rev
}
func (f automationFixture) writeTask(t *testing.T, e BoardEdit) {
	t.Helper()
	e.Project = f.p
	e.Request = uuid.New()
	if e.Version == 0 {
		e.Version = 1
		e.Create = true
		check(t, f.q.CaptureBoardTask(f.ctx, f.w, f.owner, e))
	}
	data, _ := json.Marshal(e)
	_, _, err := ExecuteOnce(f.ctx, f.pool, Command{WorkspaceID: f.w, ProjectID: f.p, ActorID: f.owner, Key: e.Request, Operation: "POST /app/board/edit/" + e.ID.String(), Payload: data}, func(ctx context.Context, q *Queries) (Reply, []Message, error) { return q.ApplyBoardEdit(ctx, f.w, e) })
	check(t, err)
}

const readyAnalysis = `{"ready":true,"missing":[],"reason":"complete"}`
const planOutput = `{"items":[{"title":"Build reader","acceptance":["reads CSV"],"duplicate_reason":"new work"}]}`

func TestAutomationPlanning(t *testing.T) {
	f := setupAutomation(t)
	f.recipe.Exclusive = "breakdown"
	f.planning(t)
	_, err := f.q.CreateDocument(f.ctx, CreateDocumentParams{WorkspaceID: f.w, ProjectID: f.p, ID: f.p, Kind: "instruction", Body: "Use CSV"})
	check(t, err)
	_, err = f.q.Publish(f.ctx, PublishParams{WorkspaceID: f.w, ProjectID: f.p, ID: f.p, RowVersion: 1, ActorID: f.owner, ChangeNote: "first"})
	check(t, err)
	parent := f.card(t)
	card := BoardEdit{ID: uuid.New(), Title: "Export data", Description: "needs details", Tags: []string{}, Move: true, Parent: &parent}
	f.writeTask(t, card)
	child := uuid.New()
	f.writeTask(t, BoardEdit{ID: child, Title: "Export tests", Description: "private child detail", Tags: []string{}, Move: true, Parent: &card.ID})
	other := f
	other.p = f.b
	other.writeTask(t, BoardEdit{ID: uuid.New(), Title: "Export private project", Tags: []string{}})
	candidate := uuid.New()
	f.writeTask(t, BoardEdit{ID: candidate, Title: "Export preview", Description: "private content", Tags: []string{}})
	access := f.caller(t)
	call := func(req a.Request) a.View {
		t.Helper()
		receipt, err := RunAutomation(f.ctx, f.pool, access, uuid.New(), req)
		check(t, err)
		v, err := ReadAutomation(f.ctx, f.pool, access, receipt.ID, 0, true)
		check(t, err)
		return v
	}
	v := call(a.Request{Action: "invoke", Definition: f.id, Ticket: card.ID})
	submit := func(raw string) a.Request {
		return a.Request{Action: "submit", Run: v.ID, Submission: &a.Submission{Step: v.Progress.Assignment.Step, Output: json.RawMessage(raw)}}
	}
	retry := func() a.View {
		return call(a.Request{Action: "retry", Run: v.ID, Cursor: v.Progress.Cursor, Reason: "updated"})
	}
	meta := v.Progress.Planning
	if meta.TaskVersion == 0 || meta.Parent == nil || *meta.Parent != parent || len(meta.Children) != 1 || meta.Children[0].ID != child || meta.InstructionRevision != 1 || !strings.Contains(string(v.Context), "Use CSV") {
		t.Fatal(string(v.Context), meta)
	}
	v = call(submit(`{"ready":false,"missing":["format"],"reason":"clarify"}`))
	if v.Progress.Status != "needs_input" {
		t.Fatal(v.Progress)
	}
	card.Move = false
	card.Parent = nil
	card.Version = 2
	card.Description = "all rows in CSV"
	f.writeTask(t, card)
	// A retry cannot take the revised requirement from a newer run.
	newer := call(a.Request{Action: "invoke", Definition: f.id, Ticket: card.ID})
	_, err = RunAutomation(f.ctx, f.pool, access, uuid.New(), a.Request{Action: "retry", Run: v.ID, Cursor: v.Progress.Cursor, Reason: "updated"})
	if !errors.Is(err, duplicateRequirement) {
		t.Fatal(err)
	}
	call(a.Request{Action: "cancel", Run: newer.ID, Cursor: newer.Progress.Cursor, Reason: "continue original"})
	v = retry()
	if v.Description != card.Description {
		t.Fatal(v.Description)
	}
	v = call(submit(readyAnalysis))
	if v.Progress.Assignment.ID != "propose" || !strings.Contains(string(v.OutputSchema), "duplicate_reason") || len(v.Progress.Planning.Candidates) != 1 || v.Progress.Planning.Candidates[0].ID != candidate || strings.Contains(string(v.Context), "private") {
		t.Fatal(string(v.Context))
	}
	for _, bad := range []string{`{"items":[]}`, `{"items":[],"action":"create"}`, strings.Replace(planOutput, `"title":`, `"project_id":"other","title":`, 1)} {
		_, err = RunAutomation(f.ctx, f.pool, access, uuid.New(), submit(bad))
		var fault a.Fault
		if !errors.As(err, &fault) || !strings.HasPrefix(fault.Error(), "invalid_output.") {
			t.Fatal(err)
		}
	}
	card.Version = 3
	card.Plan = &BoardPlan{Type: "general", Criteria: []string{"include a header"}}
	f.writeTask(t, card)
	v = call(submit(planOutput))
	if v.Progress.Status != "needs_input" || !strings.Contains(string(v.Events[len(v.Events)-1].Detail), "include a header") {
		t.Fatal(v.Progress, string(v.Events[len(v.Events)-1].Detail))
	}
	v = retry()
	if v.Progress.Assignment.ID != "judge" || !strings.Contains(string(v.Context), "include a header") {
		t.Fatal(string(v.Context))
	}
	v = call(submit(readyAnalysis))
	f.writeTask(t, BoardEdit{ID: uuid.New(), Title: "Export sample", Tags: []string{}})
	v = call(submit(planOutput))
	if v.Progress.Wait != "requirements_changed" {
		t.Fatal(v.Progress)
	}
	v = retry()
	if v.Progress.Assignment.ID != "propose" || len(v.Progress.Planning.Candidates) != 2 {
		t.Fatal(v.Progress)
	}
	card.Version = 4
	card.Plan = nil
	card.Tags = []string{"presentation"}
	f.writeTask(t, card)
	v = call(submit(planOutput))
	if v.Progress.Status != "plan_ready" || v.Progress.Planning.Plan == nil || len(v.Progress.Planning.Children) != 1 {
		t.Fatal(v.Progress)
	}
	log, _ := json.Marshal(v.Events)
	if !strings.Contains(string(log), "unrelated_change") || !strings.Contains(string(log), "clarify") {
		t.Fatal("missing history")
	}
	var n int
	check(t, f.pool.QueryRow(f.ctx, BoardView+"SELECT count(*) FROM board_links WHERE parent_ticket_id=$3", f.w, f.p, card.ID).Scan(&n))
	if n != 1 {
		t.Fatal("created cards")
	}
}

func TestAutomationPlanningDevice(t *testing.T) {
	f := setupAutomation(t)
	rev := f.planning(t)
	c := f.device(t)
	if err := f.grant(t, rev, c.Device, 0, true, false); !errors.Is(err, ErrInvalidCommand) {
		t.Fatal(err)
	}
	enabled := true
	check(t, pgx.BeginFunc(f.ctx, f.pool, func(tx pgx.Tx) error {
		_, _, err := New(tx).SetGrant(f.ctx, Command{WorkspaceID: f.w, ProjectID: f.p, ActorID: f.owner}, DefinitionRequest{ID: f.id, Revision: rev}, AutomationGrant{Device: c.Device, Provider: "local", Model: "test", Fields: []string{"title", "prompt", "instructions", "description", "requirements", "relations", "candidates"}, Actions: []string{"load", "analyze", "lookup", "plan"}, Enabled: &enabled, Until: time.Now().Add(time.Hour)})
		return err
	}))
	id := uuid.New()
	f.editLabel(t, id, 1, "first", "Planned")
	v, err := f.step(c)
	check(t, err)
	if v.Assignment == nil || v.Assignment.ID != "judge" {
		t.Fatal(v)
	}
	missing := deviceSubmit(c, v.Assignment.Step)
	missing.Request.Submission.Output = json.RawMessage(`{"ready":false,"missing":["format"],"reason":"clarify"}`)
	v, err = f.step(missing)
	check(t, err)
	if !v.Accepted || v.Status != "needs_input" {
		t.Fatal(v)
	}
	owner := RunAccess{Workspace: f.w, Project: f.p, Actor: f.owner, Lease: time.Minute, Check: func(context.Context, *Queries, a.Run, string) error { return nil }}
	prior, err := ReadAutomation(f.ctx, f.pool, owner, missing.Request.Run, 0, false)
	check(t, err)
	f.editLabel(t, id, 2, "CSV", "Planned")
	_, err = RunAutomation(f.ctx, f.pool, owner, uuid.New(), a.Request{Run: prior.ID, Action: "retry", Cursor: prior.Progress.Cursor, Reason: "format supplied"})
	check(t, err)
	c.Key = uuid.New()
	v, err = f.step(c)
	check(t, err)
	if v.Assignment == nil || v.Assignment.ID != "judge" || v.Description != "CSV" {
		t.Fatal(v)
	}
	v, err = f.step(deviceSubmit(c, v.Assignment.Step))
	check(t, err)
	if v.Status != "waiting_device" {
		t.Fatal(v)
	}
	c.Key = uuid.New()
	v, err = f.step(c)
	check(t, err)
	if v.Assignment == nil || v.Assignment.ID != "propose" || !strings.Contains(string(v.OutputSchema), "duplicate_reason") {
		t.Fatal(v)
	}
	s := deviceSubmit(c, v.Assignment.Step)
	s.Request.Submission.Output = json.RawMessage(planOutput)
	v, err = f.step(s)
	check(t, err)
	if !v.Accepted || v.Status != "plan_ready" {
		t.Fatal(v)
	}
}

func TestAutomationPlanningGuards(t *testing.T) {
	f := setupAutomation(t)
	f.planning(t)
	access := f.caller(t)
	_, err := f.q.CreateDocument(f.ctx, CreateDocumentParams{WorkspaceID: f.w, ProjectID: f.p, ID: f.p, Kind: "instruction", Body: "Original"})
	check(t, err)
	publish := func(v int64) {
		_, err := f.q.Publish(f.ctx, PublishParams{WorkspaceID: f.w, ProjectID: f.p, ID: f.p, RowVersion: v, ActorID: f.owner, ChangeNote: "update"})
		check(t, err)
	}
	publish(1)
	start := func(id uuid.UUID) a.Request {
		r, err := RunAutomation(f.ctx, f.pool, access, uuid.New(), a.Request{Action: "invoke", Definition: f.id, Ticket: id})
		check(t, err)
		run, err := ReadAutomation(f.ctx, f.pool, access, r.ID, 0, true)
		check(t, err)
		return a.Request{Action: "submit", Run: r.ID, Submission: &a.Submission{Step: run.Progress.Assignment.Step, Output: json.RawMessage(readyAnalysis)}}
	}
	blocked := func(req a.Request, field string) {
		t.Helper()
		r, err := RunAutomation(f.ctx, f.pool, access, uuid.New(), req)
		check(t, err)
		run, err := ReadAutomation(f.ctx, f.pool, access, r.ID, 0, false)
		check(t, err)
		last := string(run.Events[len(run.Events)-1].Detail)
		if r.Status != "needs_input" || run.Progress.Assignment != nil || run.Progress.Planning.Analysis != nil || !strings.Contains(last, field) {
			t.Fatal(run.Progress, last)
		}
	}
	req := start(f.card(t))
	denied := access
	denied.Check = func(context.Context, *Queries, a.Run, string) error { return a.Denied }
	_, err = RunAutomation(f.ctx, f.pool, denied, uuid.New(), req)
	if !errors.Is(err, a.Denied) {
		t.Fatal(err)
	}
	_, err = f.q.SaveDraft(f.ctx, SaveDraftParams{WorkspaceID: f.w, ProjectID: f.p, ID: f.p, RowVersion: 2, Body: "Changed"})
	check(t, err)
	publish(3)
	blocked(req, "instruction_revision")
	id := f.card(t)
	req = start(id)
	archive := true
	f.writeTask(t, BoardEdit{ID: id, Version: 2, Title: "需求", Description: "scope", Tags: []string{}, State: "cancelled", Archived: &archive})
	blocked(req, "parent_unavailable")
}
