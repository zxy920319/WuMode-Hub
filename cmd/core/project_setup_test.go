package main

import (
	"bytes"
	"encoding/json"
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func checkProjectSetup(t *testing.T, s *ownerServer, key, bare string) {
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	project := uuid.New()
	shared := strings.HasPrefix(key, "SPACE")
	git := strings.HasSuffix(key, "GIT")
	session := func() (string, uuid.UUID) {
		token, err := s.store.OpenBrowserSession(ctx)
		must(err)
		who, err := s.store.Resolve(ctx, token)
		must(err)
		return who.SessionID, uuid.MustParse(who.ActorID)
	}
	id, actor := session()
	call := func(path string, data any, want int) []byte {
		t.Helper()
		raw, err := json.Marshal(data)
		must(err)
		method := "POST"
		if data == nil {
			method = "GET"
		}
		req := httptest.NewRequestWithContext(ctx, method, boardPath+"/"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		switch path {
		case "memory":
			s.browserMemory(rec, req, id)
		case "work":
			s.personalMemory(rec, req, uuid.MustParse(id))
		default:
			s.workspacePanel(rec, req, actor)
		}
		if rec.Code != want {
			t.Fatalf("%s got %d want %d %.150s", path, rec.Code, want, rec.Body.String())
		}
		return rec.Body.Bytes()
	}
	var pending *wishSetup
	setup := func() map[string]any {
		var rows []struct {
			ID         uuid.UUID
			Setup      map[string]any
			Wish       *wishSetup
			Row        int `json:"row_version"`
			Repository repoSetting
		}
		must(json.Unmarshal(call("workspace", nil, 200), &rows))
		for _, row := range rows {
			if row.ID == project {
				if row.Row != 1 || (row.Repository.URL != "") != git {
					t.Fatal("unexpected project replay or repository")
				}
				pending = row.Wish
				return row.Setup
			}
		}
		t.Fatal("missing project")
		return nil
	}
	memory := func(action string) map[string]any { return map[string]any{"Project": project, "Action": action} }
	head, err := s.localMemory.Head(ctx)
	must(err)
	c := panelCommand{Action: "project", Kind: "general", Project: project, Name: key, Key: key, Description: "Organize photos in 50 lines", Repository: &repoSetting{Branch: "main", Strategy: "merge"}}
	if git {
		c.Repository.URL = "https://github.com/example/" + key + ".git"
	}
	if shared {
		c.SetupSpace = "wumode"
		c.ReviewDraft = true
	}
	withWish := strings.Contains(key, "WISH")
	if withWish {
		w := wishCommand{ID: uuid.New(), Request: uuid.New(), Action: "create", Original: "private health condition"}
		call("workspace/wishes", w, 204)
		c.SetupWish = &wishSetup{ID: w.ID, Expected: 1, wishContribution: wishContribution{Summary: "walk outdoors", Contribution: "organize walking photos", Verification: "photo diary"}}
	}
	call("workspace", c, 204)
	call("workspace", c, 204) // lost response
	if (setup() != nil) != shared {
		t.Fatal("incorrect intent")
	}
	if (pending != nil) != withWish {
		t.Fatal("wrong wish intent")
	}
	if withWish {
		if pending.Expected != 2 || pending.ID != c.SetupWish.ID {
			t.Fatal("bad checkpoint")
		}
		if o := call("workspace/overview/"+project.String(), nil, 200); bytes.Contains(o, []byte("walk outdoors")) || bytes.Contains(o, []byte("private health")) {
			t.Fatal("premature grant")
		}
		changed := c
		changed.SetupWish = nil
		call("workspace", changed, 409)
		link := wishCommand{ID: pending.ID, Request: uuid.New(), Action: "share", Expected: 1, Project: &project, wishContribution: pending.wishContribution}
		call("workspace/wishes", link, 409)
		id, actor = session()
		setup()
		if pending == nil || pending.Expected != 2 {
			t.Fatal("missing recovery")
		}
		link.Expected = pending.Expected
		call("workspace/wishes", link, 204)
		call("workspace/wishes", link, 204)
		call("workspace", c, 204)
		setup()
		if pending != nil {
			t.Fatal("setup replayed")
		}
	}
	call("memory", memory("charter"), http.StatusForbidden)
	if shared {
		changed := c
		changed.SetupSpace = "other"
		call("workspace", changed, 409)
		call("memory", memory("enable"), 204)
		list := call("work", memory("space_list"), 200)
		if !bytes.Contains(list, []byte(`"SetupSpace":"wumode"`)) || !bytes.Contains(list, []byte(`"Before":[]`)) {
			t.Fatalf("missing intent or premature membership %.450s", list)
		}
		in := memory("space_preview")
		in["Space"], in["Commit"] = "wumode", head
		var preview struct{ Preview string }
		must(json.Unmarshal(call("work", in, 200), &preview))
		request := uuid.New()
		in["Action"], in["RequestID"], in["Confirm"], in["Decision"], in["Preview"] = "space_apply", request, true, "explicit", preview.Preview
		lock := filepath.Join(bare, "refs", "heads", "main.lock")
		must(os.WriteFile(lock, nil, 0600))
		call("work", in, 200)
		must(os.Remove(lock))
		id, actor = session()
		if got := setup(); got["pending"] != request.String() || got["review"] != true {
			t.Fatal("lost checkpoint", got)
		}
		receipt := memory("receipt")
		receipt["Receipt"] = request
		call("work", receipt, 403)
		call("memory", memory("enable"), 204)
		var result struct{ Commit, Status string }
		must(json.Unmarshal(call("work", receipt, 200), &result))
		if result.Commit == head || result.Status != "searchable" || setup() != nil {
			t.Fatal("not confirmed", result)
		}
		head = result.Commit
		call("work", receipt, 200)
	}
	id, actor = session()
	var overview overview
	must(json.Unmarshal(call("workspace/overview/"+project.String(), nil, 200), &overview))
	if strings.Contains(string(overview.WishGoals), "photo diary") != withWish || strings.Contains(string(overview.WishGoals), "private health") || pending != nil {
		t.Fatal("wrong contribution")
	}
	if overview.ID != project || overview.Goal != c.Description || overview.InstructionRevision != "" || len(overview.Rules) == 0 {
		t.Fatal("unexpected first overview")
	}
	if raw := call("workspace/"+project.String(), nil, 200); string(raw) != "[]" {
		t.Fatal("unexpected docs")
	}
	call("memory", memory("charter"), 403)
	call("memory", memory("enable"), 204)
	var ref struct {
		Shared struct {
			Status, Commit string
			ID             string `json:"document_id"`
		} `json:"shared_charter"`
	}
	must(json.Unmarshal(call("memory", memory("charter"), 200), &ref))
	var members struct {
		Before []string
		Commit string
	}
	must(json.Unmarshal(call("work", memory("space_list"), 200), &members))
	if members.Commit != head || shared && (strings.Join(members.Before, ",") != "wumode" || ref.Shared.Status != "verified" || ref.Shared.ID != "reference:wumode-collaboration" || ref.Shared.Commit != head) || !shared && (len(members.Before) != 0 || ref.Shared.Status != "unconfigured") {
		t.Fatal("wrong sources", members, ref)
	}
	t.Logf("first session %s project=%s source=%s status=%s commit=%s", key, project, ref.Shared.ID, ref.Shared.Status, members.Commit)
}
