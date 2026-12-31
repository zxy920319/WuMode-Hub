package main

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/migrations"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestVaultPostgres(t *testing.T) {
	url := os.Getenv("WUMODE_TEST_POSTGRES")
	if url == "" {
		t.Skip("requires disposable postgres")
	}
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := pgxpool.ParseConfig(url)
	must(err)
	schema := "changes_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	must(err)
	defer pool.Close()
	_, err = pool.Exec(ctx, "CREATE SCHEMA "+schema)
	must(err)
	defer pool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	sql := stdlib.OpenDBFromPool(pool)
	defer sql.Close()
	provider, err := migrations.Provider(sql)
	must(err)
	_, err = provider.Up(ctx)
	must(err)
	q := db.New(pool)
	ws, p, owner := uuid.New(), uuid.New(), uuid.New()
	must(q.CreateWorkspace(ctx, ws))
	_, err = q.CreateActor(ctx, db.CreateActorParams{WorkspaceID: ws, ID: owner, Role: "owner"})
	must(err)
	_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: ws, ID: p, ProjectKey: "TEST", Name: "Hub", DefaultTicketType: "code"})
	must(err)
	s := ownerServer{store: db.Owners{Pool: pool, Workspace: ws}, app: &installedCalendar{}, host: "hub.test", origin: "https://hub.test"}
	device := uuid.New()
	call := func(path, token string, input any, status int) map[string]any {
		t.Helper()
		data, e := json.Marshal(input)
		must(e)
		r := httptest.NewRequest("POST", "https://hub.test"+path, strings.NewReader(string(data)))
		r.URL.Scheme, r.URL.Host = "", ""
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		if path == "control" {
			s.vaultHistory(w, r, owner)
		} else if path == "dispatch" {
			s.vaultDispatch(w, r, owner)
		} else if path == "owner" {
			s.vaultOwner(w, r, owner)
		} else {
			s.ServeHTTP(w, r)
		}
		if w.Code != status {
			t.Fatalf("%s: got %d expected %d", path, w.Code, status)
		}
		result := map[string]any{}
		if strings.HasPrefix(w.Body.String(), "{") {
			must(json.Unmarshal(w.Body.Bytes(), &result))
		}
		return result
	}
	code := call("owner", "", map[string]any{"device": device, "action": "pair"}, 200)["code"]
	pair := map[string]any{"device": device, "code": code}
	token := call(vaultPath+"pair", "", pair, 200)["token"].(string)
	call(vaultPath+"pair", "", pair, 401)
	sync := map[string]any{"device": device, "project": p, "agents": []string{"codex"}, "events": []any{}}
	call(vaultPath+"sync", "", sync, 401)
	call(vaultPath+"sync", token, sync, 200)
	task := uuid.New()
	_, err = pool.Exec(ctx, "INSERT INTO ticket_work(workspace_id,project_id,id) VALUES ($1,$2,$3)", ws, p, task)
	must(err)
	order := vaultOrder{ID: uuid.New(), Device: device, Project: p, Task: task, Agent: "codex", Action: "read", File: "README.md", Prompt: "Summarize"}
	call("dispatch", "", order, 200)
	call("dispatch", "", order, 200)
	_, err = pool.Exec(ctx, "UPDATE vault_runs SET created=now()-interval '31 minutes',expires=now()-interval '1 minute' WHERE id=$1", order.ID)
	must(err)
	rec := httptest.NewRecorder()
	s.board(rec, httptest.NewRequest("GET", boardPath+"/vault/history/"+task.String(), nil), owner)
	var expired []struct{ State, Observation string }
	must(json.Unmarshal(rec.Body.Bytes(), &expired))
	if len(expired) != 1 || expired[0].State != "expired" || expired[0].Observation != "expired_unsent" {
		t.Fatal(expired)
	}
	if call(vaultPath+"sync", token, sync, 200)["request"] != nil {
		t.Fatal("expired run offered")
	}
	_, err = pool.Exec(ctx, "UPDATE vault_runs SET created=now(),expires=now()+interval '30 minutes' WHERE id=$1", order.ID)
	must(err)
	request := call(vaultPath+"sync", token, sync, 200)["request"].(map[string]any)
	if _, present := request["session"]; present {
		t.Fatal("owner dispatch must not invent a session")
	}
	if request["id"] != order.ID.String() {
		t.Fatal("request mismatch")
	}
	order.ID = uuid.New()
	call("dispatch", "", order, 409)
	order.File = "../secret"
	call("dispatch", "", order, 400)
	execID := request["id"].(string)
	var sequence int64
	post := func(state string) vaultEvent {
		sequence++
		return vaultEvent{uuid.New(), uuid.MustParse(execID), task, p, state, 1700000000, sequence}
	}
	batch := []vaultEvent{post("requested"), post("once"), post("starting"), post("running")}
	sync["events"] = batch
	for range 2 {
		if len(call(vaultPath+"sync", token, sync, 200)["ack"].([]any)) != 4 {
			t.Fatal("missing ack")
		}
	}
	control := func(action string) {
		call("control", "", map[string]string{"id": execID, "action": action}, 200)
		if call(vaultPath+"sync", token, sync, 200)[action] != execID {
			t.Fatal("control not delivered")
		}
	}
	control("pause")
	sync["events"] = []vaultEvent{post("paused")}
	call(vaultPath+"sync", token, sync, 200)
	verify := func(want string, uncertain bool) {
		t.Helper()
		rec := httptest.NewRecorder()
		s.board(rec, httptest.NewRequest("GET", boardPath+"/vault/history/"+task.String(), nil), owner)
		var runs []struct {
			ID        uuid.UUID
			State     string
			Uncertain bool `json:"order_uncertain"`
		}
		must(json.Unmarshal(rec.Body.Bytes(), &runs))
		for _, r := range runs {
			if r.ID.String() == execID && r.State == want && r.Uncertain == uncertain {
				return
			}
		}
		t.Fatal(want, runs)
	}
	late := post("running")
	late.Sequence = 1
	sync["events"] = []vaultEvent{late}
	call(vaultPath+"sync", token, sync, 200)
	verify("paused", false)
	same := post("running")
	same.Sequence = 5
	sync["events"] = []vaultEvent{same, late}
	for range 2 {
		call(vaultPath+"sync", token, sync, 200)
	}
	verify("paused", true)
	control("resume")
	sync["events"] = []vaultEvent{post("running")}
	call(vaultPath+"sync", token, sync, 200)
	verify("running", false)
	control("stop")
	sync["events"] = []vaultEvent{post("residual")}
	call(vaultPath+"sync", token, sync, 200)
	history := func(expected string, count int) {
		w := httptest.NewRecorder()
		s.board(w, httptest.NewRequest("GET", boardPath+"/vault/history/"+task.String(), nil), owner)
		var runs []struct {
			State  string
			Events []any
		}
		must(json.Unmarshal(w.Body.Bytes(), &runs))
		if len(runs) != 1 || runs[0].State != expected || len(runs[0].Events) != count {
			t.Fatal("invalid timeline", w.Code, runs)
		}
	}
	history("residual", 9)
	control("stop")
	sync["events"] = []vaultEvent{post("stopped")}
	call(vaultPath+"sync", token, sync, 200)
	sync["events"] = []vaultEvent{post("running")}
	call(vaultPath+"sync", token, sync, 200)
	history("stopped", 11)
	bad := post("finished")
	bad.Task = uuid.New()
	sync["events"] = []vaultEvent{bad}
	call(vaultPath+"sync", token, sync, 409)
	order.ID = uuid.New()
	order.File = "README.md"
	call("dispatch", "", order, 200)
	execID = order.ID.String()
	newer, older := post("paused"), post("running")
	newer.Sequence = 2
	older.Sequence = 1
	older.At++
	sync["events"] = []vaultEvent{newer, older}
	call(vaultPath+"sync", token, sync, 200)
	verify("paused", false)
	older.Sequence = 3
	sync["events"] = []vaultEvent{older}
	call(vaultPath+"sync", token, sync, 409)
	end := post("finished")
	end.Sequence = 3
	sync["events"] = []vaultEvent{end}
	call(vaultPath+"sync", token, sync, 200)
	verify("finished", false)
	for _, state := range []string{"denied", "finished"} {
		order.ID = uuid.New()
		order.File = "README.md"
		call("dispatch", "", order, 200)
		execID = order.ID.String()
		sync["events"] = []vaultEvent{post(state)}
		call(vaultPath+"sync", token, sync, 200)
	}

	call("owner", "", map[string]any{"device": device, "action": "revoke"}, 200)
	call(vaultPath+"sync", token, sync, 410)
}
