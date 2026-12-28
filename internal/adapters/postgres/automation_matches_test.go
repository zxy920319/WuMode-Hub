package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"testing"
)

func (f automationFixture) editLabel(t *testing.T, id uuid.UUID, version int64, desc string, tags ...string) {
	t.Helper()
	e := BoardEdit{Project: f.p, ID: id, Title: "需求", Description: desc, Tags: tags, Version: version, Create: version == 1, Request: uuid.New()}
	if e.Create {
		check(t, f.q.CaptureBoardTask(f.ctx, f.w, f.owner, e))
	}
	data, _ := json.Marshal(e)
	cmd := Command{WorkspaceID: f.w, ProjectID: f.p, ActorID: f.owner, Key: e.Request, Operation: "POST /app/board/edit/" + id.String(), Payload: data}
	for i := 0; i < 2; i++ {
		_, replay, err := ExecuteOnce(f.ctx, f.pool, cmd, func(ctx context.Context, q *Queries) (Reply, []Message, error) { return q.ApplyBoardEdit(ctx, f.w, e) })
		check(t, err)
		if replay != (i == 1) {
			t.Fatal("receipt replay")
		}
	}
}
func (f automationFixture) matches(t *testing.T, id uuid.UUID, n int) []struct {
	Decision, Origin string
	Path             []uuid.UUID
} {
	t.Helper()
	raw, err := f.q.TicketMatches(f.ctx, f.w, f.p, id, 0)
	check(t, err)
	var data []struct {
		Decision, Origin string
		Path             []uuid.UUID
	}
	check(t, json.Unmarshal(raw, &data))
	if len(data) != n {
		t.Fatalf("expected %d, got %s", n, raw)
	}
	return data
}
func TestAutomationMatch(t *testing.T) {
	f := setupAutomation(t)
	f.recipe.Exclusive = "breakdown"
	f.recipe.Projects[f.p.String()] = a.Mapping{OnLabel: "Planned"}
	f.definition(t, "draft", 0, uuid.Nil, "")
	rev := f.publish(t, 1).Revision
	f.activate(t, rev)
	id := uuid.New()
	f.editLabel(t, id, 1, "first", "Planned")
	f.editLabel(t, id, 2, "first", "Planned")
	f.matches(t, id, 0)
	f.editLabel(t, id, 3, "first")
	f.editLabel(t, id, 4, "first", "Planned")
	f.editLabel(t, id, 5, "first", "Planned")
	access := f.caller(t)
	_, err := RunAutomation(f.ctx, f.pool, access, uuid.New(), a.Request{Action: "invoke", Definition: f.id, Ticket: id})
	if !errors.Is(err, duplicateRequirement) {
		t.Fatal("double admission", err)
	}
	f.editLabel(t, id, 6, "first")
	f.editLabel(t, id, 7, "first", "Planned")
	if f.matches(t, id, 2)[0].Decision != string(duplicateRequirement) {
		t.Fatal("rearm")
	}
	f.editLabel(t, id, 8, "second")
	f.editLabel(t, id, 9, "second", "Planned")
	if f.matches(t, id, 3)[0].Decision != "matched" {
		t.Fatal("new requirement")
	}
	f.definition(t, "disable", 3, uuid.Nil, "")
	f.editLabel(t, id, 10, "third")
	f.editLabel(t, id, 11, "third", "Planned")
	f.matches(t, id, 3)
	var n int
	check(t, f.pool.QueryRow(f.ctx, "SELECT count(*) FROM automation_runs WHERE revision_id=$1", rev).Scan(&n))
	if n != 2 {
		t.Fatal(n)
	}
}
func TestAutomationInitialAndRemote(t *testing.T) {
	f := setupAutomation(t)
	f.recipe.Projects[f.p.String()] = a.Mapping{OnLabel: "Done", OnCreate: true}
	f.recipe.Steps = []a.Operation{{Kind: "load", ID: "data"}, {Kind: "label", ID: "mark", Input: "data"}}
	f.definition(t, "draft", 0, uuid.Nil, "")
	f.activate(t, f.publish(t, 1).Revision)
	id := uuid.New()
	f.editLabel(t, id, 1, "first", "Done")
	if f.matches(t, id, 1)[0].Origin != "web" {
		t.Fatal("create")
	}
	access := f.caller(t)
	id = f.card(t)
	raw, _ := json.Marshal(BoardEdit{Title: "需求", Description: "scope", Tags: []string{"Done"}})
	req := remote.Request{Kind: "task", Project: f.p, Key: uuid.New(), Object: id, Version: 2, Task: raw}
	payload, _ := json.Marshal(req)
	cmd := Command{WorkspaceID: f.w, ProjectID: f.p, ActorID: access.Actor, SessionID: access.Session, Key: req.Key, Operation: "POST /remote/v1/manage/task/" + id.String(), Payload: payload}
	_, _, err := ExecuteOnce(f.ctx, f.pool, cmd, func(ctx context.Context, q *Queries) (Reply, []Message, error) { return q.ManageProject(ctx, cmd, req) })
	check(t, err)
	if f.matches(t, id, 1)[0].Origin != "remote" {
		t.Fatal("remote")
	}
	id = f.card(t)
	_, err = RunAutomation(f.ctx, f.pool, access, uuid.New(), a.Request{Action: "invoke", Definition: f.id, Ticket: id})
	check(t, err)
	m := f.matches(t, id, 1)[0]
	if m.Decision != "cycle" || m.Origin != "automation" || len(m.Path) != 2 {
		t.Fatal(m)
	}
}

