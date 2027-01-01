package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/filestore"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Exercise the installed CLI in TestBusinessSessionCLI's repository-free
// project. The deliverable is the CSV itself, not a path on the first device.
func testUnboundDelivery(t *testing.T, run func(uuid.UUID, bool, string, ...string) []byte, project, chat, other uuid.UUID, beforeFile, loseComplete *atomic.Bool) func() {
	t.Helper()
	if _, ok := os.LookupEnv("WUMODE_FILE_WEBDAV"); ok {
		t.Fatal("unset WebDAV for the disposable file test")
	}
	root := t.TempDir()
	t.Setenv("WUMODE_FILE_ROOT", root)
	t.Setenv("WUMODE_FILE_VOLUME", "journey")
	if err := os.WriteFile(filepath.Join(root, ".wumode-volume"), []byte("journey"), 0600); err != nil {
		t.Fatal(err)
	}
	send := func(session uuid.UUID, action string, req remote.Request, ok bool) []byte {
		t.Helper()
		input, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		return run(session, ok, string(input), "--project", project.String(), action)
	}
	call := func(session uuid.UUID, action string, req remote.Request) remote.Response {
		t.Helper()
		data := send(session, action, req, true)
		var result remote.Response
		if err := json.Unmarshal(data, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	id := uuid.New()
	create := remote.Request{Kind: "task", Object: id, Key: uuid.New(), Task: json.RawMessage(`{
		"Title":"Restock","Goal":"Return a downloadable shortage CSV","Description":"每种杯子备齐 12 件。红杯 3，白杯 13，青杯 8。","Tags":[],
		"Plan":{"Type":"general","Prepared":true,"Criteria":["CSV of shortages in descending order and total"]}
	}`)}
	first := call(chat, "manage", create)
	if replay := call(chat, "manage", create); replay.TicketKey != first.TicketKey || replay.Version != first.Version {
		t.Fatal("duplicate task")
	}
	lookup := remote.Request{Ticket: id}
	view := call(chat, "context", lookup)
	var context struct {
		Repository json.RawMessage
		Ready      bool
		Ticket     struct {
			Definition struct{ Goal, Description string }
		}
	}
	if json.Unmarshal(view.Context, &context) != nil || !bytes.Equal(context.Repository, []byte("null")) || !context.Ready || view.Snapshot == nil {
		t.Fatal("expected a ready task without a repository")
	}
	req := remote.Request{Ticket: id, Key: uuid.New(), Snapshot: *view.Snapshot, Version: view.Version}
	req.Version = call(chat, "claim", req).Version
	req.Key, req.Workspace = uuid.New(), json.RawMessage(`{"checkout":"isolated"}`)
	started := call(chat, "start", req)
	if started.Execution == nil {
		t.Fatal("missing execution")
	}
	req = remote.Request{Ticket: id, Snapshot: *view.Snapshot, Execution: *started.Execution, Version: started.Version, Key: uuid.New(), Summary: "Checked all three stock counts"}
	req.Version = call(chat, "report", req).Version
	const expected = "颜色,补货数量\r\n红杯,9\r\n青杯,4\r\n合计,13\r\n"
	result := expected
	if context.Ticket.Definition.Goal != "Return a downloadable shortage CSV" {
		t.Fatal("missing user goal")
	}
	if os.Getenv("WUMODE_JOURNEY_MODEL") != "" {
		answer := journeyAnswer(t, context.Ticket.Definition.Description+" Return shortages only as JSON integers red, white, teal and total. Never use negative shortages.")
		if white, ok := answer["white"]; !ok || len(answer) != 4 || white != 0 {
			t.Fatal("model included surplus")
		}
		result = fmt.Sprintf("颜色,补货数量\r\n红杯,%d\r\n青杯,%d\r\n合计,%d\r\n", answer["red"], answer["teal"], answer["total"])
		if result != expected {
			t.Fatal("incorrect live shortage calculation")
		}
		t.Log("local model calculated shortages from the retrieved request")
	} else {
		t.Log("deterministic CSV fixture, no model inference")
	}
	file, fileVersion := uuid.New(), uuid.New()
	fileReq := func(action string, input db.FileInput) remote.Request {
		task, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		return remote.Request{Kind: action, Key: uuid.New(), Object: file, Task: task}
	}
	put := fileReq("put", db.FileInput{Version: fileVersion, Name: "restock.csv", Target: id, Kind: "delivery", Data: []byte(result)})
	list := fileReq("list", db.FileInput{Target: id, Kind: "delivery"})
	list.Object = uuid.Nil
	beforeFile.Store(true)
	send(chat, "files", put, false)
	if beforeFile.Load() || string(call(other, "files", list).Context) != "[]" {
		t.Fatal("file visible before commit")
	}
	call(chat, "files", put)
	call(chat, "files", put)
	req.Key, req.Summary, req.Evidence = uuid.New(), "Restock 13 cups", map[string]string{"AC-1": result, "goal.status": "achieved", "goal.result": "restock.csv", "goal.evidence": file.String() + "/" + fileVersion.String(), "goal.gaps": "none"}
	loseComplete.Store(true)
	send(chat, "complete", req, false)
	committed := call(other, "context", lookup)
	if loseComplete.Load() || committed.State != "done" {
		t.Fatal("lost response was not committed")
	}
	call(chat, "complete", req)
	done := call(other, "context", lookup)
	if done.State != "done" || done.Session == view.Session || done.Version != committed.Version {
		t.Fatal("completion not visible in another session")
	}
	var trace struct {
		Ticket   uuid.UUID
		Outcomes []struct{ Evidence map[string]string }
	}
	if json.Unmarshal(call(other, "evidence", lookup).Evidence, &trace) != nil || trace.Ticket != id || len(trace.Outcomes) != 1 || trace.Outcomes[0].Evidence["AC-1"] != expected || trace.Outcomes[0].Evidence["goal.evidence"] != file.String()+"/"+fileVersion.String() {
		t.Fatal("missing, changed or duplicated CSV")
	}
	var rows []struct {
		File    uuid.UUID `json:"file_id"`
		Version uuid.UUID `json:"version_id"`
	}
	if json.Unmarshal(call(other, "files", list).Context, &rows) != nil || len(rows) != 1 || rows[0].File != file || rows[0].Version != fileVersion {
		t.Fatal("expected exactly one delivery version")
	}
	wrong := fileReq("get", db.FileInput{Version: uuid.New()})
	if !bytes.Contains(send(other, "files", wrong, false), []byte("404")) {
		t.Fatal("wrong version not rejected")
	}
	get := fileReq("get", db.FileInput{Version: rows[0].Version})
	var got db.FileInput
	if json.Unmarshal(call(other, "files", get).Context, &got) != nil || got.Version != fileVersion || got.Name != "restock.csv" || got.SHA != filestore.Digest(got.Data) {
		t.Fatal("invalid download")
	}
	parsed, err := csv.NewReader(bytes.NewReader(got.Data)).ReadAll()
	if err != nil || !reflect.DeepEqual(parsed, [][]string{{"颜色", "补货数量"}, {"红杯", "9"}, {"青杯", "4"}, {"合计", "13"}}) {
		t.Fatal("incorrect downloaded CSV")
	}

	// Only Prepared changes. A valid draft cannot advance without a binding.
	code := uuid.New()
	codePlan := func(prepared bool, version int64) remote.Request {
		task, err := json.Marshal(map[string]any{
			"Title": "Restock script", "Description": "Compute shortages", "Tags": []string{},
			"Plan": map[string]any{"Type": "code", "Prepared": prepared, "WorkBranch": "feature/restock", "TargetBranch": "main", "Criteria": []string{"Outputs total"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return remote.Request{Kind: "task", Object: code, Key: uuid.New(), Task: task, Version: version}
	}
	version := call(chat, "manage", codePlan(false, 0)).Version
	if !bytes.Contains(send(chat, "manage", codePlan(true, version), false), []byte("HTTP 400")) {
		t.Fatal("expected invalid code plan")
	}
	draft := call(other, "context", remote.Request{Ticket: code})
	var check struct {
		Ready  bool
		Ticket struct {
			Type     string
			Prepared bool
			Gate     string `json:"completion_gate"`
		}
	}
	if json.Unmarshal(draft.Context, &check) != nil || draft.Version != version || check.Ready || check.Ticket.Prepared || check.Ticket.Type != "code" || check.Ticket.Gate != "merged" {
		t.Fatal("unbound code plan changed state or lost the merge gate")
	}
	t.Log("Unbound project: retrieved CSV once across sessions, code preparation rejected with merge gate intact")
	return func() {
		if !bytes.Contains(send(other, "files", get, false), []byte("401")) {
			t.Fatal("revoked file access was not rejected")
		}
	}
}
