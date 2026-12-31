package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/migrations"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAssistant(t *testing.T) {
	if os.Getenv("WA_DISPOSABLE") != "1" {
		t.Skip("requires disposable postgres")
	}
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	dsn := "postgres://postgres@wa-m2-pg/postgres?sslmode=disable"
	if addr := os.Getenv("WI_DISPOSABLE_PORT"); addr != "" {
		dsn = "postgres://postgres@127.0.0.1:" + addr + "/postgres?sslmode=disable"
	}
	pool, err := pgxpool.New(ctx, dsn)
	must(err)
	defer pool.Close()
	conn := stdlib.OpenDBFromPool(pool)
	defer conn.Close()
	provider, err := migrations.Provider(conn)
	must(err)
	_, err = provider.Up(ctx)
	must(err)
	ws, p, d := uuid.New(), uuid.New(), uuid.New()
	store := db.Owners{Pool: pool, Workspace: ws}
	pass := uuid.NewString()
	must(store.Bootstrap(ctx, pass))
	cookie, err := store.Login(ctx, pass)
	must(err)
	origin := "https://core.test"
	h, err := ownerHandler(store, origin, "")
	must(err)
	q := db.New(pool)
	_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: ws, ID: p, ProjectKey: "TEST", Name: "Assistant", DefaultTicketType: "general"})
	must(err)

	ticket := uuid.New()
	must(q.RegisterTicket(ctx, db.RegisterTicketParams{WorkspaceID: ws, ProjectID: p, ID: ticket}))
	data := fmt.Sprintf(`{"ready":true,"leaf":true,"ticket":{"title":"Export preview","type":"general","completion_gate":"work_completed","definition":{"acceptance":[{"id":"AC-1","text":"导出应该很快","required":true}]},"id":"%s"}}`, ticket)
	snap := uuid.New()
	must(q.StoreSnapshot(ctx, db.StoreSnapshotParams{WorkspaceID: ws, ProjectID: p, TicketID: ticket, ID: snap, CanonicalJson: data, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(data))), CreatedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true}}))
	secret := fmt.Sprintf("%x", sha256.Sum256(d[:]))
	input := assistantInput{ProjectID: p, DeviceID: d, RequestID: uuid.New(), Fingerprint: fmt.Sprintf("%x", sha256.Sum256([]byte(secret)))}
	call := func(op string, want int) string {
		t.Helper()
		path := "/assistant/v1/" + op
		input.Action = ""
		if strings.HasPrefix(op, "owner:") {
			path = "/owner/assistant"
			input.Action = strings.TrimPrefix(op, "owner:")
		}
		payload := input
		if (op == "owner:review" || op == "owner:develop") && payload.ContextMode == "" {
			payload.ContextMode = "snapshot"
		}
		body, _ := json.Marshal(payload)
		r := httptest.NewRequest("POST", origin+path, strings.NewReader(string(body)))
		r.URL.Scheme = ""
		r.URL.Host = ""
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		if input.Action != "" {
			r.AddCookie(&http.Cookie{Name: ownerCookie, Value: cookie})
			r.Header.Set("X-CSRF-Token", csrf(cookie))
		} else {
			r.Header.Set("Authorization", "Bearer "+secret)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != want {
			t.Fatalf("%s got %d want %d body=%s", op, rec.Code, want, rec.Body.String())
		}
		return rec.Body.String()
	}
	configureTestMonitor(t)
	t.Setenv("WUMODE_MONITOR_ADDRESS", "mqtts://core.test:8883")
	call("owner:pair", 200)
	input = assistantInput{ProjectID: p, DeviceID: d, InstanceID: uuid.New(), RequestID: uuid.New(), Provider: "local", Version: 1}
	call("reconcile", 200)
	{
		old := input
		call("project-summary", 403)
		yes, no := true, false
		input.SummaryRead = &yes
		call("owner:summaryAccess", 200)
		call("owner:summaryAccess", 409)
		var summary struct {
			Project    uuid.UUID `json:"project_id"`
			Repository any
			Policy     *collaborationPolicy
		}
		must(json.Unmarshal([]byte(call("project-summary", 200)), &summary))
		if summary.Project != p || summary.Repository != nil || summary.Policy != nil {
			t.Fatal(summary)
		}
		input.Policy = &collaborationPolicy{Ticket: "recommended", Delivery: "pull_request"}
		input.RequestID = uuid.New()
		call("owner:savePolicy", 200)
		call("owner:savePolicy", 200)
		input.RequestID = uuid.New()
		call("owner:savePolicy", 409)
		must(json.Unmarshal([]byte(call("project-summary", 200)), &summary))
		if summary.Policy == nil || summary.Policy.Revision != 1 || summary.Policy.Ticket != "recommended" {
			t.Fatal(summary.Policy)
		}
		_, err = pool.Exec(ctx, "INSERT INTO repository_bindings(workspace_id,project_id,binding_id,revision,github_id,full_name,canonical_branch,merge_method) VALUES($1,$2,$3,1,42,'team/demo','main','merge')", ws, p, uuid.New())
		must(err)
		raw := call("project-summary", 200)
		if !strings.Contains(raw, "team/demo") || strings.Contains(raw, "canonical_url") || strings.Contains(raw, "fingerprint") {
			t.Fatal(raw)
		}
		_, err = pool.Exec(ctx, "UPDATE projects SET archived=true WHERE id=$1", p)
		must(err)
		call("project-summary", 403)
		_, err = pool.Exec(ctx, "UPDATE projects SET archived=false WHERE id=$1", p)
		must(err)
		input.SummaryRead = &no
		input.SummaryVersion = 1
		call("owner:summaryAccess", 200)
		call("project-summary", 403)
		input = old
	}
	input.RequestID = uuid.New()
	var lease struct {
		LeaseID    uuid.UUID
		Generation int64
	}
	registered := call("register", 200)
	must(json.Unmarshal([]byte(registered), &lease))
	if !strings.Contains(registered, "hostMonitor") || strings.Contains(call("owner:list", 200), "hostMonitor") {
		t.Fatal("device grant scope")
	}
	var leaked bool
	must(pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM assistant_events WHERE response::text LIKE '%hostMonitor%')").Scan(&leaked))
	if leaked {
		t.Fatal("grant in event log")
	}
	if lease.Generation != 1 || lease.LeaseID == uuid.Nil {
		t.Fatal("missing lease")
	}
	if strings.Contains(call("owner:list", 200), "\"available\":true") {
		t.Fatal("cold")
	}
	if !strings.Contains(call("owner:presence", 200), "\"online\":true") {
		t.Fatal("connected even before model ready")
	}
	input.Generation = 1
	input.LeaseID = lease.LeaseID
	input.Ready = true
	input.Model = "fixture"
	input.Capabilities = []string{"ticket.review"}
	input.RequestID = uuid.New()
	if !strings.Contains(call("renew", 200), "hostMonitor") {
		t.Fatal("missing renewal grant")
	}
	if !strings.Contains(call("owner:list", 200), "\"available\":true") {
		t.Fatal("ready")
	}
	t.Run("Doctor lease and receipt", func(t *testing.T) {
		saved := input
		defer func() { input = saved; input.RequestID = uuid.New(); call("renew", 200); input = saved }()
		input.RequestID = uuid.New()
		call("owner:doctorStatus", 403)
		if _, e := pool.Exec(ctx, "UPDATE assistant_devices SET summary_read=true WHERE device_id=$1", d); e != nil {
			t.Fatal(e)
		}
		input.DoctorVersion = 1
		input.RequestID = uuid.New()
		call("renew", 200)
		input.RequestID = uuid.New()
		input.Dispatch = uuid.New()
		run, command := input.RequestID, input.Dispatch
		first := call("owner:doctorRepair", 200)
		if !strings.Contains(first, "pending") || call("owner:doctorRepair", 200) != first {
			t.Fatal("duplicate")
		}
		input.RequestID = uuid.New()
		if !strings.Contains(call("renew", 200), run.String()) {
			t.Fatal("missing offer")
		}
		input.Doctor = &doctorSummary{Run: run, Command: command, State: "awaiting_event", Reason: "event", Rollback: "none", At: time.Now().Unix()}
		input.LeaseID = uuid.New()
		call("doctor", 403)
		input.LeaseID = saved.LeaseID
		call("doctor", 200)
		call("doctor", 200)
		input.Doctor = nil
		if !strings.Contains(call("owner:doctorStatus", 200), "awaiting_event") {
			t.Fatal("receipt")
		}
		input.RequestID = uuid.New()
		if strings.Contains(call("renew", 200), run.String()) {
			t.Fatal("replayed")
		}
		if _, e := pool.Exec(ctx, "UPDATE assistant_devices SET summary_read=false WHERE device_id=$1", d); e != nil {
			t.Fatal(e)
		}
		call("owner:doctorStatus", 403)
	})
	t.Run("context modes", func(t *testing.T) {
		old := input
		defer func() { input = old; input.RequestID = uuid.New(); call("renew", 200); input = old }()
		modes := map[string]string{"review.local.clean": "v1", "review.local.normal": "v1", "review.local.native": "v1"}
		for _, mode := range []contextMode{"clean", "normal", "native"} {
			input = old
			input.RequestID = uuid.New()
			input.ContextProtocol = 1
			input.ContextModes = modes
			call("renew", 200)
			input = old
			input.TicketID = ticket
			input.SnapshotID = snap
			input.RequestID = uuid.New()
			input.ContextMode = mode
			if mode == "clean" {
				call("owner:review", 400)
				input.CleanBrief = "Neutral example"
			}
			call("owner:review", 200)
			call("owner:review", 200)
			rid := input.RequestID
			input.ContextMode = "normal"
			if mode == "normal" {
				input.ContextMode = "native"
			}
			input.CleanBrief = ""
			call("owner:review", 409)
			input = old
			input.RequestID = uuid.New()
			if !strings.Contains(call("take", 200), "idle") {
				t.Fatal("device took bound review without the required protocol")
			}
			input.ContextProtocol = 1
			body := call("take", 200)
			var got struct {
				Binding  *contextBinding `json:"context_binding"`
				Material string
			}
			must(json.Unmarshal([]byte(body), &got))
			if got.Binding == nil || got.Binding.Mode != mode || got.Binding.Compiled != (mode == "normal") || got.Material == "" || strings.Contains(body, "snapshot") || mode == "clean" && strings.Contains(body, "Export preview") {
				t.Fatal("unexpected projection", body)
			}
			if !strings.Contains(call("take", 200), "idle") {
				t.Fatal("duplicate take")
			}
			input.ReviewID = rid
			input.Report = json.RawMessage(`{"evidence":["example"],"issues":[],"impact":[],"suggestions":[],"unverified":[]}`)
			call("result", 409)
			input.ContextReceipt = got.Binding
			if mode == "native" {
				input.ContextReads = []string{"Acceptance"}
			}
			call("result", 200)
			call("result", 200)
			input = old
			input.TicketID = ticket
			if !strings.Contains(call("owner:history", 200), `"effective_mode": "`+string(mode)+`"`) && !strings.Contains(call("owner:history", 200), `"effective_mode":"`+string(mode)+`"`) {
				t.Fatal("missing receipt")
			}
		}
		_, err := pool.Exec(ctx, "DELETE FROM assistant_reviews WHERE workspace_id=$1 AND ticket_id=$2", ws, ticket)
		must(err)
	})
	t.Run("operation health", func(t *testing.T) {
		old := input
		defer func() { input = old }()
		input.Operation = "repository"
		if got := call("owner:projectHealth", 200); strings.Count(got, `"state":"unknown"`) != 2 {
			t.Fatal(got)
		}
		input.Operation = "development"
		if got := call("owner:projectHealth", 200); !strings.Contains(got, "no_access") {
			t.Fatal(got)
		}
		input.Handoff = []deviceCheck{{"PROJECT_MATCH", "development", "ready", time.Now().Unix(), 1}}
		call("readiness", 403)
		grant := true
		input.SummaryRead = &grant
		input.SummaryVersion = 2
		call("owner:summaryAccess", 200)
		input.LeaseID = uuid.New()
		call("readiness", 403)
		input.LeaseID = lease.LeaseID
		input.Handoff[0].Observed -= 80
		call("readiness", 400)
		input.Handoff[0].Observed = time.Now().Unix()
		call("readiness", 200)
		if got := call("owner:projectHealth", 200); !strings.Contains(got, `"reason":"ready"`) || strings.Contains(got, lease.LeaseID.String()) {
			t.Fatal(got)
		}
		input.Operation = "hook"
		if got := call("owner:projectHealth", 200); strings.Contains(got, "PROJECT_MATCH") || !strings.Contains(got, "not_reported") {
			t.Fatal(got)
		}
		input.DeviceID = uuid.New()
		call("owner:projectHealth", 403)
		input.DeviceID = d
		input.Operation = "development"
		grant = false
		input.SummaryVersion = 3
		call("owner:summaryAccess", 200)
		if got := call("owner:projectHealth", 200); strings.Contains(got, "PROJECT_MATCH") {
			t.Fatal("revoked summary")
		}
	})
	input.RequestID = uuid.New()

	input.TicketID = ticket
	input.SnapshotID = uuid.New()
	call("owner:review", 409)
	var history struct{ Version uuid.UUID }
	must(json.Unmarshal([]byte(call("owner:history", 200)), &history))
	input.SnapshotID = history.Version
	{
		original := input
		input.Agent = "codex"
		input.TicketVersion = 1
		input.ConfirmDevelopment = true
		input.PermitProjectMerge = true
		call("owner:develop", 400)
		input.PermitProjectMerge = false
		call("owner:develop", 409)
		input.Development = true
		input.RequestID = uuid.New()
		call("renew", 200)
		input.RequestID = uuid.New()
		input.ConfirmDevelopment = false
		call("owner:develop", 400)
		input.ConfirmDevelopment = true
		input.TicketVersion = 2
		call("owner:develop", 409)
		input.TicketVersion = 1
		input.SnapshotID = uuid.New()
		call("owner:develop", 409)
		input.SnapshotID = history.Version
		id := input.RequestID
		for _, change := range []string{"expires_at=now()", "expires_at=now()+interval '30 seconds', revoked_at=now()"} {
			_, err := pool.Exec(ctx, "UPDATE assistant_devices SET "+change+" WHERE device_id=$1", d)
			must(err)
			call("owner:develop", 409)
		}
		_, restoreErr := pool.Exec(ctx, "UPDATE assistant_devices SET revoked_at=NULL WHERE device_id=$1", d)
		must(restoreErr)
		call("owner:develop", 200)
		call("owner:develop", 200)
		if !strings.Contains(call("owner:history", 200), id.String()) {
			t.Fatal("missing dispatch")
		}
		input.RequestID = uuid.New()
		call("owner:develop", 409)
		input.RequestID = id
		call("owner:cancelDevelopment", 200)
		if !strings.Contains(call("owner:develop", 200), "cancelled") {
			t.Fatal("replayed cancelled dispatch")
		}
		input.RequestID = uuid.New()
		input.Agent = "other"
		call("owner:develop", 400)
		input.Agent = "agy"
		call("owner:develop", 409)
		input.Version = 2
		input.DevelopmentAgents = []string{}
		input.RequestID = uuid.New()
		call("renew", 200)
		input.RequestID = uuid.New()
		call("owner:develop", 409)
		input.DevelopmentAgents = []string{"codex"}
		input.RequestID = uuid.New()
		call("renew", 200)
		if !strings.Contains(call("owner:list", 200), `"developmentAgents":["codex"]`) {
			t.Fatal("device must expose only its own grant")
		}
		input.Agent = "grok"
		input.RequestID = uuid.New()
		call("owner:develop", 409)
		input.Agent = "agy"
		input.DevelopmentAgents = []string{"codex", "dsh", "agy", "grok", "codebuddy"}
		input.RequestID = uuid.New()
		call("renew", 200)
		input.RequestID = uuid.New()
		call("owner:develop", 200)
		if !strings.Contains(call("owner:history", 200), `"agent":"agy"`) {
			t.Fatal("missing Antigravity dispatch agent")
		}
		call("owner:cancelDevelopment", 200)
		input.RequestID = uuid.New()
		input.Agent = "grok"
		call("owner:develop", 200)
		if !strings.Contains(call("owner:history", 200), `"agent":"grok"`) {
			t.Fatal("missing Grok dispatch agent")
		}
		call("owner:cancelDevelopment", 200)
		input.RequestID = uuid.New()
		input.Agent = "codebuddy"
		call("owner:develop", 200)
		if !strings.Contains(call("owner:history", 200), `"agent":"codebuddy"`) {
			t.Fatal("missing CodeBuddy dispatch agent")
		}
		call("owner:cancelDevelopment", 200)
		input.RequestID = uuid.New()
		input.Agent = "dsh"
		call("owner:develop", 200)
		if !strings.Contains(call("owner:history", 200), `"agent":"dsh"`) {
			t.Fatal("missing DSH dispatch agent")
		}
		call("owner:cancelDevelopment", 200)
		input.RequestID = uuid.New()
		limit := int64(9000)
		input.TokenBudget = &limit
		call("owner:develop", 400) // unsupported agent
		input.Agent = "codex"
		call("owner:develop", 409) // device lacks budget support
		input.TokenBudget = nil
		input.BudgetVersion = 1
		call("renew", 200)
		input.RequestID = uuid.New()
		input.TokenBudget = &limit
		limit = -1
		call("owner:develop", 400)
		limit = 9000
		call("owner:develop", 200)
		call("owner:develop", 200) // Lost response: replay before the single reservation below.
		limit = 10000
		call("owner:develop", 409) // conflicting replay
		input.TokenBudget = nil
		input.Dispatch = input.RequestID
		if got := call("reserve", 200); !strings.Contains(got, input.Dispatch.String()) || !strings.Contains(got, `"tokenBudget":9000`) || !strings.Contains(got, `"permitProjectMerge":false`) {
			t.Fatal("missing reservation")
		}
		if !strings.Contains(call("reserve", 200), "idle") {
			t.Fatal("double reservation")
		}
		input.Phase = "unknown"
		input.Sequence = 2
		input.Tests = "unverified"
		call("progress", 200)
		call("progress", 409)
		input.Sequence = 1
		call("progress", 409)
		input.Sequence = 3
		input.Phase = "review"
		call("progress", 409)
		exec := func(query string, args ...any) { t.Helper(); _, err := pool.Exec(ctx, query, args...); must(err) }
		agent, device, profile, session := uuid.New(), uuid.New(), uuid.New(), uuid.New()
		_, err = q.CreateActor(ctx, db.CreateActorParams{WorkspaceID: ws, ID: agent, Role: "agent"})
		must(err)
		exec("INSERT INTO execution_devices(workspace_id,id,label,public_id) VALUES($1,$2,'test',gen_random_uuid())", ws, device)
		exec("INSERT INTO agent_instances(workspace_id,device_id,id,actor_id,provider,profile_label) VALUES($1,$2,$3,$4,'test','test')", ws, device, profile, agent)
		binding := uuid.New()
		exec("INSERT INTO workspace_bindings(workspace_id,project_id,device_id,id,local_path,branch,worktree) VALUES($1,$2,$3,$4,'/test','main',true)", ws, p, device, binding)
		exec("INSERT INTO collaboration_sessions(workspace_id,project_id,id,actor_id,device_id,profile_id,native_id,binding_id) VALUES($1,$2,$3,$4,$5,$6,'review',$7)", ws, p, session, agent, device, profile, binding)

		input.Execution = uuid.New()
		exec("INSERT INTO executions(workspace_id,project_id,id,ticket_id,session_id,assignment_epoch,snapshot_id,workspace_report) VALUES($1,$2,$3,$4,$5,1,$6,'{}')", ws, p, input.Execution, ticket, session, snap)
		input.Phase = "needs_input"
		call("progress", 400)
		input.CodexThread = uuid.New()
		input.Question = &developmentQuestion{Text: "Fruit?", Options: []string{"Pear", "Plum"}, Recommended: "Pear"}
		call("progress", 200)
		call("progress", 200)
		if !strings.Contains(call("owner:history", 200), input.CodexThread.String()) {
			t.Fatal("missing thread")
		}
		input.Question = nil
		exec("UPDATE assistant_dispatches SET updated_at=now()-interval '2 hours' WHERE request_id=$1", input.Dispatch)
		if !strings.Contains(call("owner:history", 200), "needs_input") || !strings.Contains(call("reserve", 200), "idle") {
			t.Fatal("lost waiting state")
		}
		if !strings.Contains(call("owner:presence", 200), "TEST-") {
			t.Fatal("missing attention badge")
		}
		input.Sequence++
		input.Phase = "running"
		call("progress", 409)
		input.RequestID = input.Dispatch
		input.Reply = "Plum"
		call("owner:answerDevelopment", 409)
		input.Sequence--
		call("owner:answerDevelopment", 200)
		call("owner:answerDevelopment", 409)
		input.Reply = ""
		for range 2 {
			if !strings.Contains(call("reserve", 200), "Plum") {
				t.Fatal("reply lost before ack")
			}
		}
		input.Sequence++
		call("progress", 200)
		if !strings.Contains(call("reserve", 200), "idle") {
			t.Fatal("repeated reply")
		}
		input.Sequence++
		input.Control = "note"
		input.Reply = "Keep layout"
		input.Sequence--
		call("owner:controlDevelopment", 200)
		call("owner:controlDevelopment", 409)
		input.Sequence++
		if !strings.Contains(call("progress", 200), "Keep layout") {
			t.Fatal("note lost")
		}
		input.Control = "ack"
		input.Sequence++
		call("progress", 200)
		input.Reply = ""
		input.Control = "pause"
		call("owner:controlDevelopment", 200)
		input.Control = ""
		input.Sequence++
		input.Phase = "paused"
		call("progress", 200)
		call("progress", 200)
		for _, phase := range []string{"retryable", "running"} {
			input.Control = "resume"
			input.TokenBudget = &limit
			limit = 8000
			call("owner:controlDevelopment", 409) // no reduction
			limit = 10000
			call("owner:controlDevelopment", 200)
			call("owner:controlDevelopment", 409)
			input.TokenBudget = nil
			if got := call("reserve", 200); !strings.Contains(got, input.Dispatch.String()) || !strings.Contains(got, `"tokenBudget": 10000`) && !strings.Contains(got, `"tokenBudget":10000`) {
				t.Fatal("resume lost")
			}
			input.Control = ""
			input.Sequence++
			input.Phase = phase
			call("progress", 200)
		}
		input.Sequence++
		input.Phase = "waiting"
		call("progress", 200)
		if !strings.Contains(call("reserve", 200), "idle") {
			t.Fatal("early retry")
		}
		exec("UPDATE assistant_dispatches SET updated_at=now()-interval '31 seconds' WHERE request_id=$1", input.Dispatch)
		if !strings.Contains(call("reserve", 200), input.Dispatch.String()) {
			t.Fatal("retry lost")
		}
		input.Sequence++
		input.Phase = "retryable"
		call("progress", 200)
		input.Control = "stop"
		call("owner:controlDevelopment", 200)
		call("owner:controlDevelopment", 409)
		if !strings.Contains(call("dispatchStatus", 200), "stopped") {
			t.Fatal("stop lost")
		}
		input.Control = ""
		input.Sequence++
		input.Phase = "running"
		call("progress", 409)
		if !strings.Contains(call("dispatchStatus", 200), "stopped") || !strings.Contains(call("owner:history", 200), "stopped") {
			t.Fatal("missing progress")
		}
		exerciseDevelopmentTransfer(t, pool, ws, p, session, &input, &secret, call)
		// Owner consent is scoped to the immutable request, not the device.
		input.TicketID = uuid.New()
		must(q.RegisterTicket(ctx, db.RegisterTicketParams{WorkspaceID: ws, ProjectID: p, ID: input.TicketID}))
		code := strings.Replace(strings.Replace(data, ticket.String(), input.TicketID.String(), 1), `"type":"general"`, `"type":"code"`, 1)
		input.SnapshotID = uuid.New()
		must(q.StoreSnapshot(ctx, db.StoreSnapshotParams{WorkspaceID: ws, ProjectID: p, TicketID: input.TicketID, ID: input.SnapshotID, CanonicalJson: code, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(code))), CreatedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true}}))
		input.Delivery = true
		input.RequestID = uuid.New()
		call("renew", 200)
		input.RequestID = uuid.New()
		input.PermitProjectMerge = true
		call("owner:develop", 200)
		input.PermitProjectMerge = false
		call("owner:develop", 409)
		if got := call("reserve", 200); !strings.Contains(got, `"permitProjectMerge":true`) || !strings.Contains(got, input.RequestID.String()) {
			t.Fatal("dispatch did not carry owner consent", got)
		}
		input = original
	}

	call("owner:review", 200)
	call("owner:review", 200)
	reviewID := input.RequestID
	input.RequestID = uuid.New()
	call("owner:review", 409)
	if !strings.Contains(call("take", 200), "Export preview") {
		t.Fatal("missing snapshot")
	}
	if !strings.Contains(call("take", 200), "idle") {
		t.Fatal("duplicate take")
	}
	input.ReviewID = reviewID
	input.Report = json.RawMessage(`{}`)
	call("result", 400)
	input.Report = json.RawMessage(`{"issues":[],"evidence":["导出应该很快"],"impact":[],"suggestions":[],"unverified":[]}`)
	input.SnapshotID = uuid.New()
	call("result", 409)
	input.SnapshotID = history.Version
	input.TicketID = uuid.New()
	call("result", 409)
	input.TicketID = ticket
	valid := input.Report
	input.Report = json.RawMessage(`{"issues":[],"evidence":["sample"],"impact":[],"suggestions":[],"unverified":[],"extra":[]}`)
	call("result", 400)
	input.Report = json.RawMessage(`{"issues":[],"evidence":["first"],"impact":[],"suggestions":[],"unverified":[],"evid\u0065nce":["last"]}`)
	call("result", 400)
	check := func(want bool) {
		t.Helper()
		var recorded bool
		must(pool.QueryRow(ctx, "SELECT report IS NOT NULL AND completed_at IS NOT NULL FROM assistant_reviews WHERE workspace_id=$1 AND project_id=$2 AND review_id=$3", ws, p, reviewID).Scan(&recorded))
		if recorded != want {
			t.Fatal("unexpected report state")
		}
	}
	check(false)
	input.Report = valid
	call("result", 200) // lost ACK
	check(true)
	if strings.TrimSpace(call("result", 200)) != `{"ok":true}` {
		t.Fatal("missing replay acknowledgement")
	}
	input.Report = json.RawMessage(`{"issues":["changed"],"evidence":["sample"],"impact":[],"suggestions":[],"unverified":[]}`)
	call("result", 409)
	var same bool
	must(pool.QueryRow(ctx, "SELECT report=$4::jsonb FROM assistant_reviews WHERE workspace_id=$1 AND project_id=$2 AND review_id=$3", ws, p, reviewID, valid).Scan(&same))
	if !same {
		t.Fatal("stored report changed")
	}
	input.Report = nil

	input.Model = codexReviewModel
	input.RequestID = uuid.New()
	call("renew", 400)
	input.Provider = "codex"
	call("renew", 200)
	input.RequestID = uuid.New()
	call("owner:review", 409)
	input.ConfirmCodex = true
	call("owner:review", 200)
	body := call("take", 200)
	if strings.Contains(body, "Instruction") || strings.Contains(body, "Specs") || !strings.Contains(body, "导出应该很快") {
		t.Fatal("Codex scope")
	}
	input.RequestID = uuid.New()
	input.ProjectID = uuid.New()
	call("renew", 403)
	input.ProjectID = p
	old := input.InstanceID
	input.InstanceID = uuid.New()
	call("renew", 409)
	input.InstanceID = old
	call("unregister", 204)
	if !strings.Contains(call("owner:history", 200), "导出应该很快") {
		t.Fatal("missing offline report")
	}
	input.RequestID = uuid.New()
	call("renew", 409)
	call("register", 200)
	_, err = pool.Exec(ctx, "UPDATE assistant_devices SET expires_at=now() WHERE device_id=$1", d)
	must(err)
	if strings.Contains(call("owner:list", 200), "\"available\":true") {
		t.Fatal("expired")
	}
	input.RequestID = uuid.New()
	call("owner:revoke", 200)
	if strings.TrimSpace(call("owner:presence", 200)) != "[]" {
		t.Fatal("revoked device visible")
	}
	call("reconcile", 403)

	// A new connection can opt into current and future projects. A revoked
	// legacy connection never becomes a workspace grant.
	input.RequestID = uuid.New()
	input.Fingerprint = fmt.Sprintf("%x", sha256.Sum256([]byte(secret)))
	call("owner:pairWorkspace", 409)
	d = uuid.New()
	secret = fmt.Sprintf("%x", sha256.Sum256(d[:]))
	input = assistantInput{ProjectID: p, DeviceID: d, RequestID: uuid.New(), Fingerprint: fmt.Sprintf("%x", sha256.Sum256([]byte(secret)))}
	call("owner:pairWorkspace", 200)
	input.InstanceID = uuid.New()
	input.RequestID = uuid.New()
	if !strings.Contains(call("projects", 200), p.String()) {
		t.Fatal("root missing")
	}
	child := uuid.New()
	_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: ws, ID: child, ProjectKey: "NEXT", Name: "Next", DefaultTicketType: "general"})
	must(err)
	if !strings.Contains(call("projects", 200), child.String()) {
		t.Fatal("future project missing")
	}
	input.ProjectID = child
	call("project-summary", 403)
	original := secret
	secret = strings.Repeat("0", 64)
	call("reconcile", 403)
	secret = original
	call("reconcile", 200)
	input.RequestID = uuid.New()
	call("owner:revoke", 200)
	call("reconcile", 403)
	input.ProjectID = p
	if strings.Contains(call("projects", 200), child.String()) {
		t.Fatal("revocation lost")
	}
	input.RequestID = uuid.New()
	call("owner:disconnect", 200)
	call("projects", 403)
	call("reconcile", 403)
}
