package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Exercise dispatch via independent Agent, owner and Assistant credentials.
// The native Assistant only sees this disposable database and synthetic lease.
func testBusinessAssistant(t *testing.T, h *ownerServer, call func(string, string, any, any, ...int), fresh db.DeviceBundle, p uuid.UUID, native string) {
	t.Helper()
	ctx, ws, pool := t.Context(), h.store.Workspace, h.store.Pool
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string, args ...any) { t.Helper(); _, err := pool.Exec(ctx, sql, args...); must(err) }
	q := db.New(pool)
	ticket, snap := uuid.New(), uuid.New()
	must(q.RegisterTicket(ctx, db.RegisterTicketParams{WorkspaceID: ws, ProjectID: p, ID: ticket}))
	raw := fmt.Sprintf(`{"ready":true,"leaf":true,"instruction":{"revision":1,"body":"Mandatory project rules"},"ticket":{"title":"Confirm dispatch","id":"%s","type":"general","completion_gate":"work_completed","definition":{"acceptance":[{"id":"AC-1","text":"Can restore a paused task","required":true}]}}}`, ticket)
	must(q.StoreSnapshot(ctx, db.StoreSnapshotParams{WorkspaceID: ws, ProjectID: p, TicketID: ticket, ID: snap, CanonicalJson: raw, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(raw))), CreatedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true}}))
	var status remote.Response
	call(remote.Prefix+"status", fresh.Hub[p], remote.Request{Project: p, Native: native}, &status, 200)
	var actor, owner uuid.UUID
	must(pool.QueryRow(ctx, `SELECT actor_id FROM collaboration_sessions WHERE workspace_id=$1 AND project_id=$2 AND id=$3`, ws, p, status.Session).Scan(&actor))
	must(pool.QueryRow(ctx, `SELECT id FROM actors WHERE workspace_id=$1 AND role='owner' AND NOT disabled`, ws).Scan(&owner))
	if actor == owner {
		t.Fatal("agent identity lost")
	}
	var challenge [32]byte
	rand.Read(challenge[:])
	call("/owner/consent", "", map[string]any{"Challenge": fmt.Sprintf("%x", sha256.Sum256(challenge[:])), "Label": "Other interactive Agent", "Scope": "workspace"}, nil, 204)
	var other db.DeviceBundle
	call(remote.Prefix+"connect", hex.EncodeToString(challenge[:]), map[string]any{"ReceiptVersion": 1, "Native": native, "Path": "/test", "Branch": "main"}, &other, 200)
	device, instance, lease := uuid.New(), uuid.New(), uuid.New()
	secret := fmt.Sprintf("%x", sha256.Sum256(device[:]))
	fp := sha256.Sum256([]byte(secret))
	exec(`INSERT INTO assistant_devices(workspace_id,project_id,device_id,fingerprint,approved_by,generation,instance_id,lease_id,expires_at,model,development,development_agents)
 VALUES($1,$2,$3,$4,$5,1,$6,$7,clock_timestamp()+interval '10 minutes','local',true,ARRAY['codex'])`, ws, p, device, fp[:], owner, instance, lease)
	run := func(b db.DeviceBundle, key uuid.UUID, op string, v assistantInput, want int) json.RawMessage {
		t.Helper()
		input, err := json.Marshal(v)
		must(err)
		task, err := json.Marshal(businessTask{Operation: "assistant." + op, Input: input})
		must(err)
		req := remote.Request{Kind: "business", Project: p, Native: native, Task: task, Key: key}
		if want != 200 {
			call(remote.Prefix+"manage", b.Hub[p], req, nil, want)
			return nil
		}
		var out remote.Response
		call(remote.Prefix+"manage", b.Hub[p], req, &out, want)
		if out.Device != b.Device || out.Session == uuid.Nil {
			t.Fatal("missing caller on assistant response")
		}
		return out.Context
	}
	for _, mode := range []string{"manual", "hook", "development", "record", "repository"} {
		response := run(fresh, uuid.Nil, "projectHealth."+mode, assistantInput{DeviceID: device}, 200)
		var state struct {
			Operation string
			Checks    []healthCheck
		}
		must(json.Unmarshal(response, &state))
		if state.Operation != mode || len(state.Checks) == 0 {
			t.Fatal("missing project health", mode)
		}
	}
	run(fresh, uuid.Nil, "projectHealth.manual", assistantInput{DeviceID: uuid.New()}, 403)
	run(fresh, uuid.Nil, "summaryAccess", assistantInput{DeviceID: device}, 400)
	develop := assistantInput{ContextMode: "snapshot", DeviceID: device, LeaseID: lease, TicketID: ticket, SnapshotID: snap, TicketVersion: 1, Agent: "codex"}
	send := func(op string, input assistantInput, want int) uuid.UUID {
		t.Helper()
		key := uuid.New()
		run(fresh, key, op, input, want)
		if want == 200 {
			run(fresh, key, op, input, 200)
			var n int
			must(pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM assistant_dispatches WHERE request_id=$1)+(SELECT count(*) FROM assistant_reviews WHERE review_id=$1)`, key).Scan(&n))
			if n != 1 {
				t.Fatal("expected exactly one dispatch or review")
			}
		}
		return key
	}
	stale := develop
	stale.LeaseID = uuid.New()
	send("develop", stale, 409)
	send("review", assistantInput{ContextMode: "snapshot", DeviceID: device, LeaseID: lease, TicketID: ticket, SnapshotID: snap}, 200)
	web := func(op string, v assistantInput, want int) {
		t.Helper()
		v.Action, v.ProjectID = op, p
		call("/owner/assistant", "", v, nil, want)
	}
	for _, action := range []string{"cancelDevelopment", "answerDevelopment", "controlDevelopment"} {
		run(fresh, uuid.New(), action, assistantInput{TicketID: ticket, Sequence: 1, Reply: "No dispatch ID"}, 400)
	}
	// Cancellation remains a separate command.
	cancel := assistantInput{TicketID: ticket, RequestID: send("develop", develop, 200)}
	run(other, uuid.New(), "cancelDevelopment", cancel, 409)
	web("cancelDevelopment", cancel, 200)
	web("cancelDevelopment", cancel, 200)
	var cancelled bool
	must(pool.QueryRow(ctx, `SELECT requested_by=$2 AND state='cancelled' AND jsonb_array_length(events)=1 AND events->0->>'actor'=$3::uuid::text FROM assistant_dispatches WHERE request_id=$1`, cancel.RequestID, actor, owner).Scan(&cancelled))
	if !cancelled {
		t.Fatal("owner cancellation must retain the requester and record exactly one event")
	}
	develop.ContextMode = "normal"
	send("develop", develop, 409)
	exec(`UPDATE assistant_devices SET context_modes='{"develop.codex.normal":"v1","develop.codex.native":"v1"}' WHERE device_id=$1`, device)
	dispatch := send("develop", develop, 200)
	changed := develop
	changed.ContextMode = "native"
	run(fresh, dispatch, "develop", changed, 409)
	if !bytes.Contains(run(fresh, uuid.Nil, "history", assistantInput{TicketID: ticket}, 200), []byte(dispatch.String())) {
		t.Fatal("missing dispatch")
	}
	execution := uuid.New()
	exec(`INSERT INTO executions(workspace_id,project_id,id,ticket_id,session_id,assignment_epoch,snapshot_id,workspace_report) VALUES($1,$2,$3,$4,$5,1,$6,'{}')`, ws, p, execution, ticket, status.Session, snap)
	nativeCall := func(op string, v assistantInput) json.RawMessage {
		t.Helper()
		v.ProjectID, v.DeviceID, v.InstanceID, v.LeaseID, v.Generation, v.RequestID, v.Dispatch = p, device, instance, lease, 1, uuid.New(), dispatch
		var response json.RawMessage
		call("/assistant/v1/"+op, secret, v, &response, 200)
		return response
	}
	if !bytes.Contains(nativeCall("reserve", assistantInput{}), []byte("idle")) {
		t.Fatal("device took task without required context protocol")
	}
	var receipt *contextBinding
	reserve := func() {
		t.Helper()
		body := nativeCall("reserve", assistantInput{ContextProtocol: 1})
		var offer struct {
			Binding  *contextBinding `json:"context_binding"`
			Material string
		}
		must(json.Unmarshal(body, &offer))
		if offer.Binding == nil || offer.Binding.Mode != "normal" || !offer.Binding.Compiled || !strings.Contains(offer.Material, "Mandatory project rules") || receipt != nil && !matchesContext(receipt, offer.Binding) {
			t.Fatal("lost context on resume")
		}
		receipt = offer.Binding
		if !bytes.Contains(body, []byte(dispatch.String())) {
			t.Fatal("wrong dispatch resumed")
		}
	}
	reserve()
	progress := func(seq int64, phase string) {
		t.Helper()
		v := assistantInput{ContextProtocol: 1, ContextReceipt: receipt, Execution: execution, Sequence: seq, Phase: phase, Tests: "unverified"}
		if phase == "needs_input" {
			v.Question = &developmentQuestion{Text: "Continue?"}
		}
		nativeCall("progress", v)
	}
	progress(1, "needs_input")
	if !bytes.Contains(run(fresh, uuid.Nil, "history", assistantInput{TicketID: ticket}, 200), []byte(`"effective_mode":"normal"`)) {
		t.Fatal("missing effective mode")
	}
	answer := assistantInput{TicketID: ticket, RequestID: dispatch, Sequence: 1, Reply: "Continue"}
	run(other, uuid.New(), "answerDevelopment", answer, 409)
	key := uuid.New()
	run(fresh, key, "answerDevelopment", answer, 200)
	run(fresh, key, "answerDevelopment", answer, 200)
	run(fresh, uuid.New(), "answerDevelopment", answer, 409)
	reserve()
	progress(2, "running")
	progress(3, "needs_input")
	run(fresh, uuid.New(), "answerDevelopment", answer, 409)
	answer.Sequence = 3
	web("answerDevelopment", answer, 200)
	reserve()
	progress(4, "running")
	control := assistantInput{TicketID: ticket, RequestID: dispatch, Sequence: 4, Control: "pause"}
	run(other, uuid.New(), "controlDevelopment", control, 409)
	run(fresh, uuid.New(), "controlDevelopment", control, 200)
	progress(5, "paused")
	control.Sequence, control.Control = 5, "resume"
	run(other, uuid.New(), "controlDevelopment", control, 409)
	key = uuid.New()
	run(fresh, key, "controlDevelopment", control, 200)
	reserve()
	progress(6, "running")
	run(fresh, key, "controlDevelopment", control, 200)
	web("controlDevelopment", control, 409)
	control.Control = "pause"
	run(fresh, uuid.New(), "controlDevelopment", control, 409)
	control.Sequence, control.Control = 6, "pause"
	web("controlDevelopment", control, 200)
	progress(7, "paused")
	control.Sequence, control.Control = 7, "stop"
	web("controlDevelopment", control, 200)
	var ok bool
	must(pool.QueryRow(ctx, `SELECT requested_by=$2 AND context_effective AND phase='stopped' AND state='reported' AND jsonb_array_length(events)=6
 AND events->0->>'actor'=$2::uuid::text AND events->1->>'actor'=$3::uuid::text AND events->5->>'actor'=$3::uuid::text
 FROM assistant_dispatches WHERE request_id=$1`, dispatch, actor, owner).Scan(&ok))
	if !ok {
		t.Fatal("lost original caller, owner intervention or replayed a control")
	}
}
