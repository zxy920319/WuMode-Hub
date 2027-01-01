package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// An opt-in integration with a real Desktop Receiver and loopback Ollama.
// Only synthetic material crosses the process boundary. No browser, profile,
// cloud provider or model stub participates.
func TestAutomationAssistantLive(t *testing.T) { liveReceiver(t, false, false) }
func TestAutomationPlanningLive(t *testing.T)  { liveReceiver(t, true, false) }
func TestDeckClientJourney(t *testing.T) {
	if os.Getenv("WUMODE_TEST_BUSINESS_EXE") == "" {
		t.Skip("requires installed Client")
	}
	liveReceiver(t, false, true)
}

func liveReceiver(t *testing.T, planning, withClient bool) {
	exe, model := os.Getenv("WUMODE_TEST_DECK_EXE"), os.Getenv("WUMODE_FIXTURE_MODEL")
	if exe == "" || model == "" {
		t.Skip("requires Deck test executable and local model")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 520*time.Second)
	defer cancel()
	pool := migratedTestPool(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	w, p, ticket, def, prompt, device := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	store := db.Owners{Pool: pool, Workspace: w}
	must(store.Bootstrap(ctx, uuid.NewString()))
	cookie, err := store.OpenBrowserSession(ctx)
	must(err)
	who, err := store.Resolve(ctx, cookie)
	must(err)
	owner := uuid.MustParse(who.ActorID)
	q := db.New(pool)
	_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: "DEMO", Name: "B", DefaultTicketType: "general"})
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO board_properties(workspace_id,project_id,version,data) VALUES($1,$2,1,'{"Labels":[{"Name":"Review"},{"Name":"Reviewed"}],"Fields":[],"Values":{}}')`, w, p)
	must(err)
	_, _, err = q.ChangePrompt(ctx, w, prompt, 0, "Check", "Check only whether the export scope and file format are specified. If both are given, respond ready=true, missing=[] and give brief evidence.", false)
	must(err)
	server := httptest.NewUnstartedServer(nil)
	origin := "https://" + server.Listener.Addr().String()
	h, err := ownerHandler(store, origin, "")
	must(err)
	h.keys = testKeys{}
	h.app = &installedCalendar{project: p}
	var submits, reconciles, renewals, claims atomic.Int32
	server.Config.Handler = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, remote.Prefix) {
			h.ServeHTTP(rw, r)
			return
		}
		var request struct{ Automation a.Request }
		data, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(data))
		_ = json.Unmarshal(data, &request)
		op := request.Automation.Action
		switch op {
		case "submit":
			if submits.Add(1)%2 == 1 {
				panic(http.ErrAbortHandler)
			}
		case "reconcile":
			reconciles.Add(1)
		case "renew":
			renewals.Add(1)
		case "claim":
			claims.Add(1)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != 200 {
			t.Errorf("%s %s status %d", r.URL.Path, op, rec.Code)
		}
		if op == "submit" && submits.Load()%2 == 0 {
			panic(http.ErrAbortHandler)
		}
		rw.Header().Set("Content-Length", fmt.Sprint(rec.Body.Len()))
		rw.WriteHeader(rec.Code)
		_, _ = rw.Write(rec.Body.Bytes())
	})
	server.StartTLS()
	defer server.Close()
	ownerCall := func(path string, in any) []byte {
		data, err := json.Marshal(in)
		must(err)
		r, err := http.NewRequestWithContext(ctx, "POST", origin+path, bytes.NewReader(data))
		must(err)
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", csrf(cookie))
		r.AddCookie(&http.Cookie{Name: ownerCookie, Value: cookie})
		res, err := server.Client().Do(r)
		must(err)
		defer res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("owner %s %d", path, res.StatusCode)
		}
		result, err := io.ReadAll(res.Body)
		must(err)
		return result
	}
	secret := fmt.Sprintf("%x", sha256.Sum256([]byte(uuid.NewString())))
	var verify func(uuid.UUID)
	if withClient {
		device, verify = connectJourneyClient(t, server, store, uuid.MustParse(who.SessionID), p, secret)
	} else {
		ownerCall("/owner/assistant", assistantInput{Action: "pairWorkspace", ProjectID: p, DeviceID: device, RequestID: uuid.New(), Fingerprint: fmt.Sprintf("%x", sha256.Sum256([]byte(secret)))})
	}
	draft := a.Recipe{Protocol: 1, Title: "Check export requirements", Trigger: "invoke", Projects: map[string]a.Mapping{p.String(): {Label: "Reviewed", OnLabel: "Review"}}, Steps: []a.Operation{{Kind: "load", ID: "data"}, {Kind: "analyze", ID: "judge", Input: "data", Prompt: prompt}, {Kind: "label", ID: "mark", Input: "data", When: "judge"}}}
	fields := []string{"title", "description", "prompt"}
	actions := []string{"load", "analyze", "label"}
	if planning {
		propose := uuid.New()
		_, _, err = q.ChangePrompt(ctx, w, propose, 0, "Plan", "Propose one small implementation task for the requested export. Provide a title, one testable acceptance criterion and a short duplicate_reason. Omit duplicate_of when there is no candidate.", false)
		must(err)
		fields = append(fields, "requirements", "relations", "instructions", "candidates")
		actions = []string{"load", "analyze", "lookup", "plan"}
		draft.Steps = append(draft.Steps[:2], a.Operation{Kind: "lookup", ID: "matches", Input: "judge"}, a.Operation{Kind: "plan", ID: "propose", Input: "matches", Prompt: propose})
	}
	write := func(kind string, revision uuid.UUID, v int64, preview string) db.DefinitionView {
		in := db.DefinitionRequest{Kind: kind, Key: uuid.New(), ID: def, Revision: revision, Version: v, Preview: preview}
		if kind == "draft" {
			in.Draft = &draft
		}
		var out db.DefinitionView
		must(json.Unmarshal(ownerCall("/app/board/automation", in), &out))
		return out
	}
	write("draft", uuid.Nil, 0, "")
	sim := write("simulate", uuid.Nil, 0, "")
	rev := write("publish", uuid.Nil, sim.Version, sim.Preview).Revision
	sim = write("simulate", rev, 0, "")
	write("select", rev, sim.Version, sim.Preview)
	ownerCall("/app/board/automation", map[string]any{"kind": "grant", "id": def, "request_id": uuid.New(), "project_id": p, "revision_id": rev, "version": 0, "grant": map[string]any{"device_id": device, "provider": "local", "model": model, "enabled": true, "fields": fields, "actions": actions, "until": time.Now().UTC().Add(time.Hour)}})
	queue := func(ticket uuid.UUID) uuid.UUID {
		t.Helper()
		e := db.BoardEdit{Project: p, ID: ticket, Title: "Export active tasks", Description: "Export all open tasks to a UTF-8 CSV", Tags: []string{"existing"}, Version: 1, Create: true, Request: uuid.New()}
		must(q.CaptureBoardTask(ctx, w, owner, e))
		for i := 0; i < 2; i++ {
			raw, _ := json.Marshal(e)
			_, _, err = db.ExecuteOnce(ctx, pool, db.Command{WorkspaceID: w, ProjectID: p, ActorID: owner, Key: e.Request, Operation: "POST /app/board/edit/" + ticket.String(), Payload: raw}, func(ctx context.Context, q *db.Queries) (db.Reply, []db.Message, error) {
				return q.ApplyBoardEdit(ctx, w, e)
			})
			must(err)
			e.Version++
			e.Create = false
			e.Request = uuid.New()
			e.Tags = append(e.Tags, "Review")
		}
		var run uuid.UUID
		must(pool.QueryRow(ctx, "SELECT id FROM automation_runs WHERE ticket_id=$1", ticket).Scan(&run))
		return run
	}
	run := queue(ticket)
	read := func() a.View {
		var view a.View
		must(json.Unmarshal(ownerCall("/app/board/automation", map[string]any{"kind": "run", "project_id": p, "request": a.Request{Action: "get", Ticket: ticket, Run: run}}), &view))
		return view
	}
	if read().Progress.Wait != "device_offline" {
		t.Fatal("missing offline reason")
	}
	cert := filepath.Join(t.TempDir(), "hub.der")
	must(os.WriteFile(cert, server.Certificate().Raw, 0600))
	payload, _ := json.Marshal(map[string]any{"origin": origin, "root": p, "device": device, "token": secret})
	tick := func() {
		t.Helper()
		cmd := exec.CommandContext(ctx, exe, "--ignored", "--nocapture", "automation::fixture::live_prompt")
		cmd.Env = append(os.Environ(), "WUMODE_FIXTURE_DER="+cert)
		cmd.Stdin = bytes.NewReader(payload)
		output, err := cmd.CombinedOutput()
		if err != nil || !bytes.Contains(output, []byte("1 passed")) {
			t.Fatalf("Deck failed %v, claims=%d renewals=%d submits=%d reconciles=%d, %s", err, claims.Load(), renewals.Load(), submits.Load(), reconciles.Load(), output)
		}
	}
	tick()
	if planning {
		if first := read(); first.Progress.Status != "waiting_device" || first.Progress.Position != 3 {
			t.Fatal(first.Progress)
		}
		// A fresh Receiver may only register once the first instance's lease expires.
		var remaining float64
		must(pool.QueryRow(ctx, "SELECT greatest(0,extract(epoch FROM expires_at-clock_timestamp()))::float8 FROM assistant_devices WHERE workspace_id=$1 AND project_id=$2 AND device_id=$3", w, p, device).Scan(&remaining))
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Duration(remaining*float64(time.Second)) + 100*time.Millisecond):
		}
		tick()
		v := read()
		if v.Progress.Status != "plan_ready" || v.Progress.Planning.Plan == nil || submits.Load() != 4 || reconciles.Load() != 4 {
			t.Fatal(v.Progress)
		}
		var n int
		must(pool.QueryRow(ctx, db.BoardView+"SELECT count(*) FROM board_links WHERE parent_ticket_id=$3", w, p, ticket).Scan(&n))
		if n != 0 {
			t.Fatal("unexpected child")
		}
		t.Logf("planning run=%s items=%d renewals=%d checks=%d children=%d", run, len(v.Progress.Planning.Plan.Items), renewals.Load(), reconciles.Load(), n)
		return
	}
	view := read()
	if view.Progress.Status != "succeeded" || submits.Load() != 2 || reconciles.Load() != 2 || renewals.Load() < 1 {
		t.Fatalf("state=%s submissions=%d checks=%d renewals=%d", view.Progress.Status, submits.Load(), reconciles.Load(), renewals.Load())
	}
	var effect uuid.UUID
	must(pool.QueryRow(ctx, `SELECT effect_id FROM automation_events WHERE run_id=$1 AND effect_id IS NOT NULL`, run).Scan(&effect))
	var count int
	must(pool.QueryRow(ctx, db.BoardView+`SELECT count(*) FROM edits WHERE ticket_id=$3 AND (ticket->'tags')::jsonb='["existing","Review","Reviewed"]'::jsonb AND (ticket->>'board_row_version')::int=4`, w, p, ticket).Scan(&count))
	if count != 1 {
		t.Fatal("board mismatch")
	}
	if verify != nil {
		if claims.Load() < 1 {
			t.Fatal("missing Receiver claim")
		}
		verify(ticket)
		// A second job must run on a restarted Receiver without a second consent.
		next := queue(uuid.New())
		tick()
		var active bool
		must(pool.QueryRow(ctx, `SELECT authorized_at < now()-interval '24 hours' AND expires_at>now()
			FROM business_access b JOIN assistant_devices a ON a.workspace_id=b.workspace_id AND a.device_id=b.device
			WHERE b.workspace_id=$1 AND b.device=$2 AND a.project_id=$3`, w, device, p).Scan(&active))
		must(pool.QueryRow(ctx, `SELECT count(*) FROM (
			SELECT run_id FROM automation_events WHERE run_id IN ($1,$2) AND effect_id IS NOT NULL
			GROUP BY run_id HAVING count(*)=1
		) effects`, run, next).Scan(&count))
		if !active || count != 2 || submits.Load() != 4 || reconciles.Load() != 4 {
			t.Fatal("restart did not restore the lease or duplicated the result")
		}
	}
	t.Logf("device=%s revision=%s run=%s effect=%s renewals=%d submits=%d checks=%d", device, rev, run, effect, renewals.Load(), submits.Load(), reconciles.Load())
}
