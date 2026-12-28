package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

type localReceiver struct {
	project        uuid.UUID
	posts, queries int
	key            uuid.UUID
	answer         string
}

func (r *localReceiver) Allows(p uuid.UUID, channel string) bool {
	return r.project == p && channel == "local"
}
func (r *localReceiver) Exchange(ctx context.Context, n a.Notice, send bool) (string, string) {
	if send {
		r.posts++
		r.key = n.Key
		return "uncertain", ""
	}
	if n.Key != r.key {
		panic("different delivery key")
	}
	r.queries++
	return r.answer, uuid.NewString()
}
func TestAutomationNotice(t *testing.T) {
	f := setupAutomation(t)
	f.noticeRecipe(t)
	access := f.caller(t)
	id := f.card(t)
	v := f.beginBatch(t, access, id)
	// Exit after four and pick up the same immutable identities.
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestAutomationBatchProcess$")
	cmd.Env = append(os.Environ(), "WUMODE_FOUR_ONLY=1")
	data, _ := json.Marshal(batchProcess{f.w, f.p, access.Actor, *access.Session, v.ID, f.pool.Config().ConnConfig.RuntimeParams["search_path"]})
	cmd.Stdin = strings.NewReader(string(data))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	f.countBatch(t, id, 4)
	v, err := ReadAutomation(f.ctx, f.pool, access, v.ID, 0, false)
	check(t, err)
	v = f.advanceBatch(t, access, v, "next")
	f.countBatch(t, id, 5)
	v = f.advanceBatch(t, access, v, "next")
	v, err = ReadAutomation(f.ctx, f.pool, access, v.ID, 0, true)
	check(t, err)
	if v.Title != "" || v.Description != "" || strings.Contains(string(v.Context), "Build") || v.Progress.Assignment.ID != "summary" {
		t.Fatal(string(v.Context))
	}
	req := a.Request{Run: v.ID, Action: "submit", Submission: &a.Submission{Step: v.Progress.Assignment.Step, Output: json.RawMessage(`{"created":7,"skipped":0,"unconfirmed":0}`)}}
	_, err = RunAutomation(f.ctx, f.pool, access, uuid.New(), req)
	if !errors.Is(err, a.Fault("invalid_output.summary")) {
		t.Fatal(err)
	}
	req.Submission.Output = json.RawMessage(`{"created":5,"skipped":0,"unconfirmed":0}`)
	key := uuid.New()
	submit := func() {
		receipt, err := RunAutomation(f.ctx, f.pool, access, key, req)
		check(t, err)
		if receipt.Status != "queued" {
			t.Fatal(receipt)
		}
	}
	submit()
	read := func() a.View {
		v, err := ReadAutomation(f.ctx, f.pool, access, v.ID, 0, false)
		check(t, err)
		return v
	}
	v = read()
	for i, fact := range v.Progress.Notice.Items {
		if !strings.HasSuffix(fact.Link, v.Progress.Batch.Items[i].Ticket.String()) {
			t.Fatal(fact)
		}
	}
	r := &localReceiver{}
	deliver := func() error { _, err := DeliverNotice(f.ctx, f.pool, access, nil, v.ID, r); return err }
	if err = deliver(); !errors.Is(err, a.Fault("channel_unavailable")) {
		t.Fatal(err)
	}
	if r.posts != 0 {
		t.Fatal(r)
	}
	r.project = f.p
	check(t, deliver())
	submit()
	check(t, deliver())
	if read().Progress.Status != "uncertain" || r.posts != 1 || r.queries != 2 {
		t.Fatal(r)
	}
	r.answer = "accepted"
	check(t, deliver())
	v = read()
	if v.Progress.Status != "accepted" {
		t.Fatal(v.Progress)
	}
	f.advanceBatch(t, access, v, "cancel")
	r.answer = "confirmed"
	check(t, deliver())
	check(t, deliver())
	v = read()
	if v.Progress.Status != "cancelled" || v.Progress.Notice.State != "confirmed" || r.posts != 1 {
		t.Fatal(v.Progress, r)
	}
	t.Logf("run %s created=5 post=%d receipt lookups=%d confirmed after cancel", v.ID, r.posts, r.queries)
}

func (f automationFixture) noticeRecipe(t *testing.T) uuid.UUID {
	f.recipe.Projects = map[string]a.Mapping{f.p.String(): {Mode: "auto", MaxChildren: 5, OnLabel: "Planned", Channel: "local"}}
	f.recipe.Steps = append(f.recipe.Steps[:2], a.Operation{ID: "similar", Kind: "lookup", Input: "judge"}, a.Operation{ID: "propose", Kind: "plan", Input: "similar", Prompt: f.prompt}, a.Operation{ID: "children", Kind: "create", Input: "propose"}, a.Operation{ID: "tag", Kind: "label", Input: "children"}, a.Operation{ID: "summary", Kind: "summary", Input: "tag", Prompt: f.prompt}, a.Operation{ID: "notify", Kind: "notify", Input: "summary"})
	f.definition(t, "draft", 0, uuid.Nil, "")
	rev := f.publish(t, 1).Revision
	f.activate(t, rev)
	return rev
}

func TestAutomationNoticeDevice(t *testing.T) {
	f := setupAutomation(t)
	rev := f.noticeRecipe(t)
	c := f.device(t)
	enabled := true
	check(t, pgx.BeginFunc(f.ctx, f.pool, func(tx pgx.Tx) error {
		_, _, err := New(tx).SetGrant(f.ctx, Command{WorkspaceID: f.w, ProjectID: f.p, ActorID: f.owner}, DefinitionRequest{ID: f.id, Revision: rev}, AutomationGrant{Device: c.Device, Provider: "local", Model: "test", Fields: []string{"title", "prompt", "instructions", "description", "requirements", "relations", "candidates", "outcomes"}, Actions: []string{"load", "analyze", "lookup", "plan", "create", "label", "summary", "notify"}, Enabled: &enabled, Until: time.Now().Add(time.Hour)})
		return err
	}))
	f.writeTask(t, BoardEdit{ID: uuid.New(), Title: "Build part 2", Tags: []string{}})
	id := f.card(t)
	f.editLabel(t, id, 2, "private", "Planned")
	claim := func() DeviceReply { c.Key = uuid.New(); v, err := f.step(c); check(t, err); return v }
	for _, data := range []json.RawMessage{json.RawMessage(readyAnalysis), fivePlan()} {
		v := claim()
		s := deviceSubmit(c, v.Assignment.Step)
		s.Request.Submission.Output = data
		_, err := f.step(s)
		check(t, err)
	}
	for range 5 {
		claim()
	}
	v := claim()
	if v.Assignment == nil || v.Assignment.ID != "summary" || v.Title != "" || v.Description != "" || !strings.Contains(string(v.Context), "skipped") {
		t.Fatal(v)
	}
	s := deviceSubmit(c, v.Assignment.Step)
	s.Request.Submission.Output = json.RawMessage(`{"created":4,"skipped":1,"unconfirmed":0}`)
	_, err := f.step(s)
	check(t, err)
	queued := claim()
	if !queued.Idle || queued.QueuedNotice != v.Assignment.Run {
		t.Fatal(queued)
	}
	target := &localReceiver{project: f.p, answer: "confirmed"}
	run := RunAccess{Workspace: f.w, Project: f.p, Device: c.Device}
	got, err := DeliverNotice(f.ctx, f.pool, run, &c, queued.QueuedNotice, target)
	check(t, err)
	if got.Status != "succeeded" || target.posts != 1 {
		t.Fatal(got)
	}
	f.countBatch(t, id, 4)
}
