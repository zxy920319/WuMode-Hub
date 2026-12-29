package main

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Exercise the installed CLI in TestBusinessSessionCLI's repository-free
// project. The deliverable is the CSV itself, not a path on the first device.
func testUnboundDelivery(t *testing.T, run func(uuid.UUID, bool, string, ...string) []byte, project, chat, other uuid.UUID) {
	t.Helper()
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
	call(chat, "manage", remote.Request{Kind: "task", Object: id, Key: uuid.New(), Task: json.RawMessage(`{
		"Title":"Restock","Description":"每种杯子备齐 12 件。红杯 3，白杯 13，青杯 8。","Tags":[],
		"Plan":{"Type":"general","Prepared":true,"Criteria":["CSV of shortages in descending order and total"]}
	}`)})
	lookup := remote.Request{Ticket: id}
	view := call(chat, "context", lookup)
	var context struct {
		Repository json.RawMessage
		Ready      bool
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
	const csv = "颜色,补货数量\r\n红杯,9\r\n青杯,4\r\n合计,13\r\n"
	req.Key, req.Summary, req.Evidence = uuid.New(), "Restock 13 cups", map[string]string{"AC-1": csv}
	call(chat, "complete", req)
	call(chat, "complete", req)
	done := call(other, "context", lookup)
	if done.State != "done" || done.Session == view.Session {
		t.Fatal("completion not visible in another session")
	}
	var trace struct {
		Ticket   uuid.UUID
		Outcomes []struct{ Evidence map[string]string }
	}
	if json.Unmarshal(call(other, "evidence", lookup).Evidence, &trace) != nil || trace.Ticket != id || len(trace.Outcomes) != 1 || trace.Outcomes[0].Evidence["AC-1"] != csv {
		t.Fatal("missing, changed or duplicated CSV")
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
}
