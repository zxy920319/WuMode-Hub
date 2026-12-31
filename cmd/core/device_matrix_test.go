package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	"github.com/zxy920319/WuMode-Hub/internal/desktop"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Exercise the actual P13 project bundles and HTTP handler in a disposable schema.
func TestDeviceTicketMatrix(t *testing.T) {
	pool := migratedTestPool(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	w := uuid.New()
	store := db.Owners{Pool: pool, Workspace: w}
	must(store.Bootstrap(ctx, uuid.NewString()))
	cookie, err := store.OpenBrowserSession(ctx)
	must(err)
	who, err := store.Resolve(ctx, cookie)
	must(err)
	owner, actor := uuid.MustParse(who.SessionID), uuid.MustParse(who.ActorID)
	h, err := ownerHandler(store, "https://core.test", "")
	must(err)
	h.keys = testKeys{}
	grants := db.Grants{Owners: store, Keys: h.keys}
	p, q := uuid.New(), uuid.New()
	for i, project := range []uuid.UUID{p, q} {
		_, err = db.New(pool).CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: project, ProjectKey: []string{"ONE", "TWO"}[i], Name: "Matrix", DefaultTicketType: "general"})
		must(err)
		_, err = pool.Exec(ctx, "INSERT INTO documents(workspace_id,project_id,id,kind,title,body) VALUES($1,$2,$2,'instruction','','Review work')", w, project)
		must(err)
		_, err = db.New(pool).Publish(ctx, db.PublishParams{WorkspaceID: w, ProjectID: project, ID: project, RowVersion: 1, ActorID: actor, ChangeNote: "initial"})
		must(err)
	}
	native := uuid.New()
	connectWithMemory := func(memory bool, extra ...authority.Scope) db.DeviceBundle {
		var raw [32]byte
		rand.Read(raw[:])
		hash := sha256.Sum256(raw[:])
		must(grants.ApproveDevice(ctx, owner, db.Consent{Challenge: hex.EncodeToString(hash[:]), Label: "Same label", MemoryRead: memory, Projects: []uuid.UUID{p, q}, Scopes: append([]authority.Scope{authority.Read, authority.Claim, authority.ExecutionStart, authority.ExecutionReport, authority.ExecutionComplete, authority.PlanWrite}, extra...)}))
		bundle, err := grants.Connect(ctx, hex.EncodeToString(raw[:]), native, "/work", "main")
		must(err)
		return bundle
	}
	connect := func(extra ...authority.Scope) db.DeviceBundle { return connectWithMemory(false, extra...) }
	a, b := connect(), connect()
	// No testing.T calls in request: concurrent attempts report back to the test goroutine.
	request := func(action, key string, in remote.Request) *httptest.ResponseRecorder {
		buf, _ := json.Marshal(in)
		r := httptest.NewRequest("POST", remote.Prefix+action, bytes.NewReader(buf))
		r.Host = "core.test"
		r.TLS = &tls.ConnectionState{}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "https://core.test")
		r.Header.Set("WuMode-Version", remote.Version)
		r.Header.Set("Authorization", "Bearer "+key)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, r)
		return rr
	}
	send := func(t *testing.T, action, key string, in remote.Request, want int) remote.Response {
		t.Helper()
		rr := request(action, key, in)
		if rr.Code != want {
			t.Fatalf("%s got %d want %d", action, rr.Code, want)
		}
		if want == 429 && in.Kind == "milestone_candidate" {
			var problem struct {
				Code                     string `json:"machine_code"`
				Retry                    int    `json:"retry_after"`
				State, Next, Stage, Auth string
			}
			if json.Unmarshal(rr.Body.Bytes(), &problem) != nil || problem.Code != "GITHUB_RATE_LIMITED" || problem.Retry < 1 || rr.Header().Get("Retry-After") != strconv.Itoa(problem.Retry) || problem.Stage != in.Kind || problem.Auth != "public_no_app" || problem.State != "pending_verification" || problem.Next != "retry_same_request" || bytes.Contains(rr.Body.Bytes(), []byte("private")) {
				t.Fatal("missing or unsafe recovery response")
			}
		}
		var out remote.Response
		if want == 200 && json.Unmarshal(rr.Body.Bytes(), &out) != nil {
			t.Fatal("invalid receipt")
		}
		return out
	}
	status := func(t *testing.T, d db.DeviceBundle, project uuid.UUID, thread string) remote.Response {
		t.Helper()
		return send(t, "status", d.Hub[project], remote.Request{Project: project, Native: thread}, 200)
	}
	t.Run("agent draft isolation", func(t *testing.T) {
		manager := connect(authority.ProjectManage)
		read := remote.Request{Native: native.String(), Project: p, Kind: "foundation_draft"}
		write := remote.Request{Native: native.String(), Project: p, Kind: "foundation_patch", Key: uuid.New(),
			Task: json.RawMessage(`{"confirmed":true,"items":{"boundary":{"source":"manual","state":"accept","text":"Laundry only"}}}`)}
		send(t, "manage", a.Hub[p], read, 403)
		send(t, "manage", a.Hub[p], write, 403)
		send(t, "manage", manager.Hub[p], write, 200)
		send(t, "manage", manager.Hub[p], write, 200)
		other := connect(authority.ProjectManage)
		reply := send(t, "manage", other.Hub[p], read, 200)
		var draft agentDraft
		must(json.Unmarshal(reply.Context, &draft))
		if draft.Version != 1 || draft.Items["boundary"].Text != "Laundry only" {
			t.Fatal("missing answer")
		}
		read.Project = q
		if bytes.Contains(send(t, "manage", manager.Hub[q], read, 200).Context, []byte("Laundry")) {
			t.Fatal("project leak")
		}
		ordinary := remote.Request{Native: native.String(), Project: p, Kind: "foundations"}
		if bytes.Contains(send(t, "manage", other.Hub[p], ordinary, 200).Context, []byte("Laundry")) {
			t.Fatal("unpublished answer")
		}
	})
	startWithChecks := func(t *testing.T, device db.DeviceBundle, project uuid.UUID, specs []uuid.UUID, checks map[string]db.CheckTarget, goals ...string) remote.Request {
		t.Helper()
		id := uuid.New()
		post := func(path string, data any) {
			buf, _ := json.Marshal(data)
			r := httptest.NewRequest("POST", boardPath+path, bytes.NewReader(buf))
			r.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h.board(rec, r, actor)
			if rec.Code != 204 {
				t.Fatalf("board %s %d", path, rec.Code)
			}
		}
		post("", map[string]any{"ID": id, "Project": project, "Title": "Shared work"})
		var goal *string
		if len(goals) > 0 {
			goal = &goals[0]
		}
		post("/edit", db.BoardEdit{ID: id, Goal: goal, Project: project, Version: 1, Request: uuid.New(), Title: "Shared work", Description: "Verify delivery", Tags: []string{}, Plan: &db.BoardPlan{Type: "general", Prepared: true, Criteria: []string{"Works"}, Specs: specs, Checks: checks}})
		token := device.Hub[project]
		in := remote.Request{Native: native.String(), Project: project, Ticket: id}
		c := send(t, "context", token, in, 200)
		in.Snapshot, in.Version, in.Key = *c.Snapshot, c.Version, uuid.New()
		in.Version = send(t, "claim", token, in, 200).Version
		in.Workspace, in.Key = json.RawMessage(`{"checkout":"isolated"}`), uuid.New()
		run := send(t, "start", token, in, 200)
		in.Execution, in.Version, in.Key, in.Summary = *run.Execution, run.Version, uuid.New(), "Verified"
		return in
	}
	start := func(t *testing.T, device db.DeviceBundle, project uuid.UUID, goals ...string) remote.Request {
		return startWithChecks(t, device, project, nil, nil, goals...)
	}

	if root := os.Getenv("WUMODE_RELOCATION_CLI"); root != "" {
		t.Run("relocate CLI", func(t *testing.T) {
			d := connectWithMemory(true, authority.VaultManage)
			in := start(t, d, p)
			testRelocationCLI(t, store, root, d, in)
		})
	}
	if root := os.Getenv("WUMODE_DOCTOR_CLI"); root != "" {
		t.Run("doctor CLI", func(t *testing.T) {
			device := connect()
			testDoctorCLI(t, store, root, device, start(t, device, p), q, func() {
				if err := grants.RevokeDevice(ctx, owner, device.Device); err != nil {
					t.Fatal(err)
				}
			})
		})
	}
	t.Run("native document versions", func(t *testing.T) {
		device := connect(authority.InstructionPublish)
		edit := remote.Request{Kind: "instruction", Project: q, Native: native.String(), Object: q, Version: 2, Key: uuid.New(), Summary: "Draft one"}
		send(t, "manage", device.Hub[q], edit, 200)
		send(t, "manage", device.Hub[q], edit, 200)
		edit.Key = uuid.New()
		send(t, "manage", device.Hub[q], edit, 409)
		edit.Version, edit.Summary, edit.Key = 3, "Draft two", uuid.New()
		send(t, "manage", device.Hub[q], edit, 200)
		read := func(rev int64, draft, published int64) {
			fresh := connect()
			task, _ := json.Marshal(sourceQuery{Document: q, Revision: rev})
			out := send(t, "manage", fresh.Hub[q], remote.Request{Kind: "document_sources", Native: uuid.NewString(), Project: q, Task: task}, 200)
			var view sourceList
			must(json.Unmarshal(out.Context, &view))
			if len(view.Entries) != 1 || view.Entries[0].ID != q.String() || view.Entries[0].Draft != draft || view.Entries[0].Published != published || view.Entries[0].Pinned != rev {
				t.Fatal(view)
			}
		}
		read(1, 4, 1)
		edit.Kind, edit.Version, edit.Summary, edit.Key = "publish_instruction", 4, "Explicit publication", uuid.New()
		send(t, "manage", a.Hub[q], edit, 403)
		send(t, "manage", device.Hub[q], edit, 200)
		send(t, "manage", device.Hub[q], edit, 200)
		read(1, 5, 2)
		read(2, 5, 2)
	})
	t.Run("document sources", func(t *testing.T) {
		device := connect()
		in := remote.Request{Kind: "document_sources", Project: p, Native: native.String()}
		out := send(t, "manage", device.Hub[p], in, 200)
		var view sourceList
		must(json.Unmarshal(out.Context, &view))
		if len(view.Entries) != 2 || view.Entries[0].ID != view.Entries[1].ID || view.Entries[0].Kind == view.Entries[1].Kind || view.Status["memory"] != "restricted" || view.Status["git"] != "restricted" {
			t.Fatal(view)
		}
		in.Task, _ = json.Marshal(sourceQuery{Intent: "Instructions"})
		out = send(t, "manage", device.Hub[p], in, 200)
		must(json.Unmarshal(out.Context, &view))
		if view.Plan == nil || view.Plan.State != "preview" || len(view.Plan.Items) != 1 || view.Plan.Items[0].ID != p.String() {
			t.Fatal(view)
		}
		in.Task, _ = json.Marshal(sourceQuery{Document: p, Revision: 1})
		out = send(t, "manage", device.Hub[p], in, 200)
		must(json.Unmarshal(out.Context, &view))
		if len(view.Entries) != 1 || view.Entries[0].Pinned != 1 || view.Entries[0].Published != 1 || view.Entries[0].Draft == 0 {
			t.Fatal(view)
		}
		must(grants.RevokeDevice(ctx, owner, device.Device))
		rr := request("manage", device.Hub[p], in)
		if (rr.Code != 403 && rr.Code != 401) || bytes.Contains(rr.Body.Bytes(), []byte("Matrix")) {
			t.Fatal(rr.Code)
		}
	})
	t.Run("document lifecycle", func(t *testing.T) {
		device := connect()
		source, other, shared := uuid.New(), uuid.New(), uuid.New()
		const body = "Review each child\nKeep all evidence"
		for _, id := range []uuid.UUID{source, other, shared} {
			project := q
			if id == shared {
				project = p
			}
			_, err := pool.Exec(ctx, "INSERT INTO documents(workspace_id,project_id,id,kind,title,body) VALUES($1,$2,$3,'spec',$4,$5)", w, project, id, "Prior "+id.String(), body)
			must(err)
			_, err = db.New(pool).Publish(ctx, db.PublishParams{WorkspaceID: w, ProjectID: project, ID: id, RowVersion: 1, ActorID: actor, ChangeNote: "initial"})
			must(err)
		}
		_, err := pool.Exec(ctx, `INSERT INTO project_charters(workspace_id,project_id,slot,version,request_id,actor_id,source_project,document_id,revision,reason)
 VALUES($1,$2,'inherited',1,$3,$4,$5,$6,1,'shared')`, w, q, uuid.New(), actor, p, shared)
		must(err)
		change := func(id uuid.UUID, version int64, task any, want int) remote.Request {
			raw, _ := json.Marshal(task)
			in := remote.Request{Kind: "document_relation", Object: id, Project: q, Native: native.String(), Version: version, Task: raw, Key: uuid.New(), Summary: "Local annotation"}
			send(t, "manage", device.Hub[q], in, want)
			return in
		}
		lookup := func(query sourceQuery) sourceList {
			raw, _ := json.Marshal(query)
			out := send(t, "manage", device.Hub[q], remote.Request{Kind: "document_sources", Project: q, Native: native.String(), Task: raw}, 200)
			var v sourceList
			must(json.Unmarshal(out.Context, &v))
			return v
		}
		if view := lookup(sourceQuery{Document: shared}); view.Usage != nil || len(view.Entries) != 0 {
			t.Fatal(view)
		}
		change(source, 0, map[string]any{"action": "link", "revision": 1, "inherited": 1}, 200)
		unlink := change(source, 1, map[string]any{"action": "unlink", "undo": 1}, 200)
		send(t, "manage", device.Hub[q], unlink, 200)
		var original string
		must(pool.QueryRow(ctx, `SELECT r.body FROM project_charters a JOIN document_revisions r
 ON (r.workspace_id,r.project_id,r.document_id,r.revision)=(a.workspace_id,a.source_project,a.document_id,a.revision)
 WHERE a.project_id=$1 AND a.document_id=$2`, q, shared).Scan(&original))
		if original != body {
			t.Fatal("shared original changed")
		}
		replace := func(target uuid.UUID) any {
			return map[string]any{"action": "replace", "revision": 1, "target": target, "target_revision": 1, "clause": "Review each child"}
		}
		change(source, 1, replace(other), 409)
		in := change(source, 2, replace(other), 200)
		send(t, "manage", device.Hub[q], in, 200)
		change(other, 3, replace(source), 400)
		change(source, 3, map[string]any{"action": "replace", "revision": 1, "target": other, "target_revision": 1, "clause": "each child"}, 409)
		view := lookup(sourceQuery{Document: source, Revision: 1})
		if view.Usage == nil || view.Usage.Relations.Version != 3 || len(view.Usage.Relations.Active) != 1 || view.Usage.Relations.Active[0].Clause != "Review each child" || len(view.Usage.Relations.History) != 3 {
			t.Fatal(view.Usage)
		}
		c := panelCommand{Action: "document", Project: q, ID: source, Kind: "spec", Version: 2, Title: "Current", Body: body}
		_, err = h.panelMutation(ctx, pool, actor, c)
		must(err)
		byName := lookup(sourceQuery{Query: "Prior " + source.String()})
		if len(byName.Entries) != 1 || byName.Entries[0].Title != "Current" || byName.Entries[0].ID != source.String() {
			t.Fatal(byName)
		}
		c.Version, c.Archived = 3, true
		_, err = h.panelMutation(ctx, pool, actor, c)
		must(err)
		view = lookup(sourceQuery{Document: source, Revision: 1})
		if len(view.Entries) != 1 || !view.Entries[0].Archived || view.Entries[0].Title != "Prior "+source.String() {
			t.Fatal(view)
		}
		c.Archived = false
		if _, err = h.panelMutation(ctx, pool, actor, c); err == nil {
			t.Fatal("stale restore")
		}
		c.Version = 4
		_, err = h.panelMutation(ctx, pool, actor, c)
		must(err)
		must(pool.QueryRow(ctx, "SELECT body FROM document_revisions WHERE document_id=$1 AND revision=1", source).Scan(&original))
		if original != body {
			t.Fatal("historical clauses changed")
		}
		running := startWithChecks(t, device, q, []uuid.UUID{source}, nil)
		for _, action := range []string{"overview", "context", "manage"} {
			read := remote.Request{Project: q, Native: native.String()}
			if action != "overview" {
				read.Ticket = running.Ticket
			}
			if action == "manage" {
				read.Kind = "foundations"
			}
			result := send(t, action, device.Hub[q], read, 200)
			type basis struct {
				Project uuid.UUID `json:"project_id"`
				Sources []struct {
					ID       uuid.UUID `json:"document_id"`
					Revision int64
					Body     string
					Fixed    bool
				}
			}
			var v struct {
				Rules basis `json:"rule_basis"`
			}
			if action == "manage" {
				must(json.Unmarshal(result.Context, &v.Rules))
			} else {
				must(json.Unmarshal(result.Context, &v))
			}
			found, linked := false, false
			for _, ref := range v.Rules.Sources {
				if ref.ID == source {
					linked = true
				}
				if ref.ID == shared {
					found = ref.Fixed && ref.Revision == 1 && ((action == "context" && ref.Body == body) || (action != "context" && ref.Body == ""))
				}
			}
			if !found || v.Rules.Project != q || linked != (action != "overview") {
				t.Fatal(action, v)
			}
		}
		view = lookup(sourceQuery{Document: source})
		if view.Usage == nil || !slices.Contains(view.Usage.Adoptions, running.Ticket.String()) || !slices.Contains(view.Usage.Blocking, running.Ticket.String()) {
			t.Fatal("missing adoption", view.Usage)
		}
		c.Version, c.Archived = 5, true
		if affected, err := h.panelMutation(ctx, pool, actor, c); err == nil || !slices.Contains(affected, running.Ticket.String()) {
			t.Fatal("active archive", affected, err)
		}
		must(grants.RevokeDevice(ctx, owner, device.Device))
		rr := request("manage", device.Hub[q], in)
		if (rr.Code != 401 && rr.Code != 403) || bytes.Contains(rr.Body.Bytes(), []byte("Review each child")) {
			t.Fatal("revoked receipt exposed", rr.Code)
		}
		denied := request("context", device.Hub[q], remote.Request{Project: q, Ticket: running.Ticket, Native: native.String()})
		if (denied.Code != 401 && denied.Code != 403) || bytes.Contains(denied.Body.Bytes(), []byte(body)) {
			t.Fatal("stale context", denied.Code)
		}
	})
	t.Run("device_project_and_native_identity", func(t *testing.T) {
		sessions := map[uuid.UUID]bool{}
		for _, d := range []db.DeviceBundle{a, b} {
			for _, project := range []uuid.UUID{p, q} {
				for _, thread := range []string{native.String(), "620ad034-b9ad-427f-b686-4f4aa0bb7142"} {
					s := status(t, d, project, thread)
					if !s.CodexDevice || s.Device != d.Device || s.Session == uuid.Nil || sessions[s.Session] || s.Session != status(t, d, project, thread).Session {
						t.Fatal("session collision or unstable binding")
					}
					sessions[s.Session] = true
				}
			}
		}
		send(t, "status", a.Hub[p], remote.Request{Project: q, Native: native.String()}, 404)
	})

	t.Run("revoke_registration", func(t *testing.T) {
		for _, n := range []int{255, 256, 257, 1024} {
			selected := connect()
			var actor uuid.UUID
			must(pool.QueryRow(ctx, "SELECT actor_id FROM collaboration_sessions WHERE workspace_id=$1 AND device_id=$2 LIMIT 1", w, selected.Device).Scan(&actor))
			_, e := pool.Exec(ctx, `INSERT INTO agent_grants(workspace_id,id,project_id,session_id,verifier,scopes,issued_by,expires_at,codex_device)
              SELECT r.workspace_id,gen_random_uuid(),r.project_id,r.id,sha256(gen_random_uuid()::text::bytea),ARRAY['read'],$3,now()+interval '1 day',true
              FROM (SELECT * FROM collaboration_sessions WHERE workspace_id=$1 AND device_id=$2 LIMIT 1) r CROSS JOIN generate_series(1,$4::int)`, w, selected.Device, owner, n-2)
			must(e)
			count := func(device uuid.UUID) int {
				var total int
				must(pool.QueryRow(ctx, `SELECT count(*) FROM agent_grants g JOIN collaboration_sessions s ON (s.workspace_id,s.project_id,s.id)=(g.workspace_id,g.project_id,g.session_id) WHERE s.workspace_id=$1 AND s.device_id=$2 AND g.revoked_at IS NULL`, w, device).Scan(&total))
				return total
			}
			settings, e := grants.Settings(ctx)
			must(e)
			edit := db.AccessEdit{Device: selected.Device, RevokeProjects: actor, Revision: settings.Revision}
			wrong := edit
			wrong.RevokeProjects = uuid.New()
			if grants.EditAccess(ctx, owner, wrong) == nil || count(selected.Device) != n {
				t.Fatal("unrelated actor", n, count(selected.Device))
			}
			before := count(a.Device)
			must(grants.EditAccess(ctx, owner, edit))
			if count(selected.Device) != 0 || count(a.Device) != before || grants.EditAccess(ctx, owner, edit) == nil {
				t.Fatal("non-atomic revoke", n)
			}
			t.Log("verified", n)
		}
	})
	t.Run("edit_and_merge_while_running", func(t *testing.T) {
		primary, old := connect(), connect()
		work := start(t, old, p)
		before := status(t, old, p, native.String())
		settings, e := grants.Settings(ctx)
		must(e)
		edit := db.AccessEdit{Device: primary.Device, Revision: settings.Revision, Merge: []uuid.UUID{old.Device}, Label: "Workstation"}
		must(grants.EditAccess(ctx, owner, edit))
		if grants.EditAccess(ctx, owner, edit) == nil {
			t.Fatal("stale edit")
		}
		after := status(t, old, p, native.String())
		if before.Session != after.Session || before.Device != after.Device {
			t.Fatal("identity changed")
		}
		send(t, "report", old.Hub[p], work, 200)
		settings, e = grants.Settings(ctx)
		must(e)
		var anchor uuid.UUID
		for _, grant := range settings.Grants {
			if grant.Session == status(t, primary, p, native.String()).Session {
				anchor = grant.ID
			}
		}
		if anchor == uuid.Nil {
			t.Fatal("missing anchor")
		}
		third := uuid.New()
		_, e = db.New(pool).CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: third, ProjectKey: "THREE", Name: "Third", DefaultTicketType: "general"})
		must(e)
		delta := db.AccessChange{Device: primary.Device, Project: third, Anchor: anchor, Memory: true, Scopes: []authority.Scope{authority.Read}, Expires: time.Now().UTC().Truncate(time.Second).Add(time.Hour)}
		must(grants.EditAccess(ctx, owner, db.AccessEdit{Device: primary.Device, Revision: settings.Revision, Changes: []db.AccessChange{delta}}))
		if _, e := grants.PickupBusinessAccess(ctx, old.Hub[p], primary.Device, p, native, uuid.Nil); e == nil {
			t.Fatal("alias crossed device")
		}
		added, e := grants.PickupBusinessAccess(ctx, primary.Hub[p], primary.Device, p, native, uuid.Nil)
		must(e)
		if added.Device != primary.Device || len(added.Hub) != 1 || added.Receipt == uuid.Nil {
			t.Fatal("sync")
		}
		_, e = grants.PickupBusinessAccess(ctx, primary.Hub[p], primary.Device, p, native, added.Receipt)
		must(e)
		status(t, added, third, native.String())
		must(grants.CheckMemory(ctx, primary.Device, third, added.Memory[third]))
		settings, e = grants.Settings(ctx)
		must(e)
		delta.Grant = anchor
		delta.Project = p
		delta.Memory = false
		must(grants.EditAccess(ctx, owner, db.AccessEdit{Device: primary.Device, Revision: settings.Revision, Changes: []db.AccessChange{delta}}))
		if bytes.Contains(status(t, primary, p, native.String()).Context, []byte("execution:start")) {
			t.Fatal("scope retained")
		}
		settings, e = grants.Settings(ctx)
		must(e)
		delta.Remove = true
		must(grants.EditAccess(ctx, owner, db.AccessEdit{Device: primary.Device, Revision: settings.Revision, Changes: []db.AccessChange{delta}}))
		status(t, old, p, native.String())
	})
	t.Run("milestone baseline", func(t *testing.T) {
		id, child := uuid.New(), uuid.New()
		call := func(action string, in remote.Request, want int) remote.Response {
			in.Native, in.Project = native.String(), p
			return send(t, action, a.Hub[p], in, want)
		}
		call("manage", remote.Request{Object: id, Key: uuid.New(), Kind: "task", Task: json.RawMessage(`{"Title":"baseline","Tags":[],"Goal":"verify","Plan":{"Type":"milestone","Criteria":["watch"]}}`)}, 200)
		call("manage", remote.Request{Object: child, Key: uuid.New(), Kind: "task", Task: json.RawMessage(`{"Title":"noncode","Tags":[],"Move":true,"Parent":"` + id.String() + `"}`)}, 200)
		current := call("context", remote.Request{Ticket: id}, 200)
		write := remote.Request{Object: id, Key: uuid.New(), Kind: "milestone_baseline", Snapshot: *current.Snapshot,
			Task: json.RawMessage(`{"requirements":"r1","contract":"api","verification":"e2e","environment":"test","gaps":["offline"]}`)}
		call("manage", write, 200)
		call("manage", write, 200)
		write.Key = uuid.New()
		call("manage", write, 409)
		read := call("manage", remote.Request{Kind: "milestone_baseline_read", Object: child}, 200)
		var got db.MilestoneBaseline
		if json.Unmarshal(read.Context, &got) != nil || read.Version != 1 || got.MilestoneID != id || got.Contract != "api" || len(got.Gaps) != 1 || got.GitHubID != 0 {
			t.Fatal(string(read.Context))
		}
	})
	t.Run("milestone", func(t *testing.T) {
		testMilestoneTree(t, p, native, func(action string, in remote.Request, want int) remote.Response {
			return send(t, action, a.Hub[p], in, want)
		})
		active := start(t, a, p)
		convert := remote.Request{Native: native.String(), Project: p, Object: active.Ticket, Version: active.Version,
			Kind: "task", Key: uuid.New(), Task: json.RawMessage(`{"Plan":{"Type":"milestone"}}`)}
		send(t, "manage", a.Hub[p], convert, 409)
		sid, _ := registerBoundSession(t, ctx, db.New(pool), w, p, "reader", "test")
		_, reader, err := grants.Issue(ctx, owner, db.GrantRequest{Session: sid, Project: p,
			Scopes: []authority.Scope{authority.Read}, Expires: time.Now().Add(time.Hour)})
		must(err)
		convert.Native, convert.Key = "reader", uuid.New()
		send(t, "manage", reader, convert, 403)
	})
	{
		_, err := pool.Exec(ctx, "INSERT INTO repository_bindings(workspace_id,project_id,binding_id,revision,github_id,full_name,canonical_branch,merge_method) VALUES($1,$2,$3,1,42,'team/result','main','merge')", w, q, uuid.New())
		must(err)
	}
	t.Run("milestone child completion", func(t *testing.T) {
		manager := connect(authority.ProjectManage)
		call := func(action string, in remote.Request, want int) remote.Response {
			t.Helper()
			in.Native, in.Project = native.String(), q
			if in.Key == uuid.Nil && in.Kind != "milestone_progress" && in.Kind != "milestone_results" {
				in.Key = uuid.New()
			}
			return send(t, action, manager.Hub[q], in, want)
		}
		j := progressJourney{t, call, uuid.New()}
		j.crossScopeDependency()
		scope := j.newScope()
		group := scope.create("general", uuid.Nil, "")
		sub := progressJourney{t, call, group}
		producer := sub.create("general", uuid.Nil, "")
		sub.submit(producer)
		leaf := sub.create("general", producer, "")
		c := call("context", remote.Request{Ticket: leaf}, 200)
		call("complete", remote.Request{Ticket: leaf, Version: c.Version, Snapshot: *c.Snapshot, Kind: "milestone_child"}, 409)
		sub.submit(leaf)
		c = call("context", remote.Request{Ticket: leaf}, 200)
		results := make(chan int, 2)
		for range 2 {
			req := remote.Request{Native: native.String(), Project: q, Ticket: leaf, Version: c.Version, Snapshot: *c.Snapshot, Kind: "milestone_child", Key: uuid.New()}
			go func() { results <- request("complete", manager.Hub[q], req).Code }()
		}
		codes := []int{<-results, <-results}
		slices.Sort(codes)
		if !slices.Equal(codes, []int{200, 409}) {
			t.Fatal("concurrent child completions", codes)
		}
		producerCtx := call("context", remote.Request{Ticket: producer}, 200)
		call("complete", remote.Request{Ticket: producer, Version: producerCtx.Version, Snapshot: *producerCtx.Snapshot, Kind: "milestone_child"}, 200)
		g := call("context", remote.Request{Ticket: group}, 200)
		call("complete", remote.Request{Ticket: group, Version: g.Version, Snapshot: *g.Snapshot, Summary: "group", Evidence: map[string]string{"AC-1": "verified"}}, 200)
		if p := scope.read(); !p.Ready || p.Items[0].Result == nil || p.State == "done" {
			t.Fatal("group lost child proof", p.Gaps)
		}
		scope.closeVerified()
		j.mergedBeforeRegistration()
	})
	t.Run("milestone code checkout", func(t *testing.T) {
		id := uuid.New()
		var secondTicket uuid.UUID
		call := func(action string, in remote.Request, want int) remote.Response {
			t.Helper()
			in.Native, in.Project = native.String(), q
			if in.Key == uuid.Nil && (action != "manage" || (in.Kind != "milestone_results" && in.Kind != "milestone_progress")) {
				in.Key = uuid.New()
			}
			token := a.Hub[q]
			if secondTicket != uuid.Nil && in.Ticket == secondTicket && action != "manage" {
				token = b.Hub[q]
			}
			return send(t, action, token, in, want)
		}
		call("manage", remote.Request{Object: id, Kind: "task", Task: json.RawMessage(`{"Title":"baseline","Tags":[],"Goal":"verify","Plan":{"Type":"milestone","Criteria":["watch"]}}`)}, 200)
		deliveryConfig := func(raw string) {
			queries := db.New(pool)
			ledger, err := queries.Fulfillment(ctx, w, q)
			if err != nil {
				t.Fatal(err)
			}
			_, _, err = queries.ChangeDelivery(ctx, db.Command{WorkspaceID: w, ProjectID: q, ActorID: actor}, ledger.Revision, json.RawMessage(raw))
			if err != nil {
				t.Fatal(err)
			}
		}
		deliveryConfig(`{"Action":"template","Targets":{"Extra":{"Kind":"git","Repository":93,"FullName":"team/tool","Branch":"ms/dev"}}}`)
		deliveryConfig(`{"Action":"plan","Version":"one","Tickets":["` + id.String() + `"],"Targets":{"Extra":{}}}`)
		current := call("context", remote.Request{Ticket: id}, 200)
		write := remote.Request{Object: id, Kind: "milestone_baseline", Snapshot: *current.Snapshot,
			Task: json.RawMessage(`{"requirements":"r1","contract":"api","verification":"e2e","environment":"test","gaps":[],"github_id":42,"additional":[{"github_id":93,"repository":"team/tool","branch":"ms/dev","target_branch":"main","base_commit":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","protection":"direct"}],"repository":"team/result","branch":"ms/dev","target_branch":"main","base_commit":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","protection":"direct"}`)}
		call("manage", write, 200)
		var jobs []remote.Request
		for i, branch := range []string{"feature/a", "feature/b"} {
			child := uuid.New()
			if i == 1 {
				secondTicket = child
			}
			call("manage", remote.Request{Object: child, Kind: "task", Task: json.RawMessage(`{"Title":"code","Tags":[],"Move":true,"Parent":"` + id.String() + `","Description":"code","Plan":{"Type":"code","Prepared":true,"WorkBranch":"` + branch + `","Criteria":["unit"]}}`)}, 200)
			current = call("context", remote.Request{Ticket: child}, 200)
			var r db.Requirements
			if json.Unmarshal(current.Context, &r) != nil || r.Inherited != "ms/dev" {
				t.Fatal(string(current.Context))
			}
			start := remote.Request{Ticket: child, Snapshot: *current.Snapshot, Version: current.Version}
			start.Version = call("claim", start, 200).Version
			report := func(path, mode string) json.RawMessage {
				return json.RawMessage(`{"checkout":"` + path + `","github_id":42,"branch":"` + branch + `","target_branch":"ms/dev","base_commit":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","integration_head":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","dirty":false,"milestone_id":"` + id.String() + `","baseline_revision":1,"protection":"` + mode + `"}`)
			}
			start.Workspace = report("/a", "pr")
			call("start", start, 400)
			start.Workspace = report("/a", "direct")
			if i == 1 {
				call("start", start, 409)
				start.Workspace = report("/b", "direct")
			}
			run := call("start", start, 200)
			if run.Device != []uuid.UUID{a.Device, b.Device}[i] {
				t.Fatal("wrong contributor")
			}
			if i == 1 {
				// This child explicitly requires the aggregate PR. Its internal
				// integration remains usable but cannot yet close the ticket.
				deliveryConfig(`{"Action":"plan","RequiredPRs":[51],"Reason":"explicit main PR","Tickets":["` + child.String() + `"]}`)
			}
			jobs = append(jobs, remote.Request{Ticket: child, Snapshot: *current.Snapshot, Version: run.Version, Execution: *run.Execution, Kind: "milestone_result", Summary: "unit ok", Evidence: map[string]string{"AC-1": "verified"}, Task: json.RawMessage(`{"result_commit":"cccccccccccccccccccccccccccccccccccccccc","changed_paths":["file"],"unit_tests":{"status":"passed","command":"go test","evidence":"ok"}}`)})
		}
		jobs[1].Task = bytes.ReplaceAll(jobs[1].Task, []byte("cccccccccccccccccccccccccccccccccccccccc"), []byte("eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"))
		journey := progressJourney{t, call, id}
		downstream := journey.create("general", jobs[0].Ticket, "")
		provider := &integrationFixture{}
		old := http.DefaultTransport
		http.DefaultTransport = provider
		defer func() { http.DefaultTransport = old }()
		for index, job := range jobs {
			call("complete", job, 200)
			res := call("manage", remote.Request{Ticket: job.Ticket, Kind: "milestone_results"}, 200)
			var view db.MilestoneResultView
			if json.Unmarshal(res.Context, &view) != nil || view.Current == nil || view.Current.Target != "ms/dev" {
				t.Fatal(string(res.Context))
			}
			if index == 0 {
				journey.ready(downstream, false, "")
			} else {
				journey.progress(23, "pending_integration")
			}
			in := remote.Request{Ticket: job.Ticket, Snapshot: job.Snapshot, Version: view.Current.Version, Kind: "milestone_integrate", Task: json.RawMessage(`{"result_id":"` + view.Current.ID.String() + `","baseline_revision":1,"before":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","after":"dddddddddddddddddddddddddddddddddddddddd"}`)}
			if index == 1 {
				in.Task = bytes.ReplaceAll(in.Task, []byte("dddddddddddddddddddddddddddddddddddddddd"), []byte("ffffffffffffffffffffffffffffffffffffffff"))
				in.Task = bytes.ReplaceAll(in.Task, []byte("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"), []byte("dddddddddddddddddddddddddddddddddddddddd"))
				provider.second = true
			}
			provider.reject = true
			call("manage", in, 422)
			provider.reject = false
			call("complete", remote.Request{Ticket: job.Ticket, Kind: "milestone_child", Snapshot: job.Snapshot, Version: view.Current.Version}, 422)
			call("manage", in, 200)
			count := provider.calls
			call("manage", in, 200)
			res = call("manage", remote.Request{Ticket: job.Ticket, Kind: "milestone_results"}, 200)
			if json.Unmarshal(res.Context, &view) != nil || view.Status != "integrated" || view.Integration == nil || count == 0 || provider.calls != count {
				t.Fatal(string(res.Context), count, provider.calls)
			}
			state := call("context", remote.Request{Ticket: job.Ticket}, 200).State
			if index == 0 && (!view.Completed || state != "done") || index == 1 && (view.Completed || state != "in_progress") {
				t.Fatal("unexpected completion with explicit gate", index, state)
			}
			if index == 0 {
				journey.ready(downstream, true, "dddddddddddddddddddddddddddddddddddddddd")
				journey.submit(downstream)
				for range 20 {
					journey.submit(journey.create("general", uuid.Nil, ""))
				}
				journey.progress(22, "missing")
			}
		}
		journey.progress(23, "")
		journey.publish(provider)
		journey.closeVerified()
		journey.id = uuid.New()
		call("manage", remote.Request{Object: journey.id, Kind: "task", Task: json.RawMessage(`{"Title":"further","Tags":[],"Goal":"verify","Plan":{"Type":"milestone","Criteria":["watch"]}}`)}, 200)
		fresh := journey.create("general", uuid.Nil, "")
		journey.submit(fresh)
		for _, gate := range []string{"merged", "deployed"} {
			journey.ready(journey.create("general", fresh, gate), false, "")
		}
		inner := journey.create("milestone", uuid.Nil, "")
		childScope := progressJourney{t, call, inner}
		childScope.create("general", uuid.Nil, "")
		if actual := journey.read(); actual.Total != 4 || actual.Implemented != 1 || actual.Ready {
			t.Fatal(actual.Total, actual.Gaps)
		}
		if actual := childScope.read(); actual.Total != 1 || actual.Ready || !slices.Contains(actual.Gaps, "missing_goal") {
			t.Fatal(actual.Total, actual.Gaps)
		}
	})
	t.Run("milestone nested validation", func(t *testing.T) {
		j := progressJourney{t, func(action string, in remote.Request, want int) remote.Response {
			t.Helper()
			in.Native, in.Project = native.String(), q
			if in.Key == uuid.Nil && in.Kind != "milestone_progress" {
				in.Key = uuid.New()
			}
			return send(t, action, a.Hub[q], in, want)
		}, uuid.New()}
		j.nestedValidation()
	})
	t.Run("milestone recovery", func(t *testing.T) {
		token := a.Hub[q]
		j := progressJourney{t, func(action string, in remote.Request, want int) remote.Response {
			t.Helper()
			in.Native, in.Project = native.String(), q
			if in.Key == uuid.Nil && in.Kind != "milestone_progress" {
				in.Key = uuid.New()
			}
			return send(t, action, token, in, want)
		}, uuid.New()}
		j.call("manage", remote.Request{Object: j.id, Kind: "task", Task: json.RawMessage(`{"Title":"recovery","Tags":[],"Goal":"verify","Plan":{"Type":"milestone","Criteria":["watch"]}}`)}, 200)
		group := j.create("general", uuid.Nil, "")
		childScope := progressJourney{t, j.call, group}
		child := childScope.create("general", uuid.Nil, "")
		childScope.submit(child)
		c := j.call("context", remote.Request{Ticket: j.id}, 200)
		// A second operator must see the routing decision without reassigning
		// the original work or mistaking a scope proposal for an approval.
		for _, tc := range []struct{ issue, status, owner string }{
			{"contract", "repair", "milestone"},
			{"omission", "repair", "milestone"},
			{"addition", "scope_decision", "owner"},
			{"release", "pending_release", "milestone"},
		} {
			raw, _ := json.Marshal(db.GoalReview{Manifest: j.read().Manifest, Issue: tc.issue})
			j.call("complete", remote.Request{Kind: "milestone_review", Summary: tc.issue, Task: raw, Ticket: j.id, Version: c.Version, Snapshot: *c.Snapshot}, 200)
			token = b.Hub[q]
			p := j.read()
			if p.Review == nil || p.Review.Issue != tc.issue || p.Review.Status != tc.status || p.Review.Responsibility != tc.owner || p.State == "done" || p.Total != 1 {
				t.Fatal(tc.issue, p.Review, p.State)
			}
			token = a.Hub[q]
		}
		review := db.GoalReview{Manifest: j.read().Manifest, Issue: "ticket", Ticket: child}
		issue, _ := json.Marshal(review)
		j.call("complete", remote.Request{Kind: "milestone_review", Summary: "download failed", Task: issue, Ticket: j.id, Version: c.Version, Snapshot: *c.Snapshot}, 200)
		if p := j.read(); p.Ready || p.Items[0].Status != "repair" || len(p.History) == 0 {
			t.Fatal(p.Gaps, p.History)
		}
		token = b.Hub[q]
		childScope.submit(child)
		c = j.call("context", remote.Request{Ticket: j.id}, 200)
		p := j.read()
		proof := db.GoalReview{Manifest: p.Manifest, Goal: p.Goal, Entry: "archive", Scenarios: []db.GoalScenario{{Criterion: "AC-1", Environment: "lab", Version: "v2", Expected: []string{"A", "B"}, Observed: []string{"A", "B"}, Passed: true, Evidence: "verified"}}}
		close := func(want int) {
			raw, _ := json.Marshal(proof)
			j.call("complete", remote.Request{Kind: "milestone_close", Task: raw, Ticket: j.id, Snapshot: *c.Snapshot, Version: c.Version, Summary: "verified", Evidence: map[string]string{"AC-1": "ok", "goal.result": "ok", "goal.status": "achieved", "goal.evidence": "lab", "goal.gaps": "none"}}, want)
		}
		close(409)
		if j.call("context", remote.Request{Ticket: child}, 200).State != "in_progress" {
			t.Fatal("partial closure")
		}
		proof.Groups = map[string]map[string]string{group.String(): {"AC-1": "reviewed"}}
		close(200)
		if p := j.read(); p.State != "done" || len(p.History) != 6 || len(p.Deliveries) != 0 {
			t.Fatal(p.State, p.History)
		}
	})
	t.Run("result_handoff", func(t *testing.T) {
		testResultHandoff(t, func(action string, second bool, in remote.Request, want int) remote.Response {
			t.Helper()
			in.Native, in.Project = native.String(), q
			token := a.Hub[q]
			if second {
				token = b.Hub[q]
			}
			return send(t, action, token, in, want)
		})
	})
	t.Run("cancel_archive", func(t *testing.T) {
		for _, together := range []bool{false, true} {
			id := uuid.New()
			read := func() remote.Response {
				return send(t, "context", a.Hub[p], remote.Request{Native: native.String(), Project: p, Ticket: id}, 200)
			}
			edit := func(v int64, data map[string]any, status int) {
				body, _ := json.Marshal(data)
				send(t, "manage", a.Hub[p], remote.Request{Native: native.String(), Project: p, Object: id, Kind: "task", Task: body, Version: v, Key: uuid.New()}, status)
			}
			task := map[string]any{"Title": "Unused integration", "Tags": []string{}, "Plan": map[string]any{"Type": "code"}}
			edit(0, task, 200)
			// Archiving alone cannot skip delivery for an open code task.
			edit(read().Version, map[string]any{"Title": "Unused integration", "Tags": []string{}, "Archived": true}, 422)
			task["State"] = "cancelled"
			if together {
				task["Archived"] = true
			}
			edit(read().Version, task, 200)
			if !together {
				edit(read().Version, map[string]any{"Archived": true}, 200)
			}
			archived := read()
			if archived.State != "cancelled" || !bytes.Contains(archived.Context, []byte(`"board_archive":true`)) {
				t.Fatal("cancelled task should be archived")
			}
			edit(archived.Version, map[string]any{"Archived": false}, 200)
			restored := read()
			if restored.State != "cancelled" || !bytes.Contains(restored.Context, []byte(`"board_archive":false`)) {
				t.Fatal("unarchive must preserve cancellation")
			}
		}
	})
	t.Run("requirement history", func(t *testing.T) {
		manage := func(id uuid.UUID, kind string, v int64, data any, want int) remote.Response {
			t.Helper()
			body, _ := json.Marshal(data)
			in := remote.Request{Kind: kind, Object: id, Native: native.String(), Project: p, Version: v, Task: body, Summary: "owner confirmed test decision", Source: "fixture@1", Key: uuid.New()}
			out := send(t, "manage", a.Hub[p], in, want)
			if want == 200 && kind != "requirement_view" {
				replay := send(t, "manage", a.Hub[p], in, 200)
				if !bytes.Equal(out.Context, replay.Context) {
					t.Fatal("unstable replay")
				}
			}
			return out
		}
		create := func(title string) uuid.UUID {
			id := uuid.New()
			manage(id, "task", 0, map[string]any{"Title": title, "Tags": []string{"sample"}, "Description": "keep", "State": "todo"}, 200)
			return id
		}
		view := func(id uuid.UUID) remote.Response { return manage(id, "requirement_view", 0, nil, 200) }
		link := func(id, to uuid.UUID, rel, coverage string, want int) uuid.UUID {
			t.Helper()
			args := map[string]any{"successor": to, "successor_version": view(to).Version, "relation": rel, "coverage": coverage, "scope": "all tests"}
			out := manage(id, "requirement_link", view(id).Version, args, want)
			var event struct {
				ID, Actor uuid.UUID
				At        time.Time
			}
			if want == 200 && (json.Unmarshal(out.Context, &event) != nil || event.ID == uuid.Nil || event.Actor == uuid.Nil || event.At.IsZero()) {
				t.Fatal("missing audit")
			}
			return event.ID
		}
		x, y, z, dup := create("first"), create("second"), create("third"), create("first")
		if !bytes.Contains(view(x).Context, []byte("similar_title")) {
			t.Fatal("missing candidate")
		}
		one := link(x, y, "supersedes", "full", 200)
		link(y, z, "supersedes", "full", 200)
		link(z, x, "duplicates", "full", 409)
		partial := link(dup, z, "duplicates", "partial", 200)
		manage(dup, "requirement_retire", view(dup).Version, map[string]any{"link": partial, "confirm": true}, 409)
		if !bytes.Contains(view(dup).Context, []byte(partial.String())) {
			t.Fatal("missing partial decision")
		}
		effective := func(id, want uuid.UUID) {
			var v struct{ Effective []uuid.UUID }
			if json.Unmarshal(view(id).Context, &v) != nil || len(v.Effective) != 1 || v.Effective[0] != want {
				t.Fatal("effective requirement")
			}
		}
		effective(x, z)
		effective(dup, dup)
		action := map[string]any{"link": one, "confirm": true}
		manage(x, "requirement_retire", view(x).Version, map[string]any{"link": one}, 400)
		manage(x, "requirement_retire", view(x).Version, action, 200)
		read := func() remote.Response {
			return send(t, "context", a.Hub[p], remote.Request{Native: native.String(), Project: p, Ticket: x}, 200)
		}
		if read().State != "cancelled" {
			t.Fatal("retirement")
		}
		effective(x, z)
		manage(x, "requirement_withdraw", view(x).Version, map[string]any{"link": one}, 200)
		manage(x, "requirement_restore", view(x).Version, action, 200)
		if restored := read(); restored.State != "todo" || !bytes.Contains(restored.Context, []byte("keep")) || !bytes.Contains(restored.Context, []byte("sample")) {
			t.Fatal("restore")
		}
		effective(x, x)
		if !bytes.Contains(view(x).Context, []byte("requirement_withdraw")) {
			t.Fatal("lost history")
		}
		manage(x, "requirement_link", view(x).Version, map[string]any{"successor": uuid.New(), "successor_version": 1, "relation": "duplicates", "coverage": "full", "scope": "all"}, 409)
		send(t, "manage", a.Hub[q], remote.Request{Native: native.String(), Project: q, Kind: "requirement_view", Object: x}, 404)
		stale := create("stale")
		staleLink := link(stale, z, "duplicates", "full", 200)
		manage(stale, "task", view(stale).Version, map[string]any{"Title": "revised", "Tags": []string{}}, 200)
		effective(stale, stale)
		manage(stale, "requirement_retire", view(stale).Version, map[string]any{"link": staleLink, "confirm": true}, 409)
		spec := uuid.New()
		_, specErr := pool.Exec(ctx, "INSERT INTO documents(workspace_id,project_id,id,kind,title,body) VALUES($1,$2,$3,'spec','Shared','v1')", w, p, spec)
		if specErr != nil {
			t.Fatal(specErr)
		}
		publish := func(v int64) {
			_, e := db.New(pool).Publish(ctx, db.PublishParams{WorkspaceID: w, ProjectID: p, ID: spec, RowVersion: v, ActorID: actor, ChangeNote: "review"})
			if e != nil {
				t.Fatal(e)
			}
		}
		publish(1)
		left, right := uuid.New(), uuid.New()
		for _, id := range []uuid.UUID{left, right} {
			manage(id, "task", 0, map[string]any{"Title": id.String(), "State": "todo", "Tags": []string{}, "Plan": map[string]any{"Type": "general", "Specs": []uuid.UUID{spec}}}, 200)
		}
		if !bytes.Contains(view(left).Context, []byte("shared_spec")) {
			t.Fatal("missing spec match")
		}
		link(left, right, "duplicates", "full", 200)
		effective(left, right)
		_, specErr = pool.Exec(ctx, "UPDATE documents SET body='v2',row_version=row_version+1 WHERE workspace_id=$1 AND project_id=$2 AND id=$3", w, p, spec)
		if specErr != nil {
			t.Fatal(specErr)
		}
		publish(3)
		effective(left, left)
		base := create("still referenced")
		dep := link(base, z, "duplicates", "full", 200)
		manage(uuid.New(), "task", 0, map[string]any{"Title": "dependent", "Tags": []string{}, "Plan": map[string]any{"Type": "general", "Dependencies": []uuid.UUID{base}}}, 200)
		if !bytes.Contains(view(base).Context, []byte("dependent:")) {
			t.Fatal("missing dependency")
		}
		manage(base, "requirement_retire", view(base).Version, map[string]any{"link": dep, "confirm": true}, 409)
		prior := create("with delivery")
		plan := link(prior, z, "duplicates", "full", 200)
		_, err := pool.Exec(ctx, "INSERT INTO pull_ticket_links(workspace_id,project_id,request_id,github_id,binding_revision,policy_revision,target,pr,pull_id,head,ticket_id,actor_id,reason) VALUES($1,$2,$3,1,1,1,'main',42,1,'head',$4,$5,'fixture')", w, p, uuid.New(), prior, actor)
		if err != nil {
			t.Fatal(err)
		}
		manage(prior, "requirement_retire", view(prior).Version, map[string]any{"link": plan, "confirm": true}, 409)
		busy := start(t, a, p).Ticket
		active := link(busy, z, "duplicates", "full", 200)
		manage(busy, "requirement_retire", view(busy).Version, map[string]any{"link": active, "confirm": true}, 409)
	})
	t.Run("change log", func(t *testing.T) {
		in := remote.Request{Kind: "change_log", Native: native.String(), Project: p, Task: json.RawMessage(`{"from":"2026-01-01","limit":10}`)}
		out := send(t, "manage", a.Hub[p], in, 200)
		if !bytes.Contains(out.Context, []byte(p.String())) || !bytes.Contains(out.Context, []byte(`"items":[]`)) {
			t.Fatal("unexpected project")
		}
		send(t, "manage", a.Hub[q], in, 404)
		in.Task = json.RawMessage(`{"limit":101}`)
		send(t, "manage", a.Hub[p], in, 400)
	})
	t.Run("goal_lineage", func(t *testing.T) {
		root, mid, leaf := uuid.New(), uuid.New(), uuid.New()
		read := func(id uuid.UUID) remote.Response {
			return send(t, "context", a.Hub[p], remote.Request{Native: native.String(), Project: p, Ticket: id}, 200)
		}
		write := func(id uuid.UUID, version int64, data map[string]any) {
			body, _ := json.Marshal(data)
			send(t, "manage", a.Hub[p], remote.Request{Native: native.String(), Project: p, Object: id, Kind: "task", Task: body, Version: version, Key: uuid.New()}, 200)
		}
		write(root, 0, map[string]any{"Title": "Storage", "Goal": "Read files", "Tags": []string{}})
		write(mid, 0, map[string]any{"Title": "Network", "Move": true, "Parent": root, "Tags": []string{}})
		write(leaf, 0, map[string]any{"Title": "WebDAV", "GoalSource": root, "Move": true, "Parent": mid, "Tags": []string{}})
		focus := remote.Request{Native: native.String(), Project: p, Ticket: leaf, Kind: "foundations"}
		send(t, "manage", a.Hub[q], focus, 404)
		check := func(want bool, goal string) {
			view := send(t, "manage", a.Hub[p], focus, 200)
			var body struct {
				Ticket struct {
					Goal   string
					Source string `json:"source_ticket_id"`
				}
			}
			if json.Unmarshal(view.Context, &body) != nil || body.Ticket.Source != root.String() || body.Ticket.Goal != goal {
				t.Fatalf("objective lineage: %s", view.Context)
			}
			got := read(leaf)
			var c struct {
				Reference struct {
					Applicable bool
					Key        string `json:"ticket_key"`
				} `json:"goal_reference"`
				Ticket struct{ Definition struct{ Goal string } }
			}
			if json.Unmarshal(got.Context, &c) != nil || c.Reference.Key == "" || c.Reference.Applicable != want || c.Ticket.Definition.Goal != "" || goal != "" && !bytes.Contains(got.Context, []byte(goal)) {
				t.Fatal("incorrect goal reference")
			}
		}
		check(true, "Read files")
		write(root, read(root).Version, map[string]any{"Title": "Storage", "Goal": "Share files", "Tags": []string{}})
		check(true, "Share files")
		write(mid, read(mid).Version, map[string]any{"Move": true, "Parent": nil})
		check(false, "")
	})
	t.Run("project label permissions and revision", func(t *testing.T) {
		manager := connect(authority.ProjectManage)
		read := remote.Request{Native: native.String(), Project: p, Kind: "labels"}
		initial := send(t, "manage", a.Hub[p], read, 200)
		write := remote.Request{Native: native.String(), Project: p, Kind: "set_labels", Key: uuid.New(), Version: initial.Version, Task: json.RawMessage(`{"Labels":[{"Name":"Work","Color":"#abcdef","Description":"Fixture"}]}`)}
		send(t, "manage", a.Hub[p], write, 403)
		send(t, "manage", manager.Hub[p], write, 200)
		send(t, "manage", manager.Hub[p], write, 200)
		write.Key = uuid.New()
		send(t, "manage", manager.Hub[p], write, 409)
		got := send(t, "manage", a.Hub[p], read, 200)
		if got.Version != initial.Version+1 || !bytes.Contains(got.Context, []byte("Fixture")) {
			t.Fatal("missing label")
		}
	})
	t.Run("chat_and_parent_closure", func(t *testing.T) {
		manager := connect(authority.ProjectManage)
		token := manager.Hub[p]
		thread := native.String()
		add := func(parent *uuid.UUID) uuid.UUID {
			id := uuid.New()
			data, _ := json.Marshal(db.BoardEdit{Title: "Group fixture", Tags: []string{}, Move: parent != nil, Parent: parent, Plan: &db.BoardPlan{Type: "code", Criteria: []string{"Independent verification"}}})
			send(t, "manage", token, remote.Request{Native: thread, Project: p, Object: id, Kind: "task", Task: data, Key: uuid.New()}, 200)
			return id
		}
		parent := add(nil)
		child := add(&parent)
		grandchild := add(&child)
		current := func(id uuid.UUID) remote.Response {
			return send(t, "context", token, remote.Request{Native: thread, Project: p, Ticket: id}, 200)
		}
		group := func() remote.Request {
			r := current(parent)
			return remote.Request{Native: thread, Project: p, Ticket: parent, Version: r.Version, Key: uuid.New(), Snapshot: *r.Snapshot, Kind: "close_parent"}
		}
		stale := group()
		send(t, "complete", token, stale, 422)
		r := current(child)
		// Backdate newly issued receipts in this isolated test database.
		// Existing history is immutable, including the preview itself.
		if _, err := pool.Exec(ctx, "ALTER TABLE command_receipts ALTER COLUMN recorded_at SET DEFAULT clock_timestamp()-interval '1 day'"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := pool.Exec(ctx, "ALTER TABLE command_receipts ALTER COLUMN recorded_at SET DEFAULT clock_timestamp()"); err != nil {
				t.Error(err)
			}
		})
		preview := remote.Request{Native: thread, Project: p, Object: child, Kind: "force_close_preview", Key: uuid.New(), Version: r.Version}
		send(t, "manage", a.Hub[p], preview, 403)
		result := send(t, "manage", token, preview, 200)
		if result.State == "done" || !bytes.Contains(result.Context, []byte("verified")) {
			t.Fatal("preview mutated state")
		}
		force := preview
		force.Kind = "force_close"
		force.Source = preview.Key.String()
		force.Key = uuid.New()
		send(t, "manage", token, force, 400)
		force.Summary = "Owner explicitly authorized forced closure of this ticket"
		force.Key = uuid.New()
		send(t, "manage", token, force, 400)
		force.Task, _ = json.Marshal(map[string]any{"owner_authorized": true, "ticket_key": result.TicketKey})
		force.Key = uuid.New()
		other := force
		other.Native = uuid.NewString()
		send(t, "manage", token, other, 409)
		wrong := force
		wrong.Object = parent
		wrong.Key = uuid.New()
		send(t, "manage", token, wrong, 400)
		staleForce := force
		staleForce.Version++
		staleForce.Key = uuid.New()
		send(t, "manage", token, staleForce, 409)
		leaf := group()
		leaf.Ticket = grandchild
		g := current(grandchild)
		leaf.Snapshot = *g.Snapshot
		leaf.Version = g.Version
		send(t, "complete", token, leaf, 400)
		for range 2 {
			if send(t, "manage", token, force, 200).State != "done" {
				t.Fatal("not closed")
			}
		}
		history := send(t, "history", token, remote.Request{Native: thread, Project: p, Object: child}, 200)
		if current(grandchild).State == "done" {
			t.Fatal("forced close cascaded")
		}
		send(t, "complete", token, group(), 422)
		grand := current(grandchild)
		preview.Object = grandchild
		preview.Version = grand.Version
		preview.Key = uuid.New()
		grandPreview := send(t, "manage", token, preview, 200)
		grant := preview
		grant.Kind = "force_close"
		grant.Key = uuid.New()
		grant.Source = preview.Key.String()
		grant.Summary = "Explicit authorization for the grandchild"
		grant.Task, _ = json.Marshal(map[string]any{"owner_authorized": true, "ticket_key": grandPreview.TicketKey})
		send(t, "manage", token, grant, 200)
		if bytes.Count(history.Context, []byte(force.Summary)) != 1 {
			t.Fatal("missing or duplicate authorization")
		}
		stale.Key = uuid.New()
		if current(parent).State == "done" {
			t.Fatal("implicit cascade")
		}
		if stale.Snapshot != *current(parent).Snapshot {
			send(t, "complete", token, stale, 409)
		}
		closeReq := group()
		for range 2 {
			if send(t, "complete", token, closeReq, 200).State != "done" {
				t.Fatal("parent not closed")
			}
		}
		receipt := send(t, "history", token, remote.Request{Native: thread, Project: p, Object: parent}, 200)
		if !bytes.Contains(receipt.Context, []byte("done:v")) {
			t.Fatal("missing descendant versions")
		}
		var count int
		must(pool.QueryRow(ctx, "SELECT count(*) FROM group_decisions WHERE ticket_id=$1 AND git IS NULL", parent).Scan(&count))
		if count != 1 {
			t.Fatal("expected one status-only decision")
		}
		preview.Kind, preview.Version, preview.Key = "continue_work_preview", current(grandchild).Version, uuid.New()
		impact := send(t, "manage", token, preview, 200)
		if bytes.Count(impact.Context, []byte(":reopen_ancestor:")) != 2 {
			t.Fatal("missing affected parents")
		}
		grant.Kind, grant.Version, grant.Key, grant.Source = "continue_work", preview.Version, uuid.New(), preview.Key.String()
		grant.Summary = "Owner confirmed both affected ancestors"
		send(t, "manage", token, grant, 200)
		if current(parent).State != "in_progress" || current(child).State != "in_progress" {
			t.Fatal("ancestors not reopened")
		}

	})
	t.Run("consolidated_children", func(t *testing.T) {
		token := a.Hub[p]
		read := func(id uuid.UUID) remote.Response {
			return send(t, "context", token, remote.Request{Native: native.String(), Project: p, Ticket: id}, 200)
		}
		edit := func(id uuid.UUID, version int64, fields map[string]any) {
			body, err := json.Marshal(fields)
			must(err)
			send(t, "manage", token, remote.Request{Native: native.String(), Project: p, Object: id, Kind: "task", Task: body, Version: version, Key: uuid.New()}, 200)
		}
		add := func(parent uuid.UUID, criteria ...string) uuid.UUID {
			id := uuid.New()
			fields := map[string]any{"Title": "Fixture", "Description": "Consolidation review", "Tags": []string{}, "Plan": db.BoardPlan{Type: "general", Prepared: len(criteria) > 0, Criteria: criteria}}
			if parent != uuid.Nil {
				fields["Parent"] = parent
				fields["Move"] = true
			}
			edit(id, 0, fields)
			return id
		}
		complete := func(id uuid.UUID) {
			c := read(id)
			in := remote.Request{Native: native.String(), Project: p, Ticket: id, Version: c.Version, Snapshot: *c.Snapshot, Key: uuid.New()}
			in.Version = send(t, "claim", token, in, 200).Version
			in.Key, in.Workspace = uuid.New(), json.RawMessage(`{"checkout":"isolated"}`)
			run := send(t, "start", token, in, 200)
			in.Workspace, in.Key, in.Execution, in.Version = nil, uuid.New(), *run.Execution, run.Version
			in.Summary = "Verified both checks"
			in.Evidence = map[string]string{"AC-1": "initial check", "AC-2": "absorbed check"}
			send(t, "complete", token, in, 200)
		}
		parent := add(uuid.Nil)
		links := map[string]string{}
		closeRequest := func() remote.Request {
			c := read(parent)
			return remote.Request{Native: native.String(), Project: p, Ticket: parent, Version: c.Version, Snapshot: *c.Snapshot, Key: uuid.New(), Kind: "close_parent", Evidence: links, Summary: "absorbed into completed siblings"}
		}
		var sources, targets []uuid.UUID
		for _, text := range []string{"dependencies", "history", "scope"} {
			src := add(parent, text)
			dst := add(parent, "existing", text)
			edit(src, read(src).Version, map[string]any{"Title": "Merged", "Tags": []string{}, "State": "cancelled", "Archived": true})
			sources = append(sources, src)
			targets = append(targets, dst)
			links["consolidated."+src.String()] = dst.String()
		}
		stale := closeRequest()
		send(t, "complete", token, stale, 422)
		for _, id := range targets {
			complete(id)
		}
		stale.Key = uuid.New()
		send(t, "complete", token, stale, 409)
		key := "consolidated." + sources[0].String()
		delete(links, key)
		send(t, "complete", token, closeRequest(), 422)
		other := add(add(uuid.Nil), "existing", "dependencies")
		complete(other)
		for _, wrong := range []uuid.UUID{other, targets[1], sources[0]} {
			links[key] = wrong.String()
			send(t, "complete", token, closeRequest(), 422)
		}
		links[key] = targets[0].String()
		extra := "consolidated." + targets[0].String()
		links[extra] = targets[1].String()
		send(t, "complete", token, closeRequest(), 422)
		delete(links, extra)
		req := closeRequest()
		for range 2 {
			send(t, "complete", token, req, 200)
		}
		receipt := send(t, "history", token, remote.Request{Native: native.String(), Project: p, Object: parent}, 200)
		if bytes.Count(receipt.Context, []byte("consolidated:v")) != 3 || read(parent).State != "done" {
			t.Fatal("missing consolidation receipt")
		}
		for _, id := range sources {
			if read(id).State != "cancelled" {
				t.Fatal("rewrote cancellation")
			}
		}
	})
	t.Run("optional_goal", func(t *testing.T) {
		id := uuid.New()
		read := remote.Request{Native: native.String(), Project: p, Ticket: id}
		edit := remote.Request{Native: read.Native, Project: p, Object: id, Kind: "task"}
		for _, step := range []struct{ field, want string }{
			{"", ""}, {`, "Goal":"访问文件"`, "访问文件"}, {"", "访问文件"}, {`, "Goal":"访问共享文件"`, "访问共享文件"}, {`, "Goal":"  "`, ""},
		} {
			edit.Task = json.RawMessage(`{"Title":"WebDAV","Tags":[]` + step.field + `}`)
			edit.Key = uuid.New()
			send(t, "manage", a.Hub[q], edit, 404)
			send(t, "manage", a.Hub[p], edit, 200)
			send(t, "manage", a.Hub[p], edit, 200)
			current := send(t, "context", a.Hub[p], read, 200)
			var data struct {
				Ticket struct{ Definition struct{ Goal string } }
			}
			if json.Unmarshal(current.Context, &data) != nil || data.Ticket.Definition.Goal != step.want {
				t.Fatalf("unexpected goal %q", data.Ticket.Definition.Goal)
			}
			if edit.Version > 0 {
				edit.Key = uuid.New()
				send(t, "manage", a.Hub[p], edit, 409)
			}
			edit.Version = current.Version
		}
		history := send(t, "history", a.Hub[p], remote.Request{Native: read.Native, Project: p, Object: id}, 200)
		if !bytes.Contains(history.Context, []byte("访问共享文件")) {
			t.Fatal("missing goal history")
		}
	})

	t.Run("planned_check_requires_current_proof", func(t *testing.T) {
		in := startWithChecks(t, a, p, nil, map[string]db.CheckTarget{"Works": {Method: "automated", Environment: "browser", Version: "v2"}})
		current := send(t, "context", a.Hub[p], remote.Request{Native: in.Native, Project: p, Ticket: in.Ticket}, 200)
		proof := map[string]any{"method": "automated", "environment": "browser", "version": "v2", "session_id": current.Session, "snapshot_id": in.Snapshot, "result": "passed", "evidence": "changed bytes retrieved"}
		for _, k := range []string{"method", "environment", "version", "session_id", "snapshot_id", "result", "evidence", ""} {
			old := proof[k]
			want := 422
			if k == "" {
				want = 200
			} else {
				proof[k] = ""
			}
			data, _ := json.Marshal(proof)
			in.Key, in.Evidence = uuid.New(), map[string]string{"AC-1": string(data)}
			send(t, "complete", a.Hub[p], in, want)
			proof[k] = old
		}
		send(t, "complete", a.Hub[p], in, 200)
	})
	t.Run("continue_work", func(t *testing.T) {
		manager := connect(authority.ProjectManage)
		token := manager.Hub[p]
		for _, manual := range []bool{false, true} {
			in := start(t, a, p)
			read := remote.Request{Native: uuid.NewString(), Project: p, Ticket: in.Ticket}
			req := remote.Request{Native: read.Native, Project: p, Object: in.Ticket, Kind: "continue_work_preview", Version: in.Version, Key: uuid.New()}
			send(t, "manage", token, req, 409)
			in.Evidence = map[string]string{"AC-1": "initial check"}
			done := send(t, "complete", a.Hub[p], in, 200)
			if manual {
				// Reproduce a confirmed owner placement, including the immutable marker.
				_, err := pool.Exec(ctx, `WITH moved AS (
 UPDATE ticket_work SET state='in_progress',session_id=NULL,assignment_epoch=assignment_epoch+1,row_version=row_version+1
 WHERE workspace_id=$1 AND project_id=$2 AND id=$3 RETURNING row_version)
 INSERT INTO owner_board_moves(workspace_id,project_id,ticket_id,version,actor_id,previous_state,state,note)
 SELECT $1,$2,$3,row_version,$4,'done','in_progress','manual' FROM moved`, w, p, in.Ticket, actor)
				must(err)
				done.Version++
			}
			current := send(t, "context", token, read, 200)
			claim := read
			claim.Snapshot, claim.Version, claim.Key = *current.Snapshot, current.Version, uuid.New()
			send(t, "claim", token, claim, 409)
			req.Version, req.Key = done.Version, uuid.New()
			send(t, "manage", a.Hub[p], req, 403)
			preview := send(t, "manage", token, req, 200)
			req.Kind, req.Source, req.Key = "continue_work", req.Key.String(), uuid.New()
			req.Summary = "Owner asked to continue this ticket"
			send(t, "manage", token, req, 400)
			req.Task, _ = json.Marshal(map[string]any{"owner_authorized": true, "ticket_key": preview.TicketKey})
			req.Key = uuid.New()
			other := req
			other.Native = uuid.NewString()
			send(t, "manage", token, other, 409)
			for range 2 {
				result := send(t, "manage", token, req, 200)
				if !result.Assigned || result.State != "in_progress" {
					t.Fatal("not delegated")
				}
			}
			req.Key = uuid.New()
			send(t, "manage", token, req, 409)
			after := send(t, "context", token, read, 200)
			if !after.Assigned || after.Execution != nil {
				t.Fatal("expected assignment only")
			}
			read.Snapshot, read.Version, read.Key, read.Workspace = *after.Snapshot, after.Version, uuid.New(), json.RawMessage(`{"checkout":"isolated"}`)
			run := send(t, "start", token, read, 200)
			if run.Execution == nil || *run.Execution == in.Execution {
				t.Fatal("missing fresh execution")
			}
			read.Execution, read.Version, read.Key = *run.Execution, run.Version, uuid.New()
			read.Summary, read.Evidence = "Fixed", map[string]string{"AC-1": "verified again"}
			send(t, "complete", token, read, 200)
			var results int
			must(pool.QueryRow(ctx, "SELECT count(*) FROM executions WHERE ticket_id=$1 AND state='completed'", in.Ticket).Scan(&results))
			if results != 2 {
				t.Fatal("expected both completed runs")
			}
			history := send(t, "history", token, remote.Request{Native: req.Native, Project: p, Object: req.Object}, 200)
			if bytes.Count(history.Context, []byte(req.Summary)) != 1 {
				t.Fatal("missing or duplicate authorization")
			}
		}
	})
	t.Run("verify_goal_before_completion", func(t *testing.T) {
		for _, goal := range []string{"", "Family can read files", "Participants know the meeting time"} {
			in := start(t, a, p, goal)
			in.Evidence = map[string]string{"AC-1": "Acceptance checked"}
			if goal != "" {
				send(t, "complete", a.Hub[p], in, 400)
				in.Key = uuid.New()
				in.Evidence["goal.status"] = "achieved"
				in.Evidence["goal.result"] = "Family read the original file over WebDAV instead of a mount"
				in.Evidence["goal.evidence"] = "Compared downloaded bytes against the original"
				if goal == "Participants know the meeting time" {
					in.Evidence["goal.result"] = "Each participant confirmed the time"
					in.Evidence["goal.evidence"] = "All three replies match the calendar invitation"
				}
				in.Evidence["goal.gaps"] = "none"
			}
			send(t, "complete", a.Hub[p], in, 200)
			send(t, "complete", a.Hub[p], in, 200)
		}
	})
	t.Run("duplicate_start", func(t *testing.T) {
		in := start(t, a, p)
		in.Execution = uuid.Nil
		send(t, "start", a.Hub[p], in, 409)
	})

	t.Run("same_device_different_checkout", func(t *testing.T) {
		in := start(t, a, p)
		in.Version = send(t, "block", a.Hub[p], in, 200).Version
		current := status(t, a, p, in.Native)
		queries := db.New(pool)
		s, err := queries.GetSession(ctx, db.GetSessionParams{WorkspaceID: w, ProjectID: p, ID: current.Session})
		if err != nil {
			t.Fatal(err)
		}
		binding, session, thread := uuid.New(), uuid.New(), uuid.NewString()
		_, err = queries.BindWorkspace(ctx, db.BindWorkspaceParams{WorkspaceID: w, ProjectID: p, DeviceID: a.Device, ID: binding, LocalPath: "/other", Branch: "main"})
		if err != nil {
			t.Fatal(err)
		}
		_, err = queries.RegisterSession(ctx, db.RegisterSessionParams{WorkspaceID: w, ProjectID: p, DeviceID: a.Device, ID: session, ActorID: s.ActorID, ProfileID: s.ProfileID, NativeID: thread, BindingID: binding})
		if err != nil {
			t.Fatal(err)
		}
		_, other, err := grants.Issue(ctx, owner, db.GrantRequest{Session: session, Project: p, CodexDevice: true, Scopes: []authority.Scope{authority.Read, authority.ExecutionStart, authority.Claim}})
		if err != nil {
			t.Fatal(err)
		}
		c := send(t, "context", other, remote.Request{Ticket: in.Ticket, Project: p, Native: thread}, 200)
		if c.Continuable != nil || c.Execution != nil || c.Assigned {
			t.Fatal("different checkout received continuation")
		}
		in.Native, in.Kind, in.Key = thread, "continue_blocked", uuid.New()
		send(t, "start", other, in, 409)
	})

	t.Run("failed_start_rolls_back_handoff", func(t *testing.T) {
		in := start(t, a, p)
		in.Version = send(t, "block", a.Hub[p], in, 200).Version
		next := in
		next.Native, next.Kind, next.Key = uuid.NewString(), "continue_blocked", uuid.New()
		next.Workspace = json.RawMessage(`{"checkout":"reject-insert"}`)
		// Fail the insert after the handoff, using a constraint in this disposable schema only.
		_, err := pool.Exec(ctx, `ALTER TABLE executions ADD CONSTRAINT fixture_insert_failure CHECK (workspace_report->>'checkout' <> 'reject-insert') NOT VALID`)
		if err != nil {
			t.Fatal(err)
		}
		response := request("start", a.Hub[p], next)
		_, err = pool.Exec(ctx, "ALTER TABLE executions DROP CONSTRAINT fixture_insert_failure")
		if err != nil || response.Code != 503 {
			t.Fatal("missing simulated failure", err, response.Code)
		}
		current := send(t, "context", a.Hub[p], remote.Request{Project: p, Ticket: in.Ticket, Native: in.Native}, 200)
		if !current.Assigned || current.State != "blocked" || current.Version != in.Version || current.Execution == nil || *current.Execution != in.Execution {
			t.Fatal("partial handoff after failed start")
		}
		// The identical retry also proves the failed transaction left no receipt or event.
		send(t, "start", a.Hub[p], next, 200)
	})

	t.Run("dependency_then_active_desktop_handoff", func(t *testing.T) {
		up := start(t, a, p)
		down := uuid.New()
		post := func(path string, data any) {
			buf, err := json.Marshal(data)
			must(err)
			req := httptest.NewRequest("POST", boardPath+path, bytes.NewReader(buf))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h.board(rec, req, actor)
			if rec.Code != 204 {
				t.Fatalf("dependent fixture %s %d", path, rec.Code)
			}
		}
		post("", map[string]any{"ID": down, "Project": p, "Title": "Dependent"})
		post("/edit", db.BoardEdit{ID: down, Project: p, Version: 1, Request: uuid.New(), Title: "Dependent", Description: "Verify input", Tags: []string{}, Plan: &db.BoardPlan{Type: "general", Prepared: true, Criteria: []string{"Input verified"}, Dependencies: []uuid.UUID{up.Ticket}}})
		read := remote.Request{Project: p, Native: up.Native, Ticket: down}
		check := func(r remote.Response, ready bool) uuid.UUID {
			t.Helper()
			var c struct {
				Ready, Leaf  bool
				Dependencies []struct {
					ID         uuid.UUID  `json:"ticket_id"`
					Completion *uuid.UUID `json:"completion_id"`
					State      string
				}
			}
			must(json.Unmarshal(r.Context, &c))
			if !c.Leaf || c.Ready != ready || len(c.Dependencies) != 1 || c.Dependencies[0].ID != up.Ticket {
				t.Fatal("wrong readiness or dependency set")
			}
			d := c.Dependencies[0]
			if !ready {
				if d.Completion != nil {
					t.Fatal("premature completion")
				}
				return uuid.Nil
			}
			if d.Completion == nil || *d.Completion == uuid.Nil || d.State != "done" {
				t.Fatal("missing accepted result")
			}
			return *d.Completion
		}
		// Separate TLS clients, independent device credentials, no external listener.
		srv := httptest.NewTLSServer(h)
		defer srv.Close()
		endpoint := func(device db.DeviceBundle) func(string, remote.Request, int) remote.Response {
			client := &http.Client{Transport: srv.Client().Transport.(*http.Transport).Clone(), Timeout: 10 * time.Second}
			t.Cleanup(client.CloseIdleConnections)
			return func(op string, in remote.Request, want int) remote.Response {
				t.Helper()
				buf, err := json.Marshal(in)
				must(err)
				req, err := http.NewRequestWithContext(ctx, "POST", srv.URL+remote.Prefix+op, bytes.NewReader(buf))
				must(err)
				req.Host = "core.test"
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Origin", "https://core.test")
				req.Header.Set("WuMode-Version", remote.Version)
				req.Header.Set("Authorization", "Bearer "+device.Hub[p])
				res, err := client.Do(req)
				must(err)
				defer res.Body.Close()
				if res.StatusCode != want || res.Header.Get("WuMode-Version") != remote.Version {
					t.Fatalf("%s got %d want %d", op, res.StatusCode, want)
				}
				var out remote.Response
				if want == 200 {
					must(json.NewDecoder(res.Body).Decode(&out))
					if out.Device != device.Device {
						t.Fatal("device changed")
					}
				}
				return out
			}
		}
		sender, receiver := endpoint(a), endpoint(b)
		before := sender("context", read, 200)
		check(before, false)
		early := read
		early.Version, early.Snapshot, early.Key = before.Version, *before.Snapshot, uuid.New()
		sender("claim", early, 409)
		up.Evidence = map[string]string{"AC-1": "Verified input"}
		sender("complete", up, 200)
		now := sender("context", read, 200)
		result := check(now, true)
		work := read
		work.Version, work.Snapshot, work.Key = now.Version, *now.Snapshot, uuid.New()
		work.Version = sender("claim", work, 200).Version
		work.Workspace, err = json.Marshal(map[string]any{"checkout": "isolated", "dependencies": []any{map[string]any{"ticket_id": up.Ticket, "completion_id": result, "included": true, "evidence": "verified"}}})
		must(err)
		work.Key = uuid.New()
		run := sender("start", work, 200)
		work.Execution, work.Version, work.Summary = *run.Execution, run.Version, "Stopped and receipts verified"
		active := sender("context", read, 200)
		if check(active, true) != result || !active.Assigned || active.State != "in_progress" {
			t.Fatal("sender lost dependency")
		}
		// Two owner-approved leases on one destination with separate bindings.
		// Exercise the real routes, with synthetic native receipts and no model.
		destination := uuid.New()
		qry := db.New(pool)
		_, err = qry.RegisterDevice(ctx, db.RegisterDeviceParams{WorkspaceID: w, ID: destination, Label: "Temporary desktop", PublicID: uuid.New()})
		must(err)
		session, err := qry.GetSession(ctx, db.GetSessionParams{WorkspaceID: w, ProjectID: p, ID: active.Session})
		must(err)
		type slot struct {
			plan  desktop.Plan
			key   string
			grant desktop.Grant
			task  desktop.Request
		}
		call := func(v *slot, op string, body any, code int, out any) {
			t.Helper()
			route := desktop.Prefix
			if op == "pair" {
				route = "/owner/desktop/"
			}
			buf, err := json.Marshal(body)
			must(err)
			req, err := http.NewRequestWithContext(ctx, "POST", srv.URL+route+op, bytes.NewReader(buf))
			must(err)
			req.Host = "core.test"
			// Each poll and retry crosses a fresh connection, including lost response replays.
			req.Close = true
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", "https://core.test")
			req.Header.Set("WuMode-Version", remote.Version)
			switch op {
			case "pair":
				req.Header.Set("X-CSRF-Token", csrf(cookie))
				req.AddCookie(&http.Cookie{Name: ownerCookie, Value: cookie})
			case "dispatch", "cancel", "status":
				req.Header.Set("Authorization", "Bearer "+a.Hub[p])
				req.Header.Set("WuMode-Native", up.Native)
			default:
				req.Header.Set("Authorization", "Bearer "+v.key)
			}
			res, err := srv.Client().Do(req)
			must(err)
			defer res.Body.Close()
			if res.StatusCode != code {
				t.Fatalf("desktop %s got %d want %d", op, res.StatusCode, code)
			}
			if out != nil {
				must(json.NewDecoder(res.Body).Decode(out))
			}
		}
		// Optional interoperability run with the Windows ledger test. Only disposable
		// typed frames cross the fixture directory. Pairing keys remain in this process.
		exchange := os.Getenv("WUMODE_TEST_LEDGER") == "1"
		sendFrame := func(name string, v any) {
			buf, err := json.Marshal(v)
			must(err)
			path := "/tmp/wumode-exchange/" + name
			f, err := os.OpenFile(path+".part", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			must(err)
			_, err = f.Write(buf)
			must(err)
			must(f.Close())
			must(os.Rename(path+".part", path))
		}
		readFrame := func(name string, v any) {
			t.Helper()
			deadline := time.Now().Add(45 * time.Second)
			for {
				b, err := os.ReadFile("/tmp/wumode-exchange/" + name)
				if err == nil {
					must(desktop.Decode(b, v))
					return
				}
				if !os.IsNotExist(err) || time.Now().After(deadline) {
					t.Fatal("missing desktop frame", name)
				}
				time.Sleep(100 * time.Millisecond)
			}
		}
		begin := func(r remote.Request, capability string, disconnect bool) *slot {
			t.Helper()
			tree := uuid.New()
			_, err := qry.BindWorkspace(ctx, db.BindWorkspaceParams{WorkspaceID: w, ProjectID: p, DeviceID: destination, ID: tree, LocalPath: "/temporary/" + capability, Branch: "main"})
			must(err)
			var raw [32]byte
			rand.Read(raw[:])
			v := &slot{key: "wd1_" + hex.EncodeToString(raw[:])}
			target := desktop.Target{Workspace: w, Project: p, Device: destination, Operator: session.ActorID, Ticket: r.Ticket, Execution: r.Execution, Snapshot: r.Snapshot, Revision: r.Version}
			v.plan = desktop.Plan{Target: target, Capability: capability, Request: uuid.New(), Approval: uuid.New(), Worktree: sha256.Sum256(tree[:]), Baseline: desktop.Hash{1}, Input: desktop.Hash{2}}
			call(v, "pair", desktop.Pair{Plan: v.plan, Verifier: sha256.Sum256([]byte(v.key))}, 200, nil)
			// A paired plan is still usable tomorrow without another owner
			// interaction. A separately specified limit remains authoritative.
			tag, err := pool.Exec(ctx, "UPDATE desktop_delegations SET issued_at=issued_at-interval '1 day' WHERE execution_id=$1 AND expires_at IS NULL", target.Execution)
			if err != nil || tag.RowsAffected() != 1 {
				t.Fatalf("unexpected pairing deadline: %v %v", tag, err)
			}
			if disconnect {
				_, err = pool.Exec(ctx, "UPDATE desktop_delegations SET expires_at=clock_timestamp()-interval '1 minute' WHERE execution_id=$1", target.Execution)
				must(err)
				call(v, "probe", v.plan, 403, nil)
				_, err = pool.Exec(ctx, "UPDATE desktop_delegations SET expires_at=NULL WHERE execution_id=$1", target.Execution)
				must(err)
			}
			capJSON, err := json.Marshal(capability)
			must(err)
			offer := desktop.Offer{Version: 1, Target: target, Capability: capJSON, Challenge: uuid.New()}
			if exchange && !disconnect && capability == "dsh_proposal" {
				sendFrame("target", target)
				readFrame("offer", &offer)
			}
			if disconnect {
				bad := v.plan
				bad.Request = uuid.New()
				call(v, "probe", bad, 403, nil)
				var proof struct{ Bound desktop.Plan }
				call(v, "probe", v.plan, 200, &proof)
				if proof.Bound != v.plan {
					t.Fatal("unbound proof")
				}
				call(v, "disconnect", bad, 403, nil)
				wrong := *v
				wrong.key = "wd1_" + hex.EncodeToString(make([]byte, 32))
				call(&wrong, "probe", v.plan, 403, nil)
				call(&wrong, "disconnect", v.plan, 403, nil)
				var result struct{ Disconnected desktop.Plan }
				call(v, "disconnect", v.plan, 200, &result)
				if result.Disconnected != v.plan {
					t.Fatal("wrong disconnect acknowledgement")
				}
				call(v, "offer", offer, 403, nil)
				call(v, "disconnect", v.plan, 403, nil)
				call(v, "probe", v.plan, 403, nil)
				var count int
				must(pool.QueryRow(ctx, `SELECT count(*) FROM desktop_audit WHERE execution_id=$1 AND action='disconnect'`, target.Execution).Scan(&count))
				if count != 1 {
					t.Fatal("wrong disconnect count")
				}
				return v
			}
			call(v, "offer", offer, 200, &v.grant)
			var replay desktop.Grant
			call(v, "offer", offer, 200, &replay)
			if replay.Lease != v.grant.Lease || replay.Epoch != v.grant.Epoch || replay.Expires != v.grant.Expires {
				t.Fatal("offer retry renewed authority")
			}
			other := offer
			other.Challenge = uuid.New()
			call(v, "offer", other, 403, nil)
			call(v, "disconnect", v.plan, 403, nil)
			call(v, "dispatch", v.plan, 200, nil)
			call(v, "dispatch", v.plan, 200, nil)
			call(v, "poll", v.grant, 200, &v.task)
			if v.task.Request != v.plan.Request || v.task.Grant.Lease != v.grant.Lease {
				t.Fatal("unbound task")
			}
			return v
		}
		ack := func(v *slot, n int64, event string, code int) {
			t.Helper()
			call(v, "receipt", desktop.Receipt{Target: v.plan.Target, Lease: v.grant.Lease, Epoch: v.grant.Epoch, SourceEpoch: v.grant.Epoch, SourceLease: v.grant.Lease, Request: v.plan.Request, Seq: n, Event: event}, code, nil)
		}
		begin(start(t, a, p), "dsh_proposal", true)
		if exchange {
			v := begin(start(t, a, p), "dsh_proposal", false)
			sendFrame("request", v.task)
			var lost []desktop.Receipt
			readFrame("sent", &lost)
			if len(lost) != 2 {
				t.Fatal("missing original events")
			}
			for _, r := range lost {
				call(v, "receipt", r, 200, nil)
			}
			call(v, "withdraw", v.grant, 200, nil)
			sendFrame("disconnected", true)
			var o desktop.Offer
			readFrame("reconnect", &o)
			var fresh desktop.Grant
			call(v, "offer", o, 200, &fresh)
			sendFrame("grant", fresh)
			var replay []desktop.Receipt
			readFrame("replay", &replay)
			if len(replay) != 3 || replay[2].Event != "uncertain" {
				t.Fatal("wrong recovery")
			}
			var acks []desktop.Receipt
			for _, r := range replay {
				var response desktop.Receipt
				call(v, "receipt", r, 200, &response)
				acks = append(acks, response)
			}
			call(v, "withdraw", fresh, 200, nil)
			var phase desktop.Status
			call(v, "status", v.plan.Target, 200, &phase)
			if phase.Phase != "uncertain" || phase.Sequence != 3 || phase.Available {
				t.Fatal("unsafe restart")
			}
			var count int
			must(pool.QueryRow(ctx, `SELECT count(*) FROM desktop_audit WHERE execution_id=$1 AND action IN ('receipt','model-once')`, v.plan.Target.Execution).Scan(&count))
			if count != 3 {
				t.Fatal("duplicate receipts")
			}
			sendFrame("acks", acks)
			var complete bool
			readFrame("verified", &complete)
			if !complete {
				t.Fatal("local and remote events disagree")
			}
		}

		if os.Getenv("WUMODE_TEST_LEASE_EXPIRY") == "1" {
			pending := start(t, a, p)
			v := begin(pending, "codex_text", false)
			ack(v, 1, "intent", 200)
			ack(v, 2, "approved", 200)
			call(v, "model-once", v.task, 403, nil)
			ack(v, 3, "launch", 200)
			call(v, "model-once", v.task, 200, nil)
			// Lose the reservation reply. Reconnect after the real server deadline.
			delay := time.Until(time.Unix(v.grant.Expires+1, 0))
			if delay <= 0 || delay > 122*time.Second {
				t.Fatal("unexpected deadline")
			}
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				t.Fatal("interrupted")
			}
			call(v, "poll", v.grant, 403, nil)
			call(v, "model-once", v.task, 403, nil)
			ack(v, 4, "result", 403)
			recoverOffer := v.grant.Offer
			recoverOffer.Challenge = uuid.New()
			call(v, "offer", recoverOffer, 403, nil)
			recoverOffer.Capability = desktop.Recovery(v.task.Digest())
			foreign := recoverOffer
			foreign.Target.Device = uuid.New()
			call(v, "offer", foreign, 403, nil)
			var g desktop.Grant
			call(v, "offer", recoverOffer, 200, &g)
			if g.Epoch != v.grant.Epoch+1 || g.Lease == v.grant.Lease {
				t.Fatal("lease reused")
			}
			var phase desktop.Status
			call(v, "poll", g, 200, &phase)
			if phase.Phase != "launch" || phase.Sequence != 3 {
				t.Fatal("recovery dispatched work")
			}
			call(v, "model-once", v.task, 403, nil)
			bad := v.task
			bad.Grant = g
			call(v, "model-once", bad, 403, nil)
			r := desktop.Receipt{Target: v.plan.Target, Lease: g.Lease, Epoch: g.Epoch, SourceEpoch: v.grant.Epoch, SourceLease: v.grant.Lease, Request: v.plan.Request, Seq: 4, Event: "uncertain"}
			call(v, "receipt", r, 200, nil)
			call(v, "receipt", r, 200, nil)
			call(v, "withdraw", g, 200, nil)
			pending.Recipient = status(t, b, p, up.Native).Session
			pending.Key = uuid.New()
			sender("handoff", pending, 409)
			var models, receipts int
			must(pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE action='model-once'),count(*) FILTER(WHERE action='receipt') FROM desktop_audit WHERE workspace_id=$1 AND execution_id=$2`, w, v.plan.Target.Execution).Scan(&models, &receipts))
			if models != 1 || receipts != 4 {
				t.Fatal("duplicate reservation or evidence")
			}
		}
		left, right := begin(work, "agy_text", false), begin(start(t, a, p), "codex_text", false)
		if left.grant.Lease == right.grant.Lease {
			t.Fatal("shared lease")
		}
		call(left, "poll", right.grant, 403, nil)
		foreign := left.grant
		foreign.Offer.Target.Device = uuid.New()
		call(left, "poll", foreign, 403, nil)
		unknown := left.plan.Target
		unknown.Execution = uuid.New()
		call(left, "cancel", unknown, 403, nil)
		for _, v := range []*slot{left, right} {
			ack(v, 1, "intent", 200)
			ack(v, 2, "approved", 200)
			ack(v, 3, "launch", 200)
			// Ignore the first response body and repeat, without consuming another model slot.
			ack(v, 3, "launch", 200)
			var repeated desktop.Request
			call(v, "poll", v.grant, 200, &repeated)
			if repeated.Digest() != v.task.Digest() {
				t.Fatal("task changed on reconnect")
			}
			call(v, "model-once", v.task, 200, nil)
			call(v, "model-once", v.task, 403, nil)
		}
		call(left, "cancel", left.plan.Target, 200, nil)
		var stop desktop.Status
		call(left, "poll", left.grant, 200, &stop)
		if !stop.CancelRequested {
			t.Fatal("missing cancellation")
		}
		earlyTransfer := work
		earlyTransfer.Recipient = status(t, b, p, up.Native).Session
		earlyTransfer.Key = uuid.New()
		sender("handoff", earlyTransfer, 409)
		ack(left, 4, "result", 403)
		ack(left, 4, "stopped", 200)
		ack(left, 4, "stopped", 200)
		earlyTransfer.Key = uuid.New()
		sender("handoff", earlyTransfer, 409)
		call(left, "withdraw", left.grant, 200, nil)
		ack(left, 5, "result", 403)
		ack(right, 4, "result", 200)
		ack(right, 5, "exit_ok", 200)
		ack(right, 5, "exit_ok", 200)
		var finished desktop.Status
		call(right, "poll", right.grant, 200, &finished)
		if finished.Phase != "exit_ok" || finished.Sequence != 5 {
			t.Fatal("finished task redelivered")
		}
		call(right, "cancel", right.plan.Target, 403, nil)
		call(right, "withdraw", right.grant, 200, nil)
		var peer desktop.Status
		call(right, "status", right.plan.Target, 200, &peer)
		if peer.Phase != "exit_ok" || peer.CancelRequested || peer.Sequence != 5 {
			t.Fatal("peer changed")
		}
		var reservations, dispatches, receipts int
		must(pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE action='model-once'),count(*) FILTER(WHERE action='dispatch'),count(*) FILTER(WHERE action='receipt') FROM desktop_audit WHERE workspace_id=$1 AND execution_id IN ($2,$3)`, w, left.plan.Target.Execution, right.plan.Target.Execution).Scan(&reservations, &dispatches, &receipts))
		if reservations != 2 || dispatches != 2 || receipts != 9 {
			t.Fatal("unexpected duplicate audit")
		}
		work.Recipient = status(t, b, p, up.Native).Session
		work.Key = uuid.New()
		stale := work
		stale.Snapshot = uuid.New()
		sender("handoff", stale, 409)
		work.Key = uuid.New()
		sent := sender("handoff", work, 200)
		if replay := sender("handoff", work, 200); replay.Version != sent.Version || replay.State != sent.State {
			t.Fatal("handoff replay changed result")
		}
		if sent.Version != run.Version+1 || sent.State != "todo" || sent.Session != active.Session || sent.Device != a.Device {
			t.Fatal("unexpected sender receipt")
		}
		assigned := receiver("context", read, 200)
		if check(assigned, true) != result || assigned.Version != sent.Version || assigned.Session != work.Recipient || !assigned.Assigned || assigned.Execution != nil || assigned.Snapshot == nil || *assigned.Snapshot != work.Snapshot || assigned.State != "todo" {
			t.Fatal("receiving context did not match sender")
		}
		if sender("context", read, 200).Assigned {
			t.Fatal("sender still assigned")
		}
		read.Version, read.Snapshot, read.Key, read.Workspace = assigned.Version, *assigned.Snapshot, uuid.New(), work.Workspace
		next := receiver("start", read, 200)
		if next.Execution == nil || *next.Execution == work.Execution || next.Device != b.Device || next.Session != work.Recipient {
			t.Fatal("execution identity reused")
		}
		work.Key = uuid.New()
		sender("report", work, 409)
	})

	t.Run("cross_device_handoff_does_not_move_sibling_tickets", func(t *testing.T) {
		first, second, third := start(t, a, p), start(t, a, p), start(t, b, p)
		// Same native ID on device B cannot write or implicitly take over A's run.
		send(t, "report", b.Hub[p], first, 409)
		first.Version = send(t, "block", a.Hub[p], first, 200).Version
		next := first
		next.Kind, next.Key = "continue_blocked", uuid.New()
		send(t, "start", b.Hub[p], next, 409)
		first.Key = uuid.New()
		first.Recipient = status(t, b, q, native.String()).Session
		send(t, "handoff", a.Hub[p], first, 409)
		first.Key, first.Recipient = uuid.New(), status(t, b, p, native.String()).Session
		receipt := send(t, "handoff", a.Hub[p], first, 200)
		if receipt.State != "todo" {
			t.Fatal("handoff did not leave a startable assignment")
		}
		read := remote.Request{Project: p, Native: first.Native, Ticket: first.Ticket}
		assigned := send(t, "context", b.Hub[p], read, 200)
		if !assigned.Assigned || assigned.Execution != nil || assigned.Session != first.Recipient {
			t.Fatal("wrong recipient")
		}
		read.Version, read.Snapshot, read.Key, read.Workspace = assigned.Version, *assigned.Snapshot, uuid.New(), first.Workspace
		current := send(t, "start", b.Hub[p], read, 200)
		if current.Session != first.Recipient || current.Device != b.Device || *current.Execution == first.Execution {
			t.Fatal("device handoff lost identity")
		}
		first.Version, first.Key = current.Version, uuid.New()
		send(t, "report", a.Hub[p], first, 409)
		read.Execution, read.Version, read.Key, read.Summary = *current.Execution, current.Version, uuid.New(), "Transferred"
		send(t, "report", b.Hub[p], read, 200)
		send(t, "report", a.Hub[p], second, 200)
		send(t, "report", b.Hub[p], third, 200)
	})

	t.Run("continue_after_source_session_ended", func(t *testing.T) {
		in := start(t, a, p)
		in.Native, in.Key, in.Kind = uuid.NewString(), uuid.New(), "continue_active"
		run := send(t, "start", a.Hub[p], in, 200)
		tag, err := pool.Exec(ctx, "UPDATE collaboration_sessions SET ended_at=clock_timestamp() WHERE id=$1", run.Session)
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatal("end source session", err)
		}
		in.Native, in.Key, in.Version, in.Execution = uuid.NewString(), uuid.New(), run.Version, *run.Execution
		send(t, "start", a.Hub[p], in, 200)
	})

	t.Run("one_session_continues_two_active_tickets", func(t *testing.T) {
		thread := uuid.NewString()
		for _, old := range []remote.Request{start(t, a, p), start(t, a, p)} {
			next := old
			next.Native, next.Key, next.Kind = thread, uuid.New(), "continue_active"
			send(t, "start", b.Hub[p], next, 409)
			run := send(t, "start", a.Hub[p], next, 200)
			old.Version = run.Version
			send(t, "report", a.Hub[p], old, 409)
			next.Kind, next.Execution, next.Version, next.Key = "", *run.Execution, run.Version, uuid.New()
			send(t, "report", a.Hub[p], next, 200)
		}
	})

	t.Run("competing_continuations_and_replay", func(t *testing.T) {
		orig := start(t, a, p)
		key := a.Hub[p]
		c := send(t, "context", key, remote.Request{Project: p, Native: uuid.NewString(), Ticket: orig.Ticket}, 200)
		if c.Continuable == nil || *c.Continuable != orig.Execution || c.Execution != nil {
			t.Fatal("missing active continuation")
		}
		next := orig
		next.Kind, next.Native, next.Key = "continue_active", uuid.NewString(), uuid.New()
		bad := next
		bad.Snapshot = uuid.New()
		send(t, "start", key, bad, 409)
		bad = next
		bad.Recipient = status(t, b, p, native.String()).Session
		send(t, "start", key, bad, 400)
		type outcome struct {
			in       remote.Request
			response *httptest.ResponseRecorder
		}
		results := make(chan outcome, 2)
		gate := make(chan struct{})
		for i := 0; i < 2; i++ {
			candidate := next
			candidate.Native = uuid.NewString()
			status(t, a, p, candidate.Native)
			// The same request key in two sessions must not replay the other's receipt.
			go func() { <-gate; results <- outcome{candidate, request("start", key, candidate)} }()
		}
		close(gate)
		winner, loser := <-results, <-results
		if loser.response.Code == 200 {
			winner, loser = loser, winner
		}
		if winner.response.Code != 200 || loser.response.Code != 409 {
			t.Fatalf("expected one winner, got %d and %d", winner.response.Code, loser.response.Code)
		}
		var run remote.Response
		if json.Unmarshal(winner.response.Body.Bytes(), &run) != nil || run.Execution == nil || run.Version != orig.Version+2 {
			t.Fatal("bad winning receipt")
		}
		if run.Session != status(t, a, p, winner.in.Native).Session {
			t.Fatal("wrong winner")
		}
		retry := send(t, "start", key, winner.in, 200)
		if retry.Execution == nil || *retry.Execution != *run.Execution {
			t.Fatal("lost idempotency")
		}
		changed := winner.in
		changed.Summary = "different payload"
		send(t, "start", key, changed, 409)
		var active, prior, events int
		err := pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE state='active'),count(*) FILTER(WHERE state='handed_off'),
 (SELECT count(*) FROM run_events WHERE ticket_id=$1 AND kind='continue_active')
 FROM executions WHERE ticket_id=$1`, orig.Ticket).Scan(&active, &prior, &events)
		if err != nil || active != 1 || prior != 1 || events != 1 {
			t.Fatal("inconsistent audit", active, prior, events, err)
		}
		// Return to the original conversation. Its first execution stays stale.
		block := remote.Request{Project: p, Native: winner.in.Native, Ticket: orig.Ticket, Version: run.Version, Execution: *run.Execution, Snapshot: *run.Snapshot, Summary: "Return", Key: uuid.New()}
		back := block
		back.Workspace = orig.Workspace
		back.Native, back.Key, back.Kind = orig.Native, uuid.New(), "continue_blocked"
		back.Version = send(t, "block", key, block, 200).Version
		activeRun := send(t, "start", key, back, 200)
		orig.Key, orig.Version = uuid.New(), activeRun.Version
		send(t, "report", key, orig, 409)
		orig.Key, orig.Execution = uuid.New(), *activeRun.Execution
		send(t, "report", key, orig, 200)
		send(t, "start", key, winner.in, 200)
		current := send(t, "context", key, remote.Request{Native: orig.Native, Project: p, Ticket: orig.Ticket}, 200)
		if current.Execution == nil || *current.Execution != orig.Execution || current.Version != activeRun.Version {
			t.Fatal("late receipt changed current assignment")
		}
	})

	t.Run("revoke_one_device_across_projects", func(t *testing.T) {
		d := connect()
		sibling := start(t, b, p)
		one, two := start(t, d, p), start(t, d, q)
		send(t, "report", d.Hub[p], one, 200)
		thread := uuid.NewString()
		status(t, d, p, thread)
		if err := grants.RevokeDevice(ctx, owner, d.Device); err != nil {
			t.Fatal(err)
		}
		send(t, "report", d.Hub[p], one, 401)
		send(t, "report", d.Hub[q], two, 401)
		send(t, "status", d.Hub[p], remote.Request{Project: p, Native: thread}, 401)
		send(t, "report", b.Hub[p], sibling, 200)
	})

	t.Run("revoke_queued_writes", func(t *testing.T) {
		d := connect()
		in := start(t, d, p)
		var grant uuid.UUID
		if err := pool.QueryRow(ctx, "SELECT grant_id FROM consent_projects WHERE workspace_id=$1 AND device=$2 AND project_id=$3", w, d.Device, p).Scan(&grant); err != nil {
			t.Fatal(err)
		}
		// Hold only the disposable receipt table. Wait for authorization to finish
		// and the write to queue, then commit revocation before the mutation runs.
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err = tx.Exec(ctx, "LOCK TABLE command_receipts IN ACCESS EXCLUSIVE MODE"); err != nil {
			t.Fatal(err)
		}
		plan := remote.Request{Native: in.Native, Project: p, Key: uuid.New(), Kind: "reference", Object: uuid.New(), Title: "Queued", Source: "fixture"}
		result := make(chan int, 2)
		go func() { result <- request("report", d.Hub[p], in).Code }()
		go func() { result <- request("manage", d.Hub[p], plan).Code }()
		deadline := time.Now().Add(10 * time.Second)
		for {
			var waiting bool
			if err = tx.QueryRow(ctx, "SELECT count(*)>=2 FROM pg_locks WHERE relation='command_receipts'::regclass AND NOT granted AND mode='AccessShareLock'").Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			if waiting {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("requests never reached receipt lookup")
			}
			time.Sleep(10 * time.Millisecond)
		}
		if err = grants.RevokeGrant(ctx, owner, grant); err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if code := <-result; code != 409 {
				t.Errorf("queued write after revocation returned %d", code)
			}
		}
		var written bool
		if err = pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM remote_progress WHERE execution_id=$1) OR EXISTS(SELECT FROM project_records WHERE id=$2)", in.Execution, plan.Object).Scan(&written); err != nil || written {
			t.Fatal("project changed after revocation", err)
		}
		send(t, "report", d.Hub[p], in, 401)
		status(t, d, q, native.String())
	})
}
