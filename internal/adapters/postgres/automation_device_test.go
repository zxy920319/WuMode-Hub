package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
	"testing"
	"time"
)

func (f automationFixture) device(t *testing.T) DeviceCall {
	t.Helper()
	c := DeviceCall{Workspace: f.w, Project: f.p, Device: uuid.New(), Instance: uuid.New(), Lease: uuid.New(), Key: uuid.New(), Generation: 1, Action: "claim", Request: a.Request{Action: "claim"}}
	_, err := f.pool.Exec(f.ctx, `INSERT INTO assistant_devices(workspace_id,project_id,device_id,instance_id,lease_id,generation,approved_by,expires_at,automation_provider,model,fingerprint)
 VALUES($1,$2,$3,$4,$5,1,$6,clock_timestamp()+interval '10 minutes','local','test',sha256(uuid_send($3)))`, f.w, f.p, c.Device, c.Instance, c.Lease, f.owner)
	check(t, err)
	return c
}

func (f automationFixture) step(c DeviceCall) (out DeviceReply, err error) {
	err = pgx.BeginFunc(f.ctx, f.pool, func(tx pgx.Tx) error {
		var e error
		out, e = New(tx).DeviceStep(f.ctx, c)
		return e
	})
	return
}
func (f automationFixture) grant(t *testing.T, rev, device uuid.UUID, version int64, enabled, transfer bool) error {
	t.Helper()
	return pgx.BeginFunc(f.ctx, f.pool, func(tx pgx.Tx) error {
		_, _, e := New(tx).SetGrant(f.ctx, Command{WorkspaceID: f.w, ProjectID: f.p, ActorID: f.owner}, DefinitionRequest{ID: f.id, Revision: rev, Version: version}, AutomationGrant{Device: device, Provider: "local", Model: "test", Fields: []string{"prompt", "title"}, Actions: []string{"load", "analyze", "label"}, Until: time.Now().Add(time.Hour), Enabled: &enabled, Transfer: transfer})
		return e
	})
}
func deviceSubmit(c DeviceCall, step a.Step) DeviceCall {
	c.Key = uuid.New()
	c.Action = "submit"
	c.Request = a.Request{Run: step.Run, Action: "submit", Submission: &a.Submission{Step: step, Output: json.RawMessage(`{"ready":true,"missing":[],"reason":"ok"}`)}}
	return c
}
func TestAutomationDevice(t *testing.T) {
	f := setupAutomation(t)
	f.recipe.Projects[f.p.String()] = a.Mapping{OnLabel: "Planned", OnCreate: true}
	f.definition(t, "draft", 0, uuid.Nil, "")
	rev := f.publish(t, 1).Revision
	f.activate(t, rev)
	a1, a2 := f.device(t), f.device(t)
	id := uuid.New()
	f.editLabel(t, id, 1, "not shared", "Planned")
	v, err := f.step(a1)
	check(t, err)
	if !v.Idle || v.Title != "" {
		t.Fatal(v)
	}
	check(t, f.grant(t, rev, a1.Device, 0, true, true))
	type result struct {
		DeviceReply
		err  error
		call DeviceCall
	}
	results := make(chan result, 2)
	for range 2 {
		c := a1
		c.Key = uuid.New()
		go func() { v, err := f.step(c); results <- result{v, err, c} }()
	}
	x, y := <-results, <-results
	check(t, x.err)
	check(t, y.err)
	if x.Idle {
		x, y = y, x
	}
	if !y.Idle || x.Assignment == nil || x.Title != "需求" || x.Description != "" || len(x.Prompt) != 1 {
		t.Fatal(x, y)
	}
	v, err = f.step(x.call)
	check(t, err)
	if v.Assignment.Lease != x.Assignment.Lease {
		t.Fatal("lost claim receipt")
	}
	old := deviceSubmit(a1, x.Assignment.Step)
	if err = f.grant(t, rev, a2.Device, 1, true, false); !errors.Is(err, ErrInvalidCommand) {
		t.Fatal(err)
	}
	check(t, f.grant(t, rev, a2.Device, 1, true, true))
	if _, err = f.step(old); !errors.Is(err, a.Denied) {
		t.Fatal(err)
	}
	if _, err = f.step(x.call); !errors.Is(err, a.Denied) {
		t.Fatal("claim replay", err)
	}
	v, err = f.step(a2)
	check(t, err)
	if v.Assignment == nil || v.Assignment.Generation <= x.Assignment.Generation {
		t.Fatal(v)
	}
	b := deviceSubmit(a2, v.Assignment.Step)
	renew := b
	renew.Action = "renew"
	renew.Request.Action = "renew"
	renew.Key = uuid.New()
	renewed, err := f.step(renew)
	check(t, err)
	if !renewed.Assignment.Expires.After(v.Assignment.Expires) {
		t.Fatal("renewal")
	}
	bad := deviceSubmit(a2, v.Assignment.Step)
	bad.Request.Submission.Output = json.RawMessage(`{"ready":true,"missing":[],"reason":"ok","action":"write"}`)
	if _, err = f.step(bad); !errors.Is(err, a.Fault("invalid_output.output")) {
		t.Fatal(err)
	}
	v, err = f.step(b)
	check(t, err)
	if !v.Accepted || v.Status != "succeeded" {
		t.Fatal(v)
	}
	checkReceipt := b
	checkReceipt.Action = "reconcile"
	checkReceipt.Request = a.Request{Action: "reconcile", Run: b.Request.Run}
	v, err = f.step(checkReceipt)
	check(t, err)
	if !v.Accepted {
		t.Fatal(v)
	}
	_, err = f.step(b)
	check(t, err)
	var count int
	check(t, f.pool.QueryRow(f.ctx, BoardView+`SELECT count(*) FROM edits WHERE ticket_id=$3 AND (ticket->'tags')::jsonb='["Planned","Done"]'::jsonb`, f.w, f.p, id).Scan(&count))
	if count != 1 {
		t.Fatal("board effect")
	}
	check(t, f.grant(t, rev, a2.Device, 2, false, false))
	if _, err = f.step(b); !errors.Is(err, a.Denied) {
		t.Fatal("revoked replay", err)
	}
	if _, err = f.step(checkReceipt); !errors.Is(err, a.Denied) {
		t.Fatal("revoked reconcile", err)
	}
}
func TestAutomationExpiry(t *testing.T) {
	f := setupAutomation(t)
	f.recipe.Projects[f.p.String()] = a.Mapping{OnLabel: "Planned", OnCreate: true}
	f.definition(t, "draft", 0, uuid.Nil, "")
	rev := f.publish(t, 1).Revision
	f.activate(t, rev)
	c := f.device(t)
	check(t, f.grant(t, rev, c.Device, 0, true, false))
	f.editLabel(t, uuid.New(), 1, "first", "Planned")
	set := func(sql string) { _, err := f.pool.Exec(f.ctx, sql); check(t, err) }
	set("UPDATE assistant_devices SET automation_provider=''")
	if _, err := f.step(c); !errors.Is(err, a.Denied) {
		t.Fatal("old client", err)
	}
	set("UPDATE assistant_devices SET automation_provider='local',model='other'")
	if v, err := f.step(c); err != nil || !v.Idle {
		t.Fatal("model", v, err)
	}
	set("UPDATE assistant_devices SET model='test'")
	v, err := f.step(c)
	check(t, err)
	old := deviceSubmit(c, v.Assignment.Step)
	assertWait := func(reason string) {
		t.Helper()
		got, e := ReadAutomation(f.ctx, f.pool, RunAccess{Workspace: f.w, Project: f.p, Actor: f.owner, Check: func(context.Context, *Queries, a.Run, string) error { return nil }}, old.Request.Run, 0, false)
		check(t, e)
		if got.Progress.Wait != reason || got.Description != "" {
			t.Fatal(got.Progress.Wait, reason)
		}
	}
	set(`UPDATE automation_runs SET progress=jsonb_set(progress,'{assignment,expires_at}',to_jsonb(now()-interval '2 min'))`)
	assertWait("step_expired")
	if _, err = f.step(old); !errors.Is(err, a.Stale) {
		t.Fatal("step", err)
	}
	c.Key = uuid.New()
	v, err = f.step(c)
	check(t, err)
	if v.Assignment.Generation <= old.Request.Submission.Generation {
		t.Fatal("stale generation")
	}
	set("UPDATE assistant_devices SET expires_at=now()")
	assertWait("device_offline")
	if _, err = f.step(deviceSubmit(c, v.Assignment.Step)); !errors.Is(err, a.Denied) {
		t.Fatal("device expiry", err)
	}
	set("UPDATE assistant_devices SET expires_at=now()+interval '2 minutes'")
	set("UPDATE automation_grants SET until_at=now()")
	assertWait("renew_grant")
	if _, err = f.step(deviceSubmit(c, v.Assignment.Step)); !errors.Is(err, a.Denied) {
		t.Fatal("grant expiry", err)
	}
}
