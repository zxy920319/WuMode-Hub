package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

func TestDevelopmentCheckpoint(t *testing.T) {
	c := developmentCheckpoint{Branch: "codex/transfer", Head: strings.Repeat("a", 40), Local: 3}
	in := assistantInput{Phase: "paused", Execution: uuid.New()}
	if !c.valid(in) {
		t.Fatal("valid parked checkpoint rejected")
	}
	for _, phase := range []string{"running", "unknown", "publishing", "waiting", "review", "failed"} {
		in.Phase = phase
		if c.valid(in) {
			t.Fatalf("unsafe checkpoint for %s", phase)
		}
	}
}

func exerciseDevelopmentTransfer(t *testing.T, pool *pgxpool.Pool, ws, p, srcSession uuid.UUID, input *assistantInput, secret *string, call func(string, int) string) {
	t.Helper()
	ctx := t.Context()
	src, srcSecret := *input, *secret
	defer func() { *input, *secret = src, srcSecret }()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(query string, args ...any) { t.Helper(); _, err := pool.Exec(ctx, query, args...); must(err) }
	q := db.New(pool)
	ticket, snap, old, dispatch := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	head := strings.Repeat("a", 40)
	must(q.RegisterTicket(ctx, db.RegisterTicketParams{WorkspaceID: ws, ProjectID: p, ID: ticket}))
	data := fmt.Sprintf(`{"ready":true,"leaf":true,"ticket":{"type":"code","id":"%s","definition":{"acceptance":[{"id":"AC-1","text":"check transfer","required":true}]}}}`, ticket)
	must(q.StoreSnapshot(ctx, db.StoreSnapshotParams{WorkspaceID: ws, ProjectID: p, TicketID: ticket, ID: snap, CanonicalJson: data, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(data))), CreatedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true}}))
	input.Delivery = true
	input.BudgetVersion = 1
	input.RequestID = uuid.New()
	call("renew", 200)
	*input = assistantInput{ProjectID: p, DeviceID: src.DeviceID, RequestID: dispatch, Agent: "codex", TicketID: ticket, SnapshotID: snap, TicketVersion: 1, LeaseID: src.LeaseID, InstanceID: src.InstanceID, Generation: src.Generation, ConfirmDevelopment: true, Delivery: true, PermitProjectMerge: true}
	limit := int64(8000)
	input.TokenBudget = &limit
	call("owner:develop", 200)
	input.TokenBudget = nil
	if !strings.Contains(call("reserve", 200), `"permitProjectMerge":true`) {
		t.Fatal("missing source merge permission")
	}
	input.PermitProjectMerge = false
	_, err := q.ClaimTicket(ctx, db.ClaimTicketParams{WorkspaceID: ws, ProjectID: p, TicketID: ticket, ExpectedVersion: 1, SessionID: srcSession})
	must(err)
	_, err = q.StartExecution(ctx, db.StartExecutionParams{WorkspaceID: ws, ProjectID: p, TicketID: ticket, ExecutionID: old, SnapshotID: snap, SessionID: srcSession, ExpectedVersion: 2, WorkspaceReport: []byte(fmt.Sprintf(`{"branch":"codex/transfer","base_commit":"%s","dispatch":"%s"}`, head, dispatch))})
	must(err)
	input.Execution, input.Dispatch, input.Sequence, input.Phase, input.Tests = old, dispatch, 1, "running", "unverified"
	call("progress", 200)
	source := *input
	device, profile, actor, binding, session := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	_, err = q.CreateActor(ctx, db.CreateActorParams{WorkspaceID: ws, ID: actor, Role: "agent"})
	must(err)
	exec("INSERT INTO execution_devices(workspace_id,id,label,public_id) VALUES($1,$2,'test',gen_random_uuid())", ws, device)
	exec("INSERT INTO agent_instances(workspace_id,device_id,id,actor_id,provider,profile_label) VALUES($1,$2,$3,$4,'test','test')", ws, device, profile, actor)
	exec("INSERT INTO workspace_bindings(workspace_id,project_id,device_id,id,local_path,branch,worktree) VALUES($1,$2,$3,$4,'/other','main',true)", ws, p, device, binding)
	exec("INSERT INTO collaboration_sessions(workspace_id,project_id,id,actor_id,device_id,profile_id,native_id,binding_id) VALUES($1,$2,$3,$4,$5,$6,'new-device',$7)", ws, p, session, actor, device, profile, binding)
	dest := uuid.New()
	nextSecret := fmt.Sprintf("%x", sha256.Sum256(dest[:]))
	*secret = nextSecret
	*input = assistantInput{ProjectID: p, DeviceID: dest, RequestID: uuid.New(), Fingerprint: fmt.Sprintf("%x", sha256.Sum256([]byte(nextSecret)))}
	call("owner:pair", 200)
	*input = assistantInput{ProjectID: p, DeviceID: dest, RequestID: uuid.New(), InstanceID: uuid.New(), Provider: "local", Version: 2, TransferClient: device, Development: true, DevelopmentAgents: []string{"codex"}, Delivery: true}
	var lease struct {
		LeaseID    uuid.UUID
		Generation int64
	}
	must(json.Unmarshal([]byte(call("register", 200)), &lease))
	input.LeaseID, input.Generation = lease.LeaseID, lease.Generation
	recipient := *input
	move := assistantInput{ProjectID: p, DeviceID: dest, LeaseID: lease.LeaseID, TicketID: ticket, TicketVersion: 3, Dispatch: dispatch, Execution: old, SnapshotID: snap, Sequence: 1, Agent: "codex", RequestID: uuid.New(), ConfirmDevelopment: true, Reply: "continue tests", Delivery: true}
	*input = move
	call("owner:transferDevelopment", 409) // still running
	*input, *secret = source, srcSecret
	input.Phase, input.Sequence = "paused", 2
	input.Result = &developmentResult{Checkpoint: &developmentCheckpoint{Branch: "codex/transfer", Head: head, Local: 2}}
	call("progress", 200)
	exec("UPDATE assistant_devices SET expires_at=now()-interval '10 seconds' WHERE device_id=$1", src.DeviceID)
	*input = move
	call("owner:transferDevelopment", 409) // stale sequence
	input.Sequence = 2
	input.PermitProjectMerge = true
	call("owner:transferDevelopment", 400)
	input.PermitProjectMerge = false
	call("owner:transferDevelopment", 409) // same offer, source is still capped
	validMove := *input
	*input = source
	input.Control = "removeBudget"
	input.ConfirmDevelopment = true
	input.RequestID = dispatch
	input.Sequence = 1
	call("owner:controlDevelopment", 409)
	input.Sequence = 2
	call("owner:controlDevelopment", 200)
	call("owner:controlDevelopment", 409)
	*input = validMove
	call("owner:transferDevelopment", 200)
	call("owner:transferDevelopment", 409) // retry must not duplicate
	*input, *secret = recipient, nextSecret
	if !strings.Contains(call("reserve", 200), move.RequestID.String()) {
		t.Fatal("missing initial offer")
	}
	input.Dispatch, input.Sequence, input.Phase, input.Tests = move.RequestID, 1, "retryable", "unverified"
	if !strings.Contains(call("progress", 200), "declined") {
		t.Fatal("failed preflight not reconciled")
	}
	move.Sequence, move.RequestID = 2, uuid.New()
	*input = move
	call("owner:transferDevelopment", 200)
	*input = recipient
	var offer struct {
		PermitProjectMerge bool
		Delivery           bool
		Request            uuid.UUID
		Transfer           struct {
			Key        uuid.UUID
			Base, Note string
			Local      int
		}
	}
	must(json.Unmarshal([]byte(call("reserve", 200)), &offer))
	if offer.PermitProjectMerge || !offer.Delivery || offer.Request != move.RequestID || offer.Transfer.Key == uuid.Nil || offer.Transfer.Base != head || offer.Transfer.Local != 2 || offer.Transfer.Note != "continue tests" {
		t.Fatal("wrong transfer offer")
	}
	if !strings.Contains(call("reserve", 200), "idle") {
		t.Fatal("re-offered private reservation")
	}
	input.TicketID = ticket
	if strings.Contains(call("owner:history", 200), offer.Transfer.Key.String()) {
		t.Fatal("private start key leaked")
	}
	target := db.RemoteContextParams{WorkspaceID: ws, ProjectID: p, ID: ticket}
	request := remote.Request{Kind: "continue_active", Key: offer.Transfer.Key, Snapshot: snap, Version: 3, Execution: old, Summary: "handoff", Workspace: []byte(fmt.Sprintf(`{"dispatch":"%s","transfer_from":"%s","base_commit":"%s"}`, offer.Request, dispatch, head))}
	next := uuid.New()
	accept := func(sid uuid.UUID, r remote.Request) error {
		tx, e := pool.Begin(ctx)
		if e != nil {
			return e
		}
		defer tx.Rollback(ctx)
		x := db.New(tx)
		if e = x.AcceptDevelopmentTransfer(ctx, target, sid, next, r, db.Requirements{}); e != nil {
			return e
		}
		_, e = x.StartExecution(ctx, db.StartExecutionParams{WorkspaceID: ws, ProjectID: p, TicketID: ticket, SnapshotID: snap, ExecutionID: next, ExpectedVersion: 4, SessionID: sid, WorkspaceReport: r.Workspace})
		if e != nil {
			return e
		}
		return tx.Commit(ctx)
	}
	wrong := request
	wrong.Key = uuid.New()
	if accept(session, wrong) == nil || accept(srcSession, request) == nil {
		t.Fatal("accepted wrong session or key")
	}
	must(accept(session, request))
	if strings.Contains(call("owner:history", 200), "permitProjectMerge") {
		t.Fatal("merge permission transferred to the destination")
	}
	if accept(session, request) == nil {
		t.Fatal("late transfer accepted twice")
	}
	assigned, execution, changed, err := q.CurrentRun(ctx, target, 5, session, snap)
	must(err)
	if !assigned || execution == nil || *execution != next || changed {
		t.Fatal("new execution is not authoritative")
	}
	exec("UPDATE assistant_devices SET expires_at=now()+interval '30 seconds' WHERE device_id=$1", src.DeviceID)
	*input, *secret = source, srcSecret
	input.Sequence = 3
	call("progress", 409)
	if !strings.Contains(call("dispatchStatus", 200), "transferred") {
		t.Fatal("old computer did not learn handoff")
	}
	*input, *secret = recipient, nextSecret
	input.Dispatch, input.Execution, input.Sequence, input.Phase, input.Tests = offer.Request, next, 1, "running", "unverified"
	call("progress", 200)
	input.RequestID = uuid.New()
	call("owner:revoke", 200)
}