// Drive a second effect through the same receipt path without granting an
// unattended device. The device transport is tested separately.
func TestAutomationChain(t *testing.T) {
	f := setupAutomation(t)
	f.recipe.Steps = []a.Operation{{Kind: "load", ID: "data"}, {Kind: "label", ID: "mark", Input: "data"}}
	f.recipe.Projects[f.p.String()] = a.Mapping{OnLabel: "Planned"}
	f.definition(t, "draft", 0, uuid.Nil, "")
	f.activate(t, f.publish(t, 1).Revision)
	first := f.id
	f.id = uuid.New()
	f.recipe.Projects[f.p.String()] = a.Mapping{OnLabel: "Done", Label: "Planned"}
	f.definition(t, "draft", 0, uuid.Nil, "")
	f.activate(t, f.publish(t, 1).Revision)
	id := f.card(t)
	access := f.caller(t)
	_, err := RunAutomation(f.ctx, f.pool, access, uuid.New(), a.Request{Action: "invoke", Definition: first, Ticket: id})
	check(t, err)
	var parent uuid.UUID
	check(t, f.pool.QueryRow(f.ctx, "SELECT id FROM automation_runs WHERE definition_id=$1", f.id).Scan(&parent))
	tx, err := f.pool.Begin(f.ctx)
	check(t, err)
	defer tx.Rollback(f.ctx)
	_, err = New(tx).commitRunEdit(f.ctx, access, BoardEdit{Project: f.p, ID: id, Title: "需求", Description: "scope", Tags: []string{"original", "Done", "Planned"}, Version: 3, Request: uuid.New()}, parent)
	check(t, err)
	check(t, tx.Commit(f.ctx))
	m := f.matches(t, id, 2)[0]
	if m.Decision != "cycle" || len(m.Path) != 3 || m.Path[0] != first || m.Path[1] != f.id || m.Path[2] != first {
		t.Fatal(m)
	}
}

func TestAutomationFanout(t *testing.T) {
	f := setupAutomation(t)
	f.recipe.Projects[f.p.String()] = a.Mapping{OnLabel: "Done", OnCreate: true}
	for range 17 {
		f.id = uuid.New()
		f.definition(t, "draft", 0, uuid.Nil, "")
		f.activate(t, f.publish(t, 1).Revision)
	}
	id := uuid.New()
	f.editLabel(t, id, 1, "first", "Done")
	var denied int
	for _, m := range f.matches(t, id, 17) {
		if m.Decision == "fanout_limit" {
			denied++
		}
	}
	if denied != 1 {
		t.Fatal(denied)
	}
}
