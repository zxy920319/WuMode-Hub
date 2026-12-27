package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/githubapp"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// No request ever reaches GitHub, including on an unexpected path.
type businessProjectTransport struct {
	t        *testing.T
	repo     githubapp.RepoInfo
	pulls    map[int64]githubapp.Pull
	calls    int
	failScan bool
	open     []githubapp.Pull
	limited  bool
}

func (f *businessProjectTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.calls++
	if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "api.github.com" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
		f.t.Fatal("unexpected method, origin or credentials on public repository lookup")
	}
	root := "/repos/" + f.repo.FullName
	var body any
	code := 200
	switch r.URL.Path {
	case root:
		body = f.repo
	case root + "/pulls/7":
		body = f.pulls[7]
	case root + "/pulls/8":
		if f.failScan {
			code = 403
		}
		body = f.pulls[8]
	case root + "/pulls":
		body = []githubapp.Pull{f.pulls[8]}
		if r.URL.Query().Get("state") == "open" {
			body = f.open
			if f.limited {
				code = 429
			}
		}
	default:
		f.t.Fatalf("unexpected GitHub request path %q", r.URL.Path)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(raw)), Request: r}, nil
}

func testBusinessProject(t *testing.T, h *ownerServer, call func(string, string, any, any, ...int), fresh db.DeviceBundle, p uuid.UUID, native string) {
	t.Helper()
	ctx, ws, pool := t.Context(), h.store.Workspace, h.store.Pool
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	encode := func(v any) json.RawMessage { t.Helper(); raw, err := json.Marshal(v); must(err); return raw }
	var status remote.Response
	call(remote.Prefix+"status", fresh.Hub[p], remote.Request{Project: p, Native: native}, &status, 200)
	var actor uuid.UUID
	must(pool.QueryRow(ctx, `SELECT actor_id FROM collaboration_sessions WHERE workspace_id=$1 AND project_id=$2 AND id=$3`, ws, p, status.Session).Scan(&actor))
	run := func(key uuid.UUID, action string, input any, decision uuid.UUID, want int) json.RawMessage {
		t.Helper()
		task := businessTask{Operation: "workspace." + action, Input: encode(input), Decision: decision}
		req := remote.Request{Kind: "business", Project: p, Native: native, Task: encode(task), Key: key}
		if want != 200 {
			call(remote.Prefix+"manage", fresh.Hub[p], req, nil, want)
			return nil
		}
		var result remote.Response
		call(remote.Prefix+"manage", fresh.Hub[p], req, &result, 200)
		if result.Session != status.Session || result.Device != fresh.Device {
			t.Fatal("workspace request lost caller")
		}
		return result.Context
	}
	read := func(action string, out any) {
		t.Helper()
		must(json.Unmarshal(run(uuid.Nil, action, struct{}{}, uuid.Nil, 200), out))
	}
	write := func(action string, v panelCommand) uuid.UUID {
		t.Helper()
		key := uuid.New()
		for range 2 {
			var result struct{ OK bool }
			must(json.Unmarshal(run(key, action, v, uuid.Nil, 200), &result))
			if !result.OK {
				t.Fatal(action, "missing success receipt")
			}
		}
		return key
	}
	// Even with the same business grant in both projects, IDs cannot change
	// the target project selected by the request envelope.
	var other uuid.UUID
	for id := range fresh.Hub {
		if id != p {
			other = id
			break
		}
	}
	if other == uuid.Nil {
		t.Fatal("expected a second authorized project")
	}
	rejectElsewhere := func(action string, cmd panelCommand) {
		t.Helper()
		task := businessTask{Operation: "workspace." + action, Input: encode(cmd)}
		req := remote.Request{Kind: "business", Project: other, Native: native, Task: encode(task), Key: uuid.New()}
		call(remote.Prefix+"manage", fresh.Hub[other], req, nil, 409)
	}
	var project panelCommand
	read("project_get", &project)
	if project.ID != p || project.Version < 1 {
		t.Fatal("missing project version")
	}
	project.Name = "Project fixture"
	project.Category = "Sample"
	project.Background = "forest"
	project.Dimming = 40
	key := write("project", project)
	run(uuid.New(), "project", project, uuid.Nil, 409)
	changed := project
	changed.Name = "Different name"
	run(key, "project", changed, uuid.Nil, 409)
	read("project_get", &changed)
	if changed.ID != p || changed.Version != project.Version+1 || changed.Name != project.Name || changed.Category != project.Category || changed.Background != "forest" || changed.Dimming != 40 {
		t.Fatal("project update was lost or replayed")
	}
	changed.Archived = true
	run(uuid.New(), "project", changed, uuid.Nil, 400)
	changed.Archived = false
	changed.Repository = &repoSetting{URL: "https://github.com/example/other.git", Branch: "main"}
	run(uuid.New(), "project", changed, uuid.Nil, 400)

	// The archive uses a file version ID, not the project row version.
	file, version := uuid.New(), uuid.New()
	_, err := pool.Exec(ctx, `WITH f AS (INSERT INTO project_files(workspace_id,project_id,id,current_version)
 VALUES($1,$2,$3,$4) RETURNING *)
 INSERT INTO file_versions(workspace_id,project_id,file_id,id,name,mime,bytes,sha256,actor_id,state)
 SELECT workspace_id,project_id,id,current_version,'test.txt','text/plain',0,repeat('0',64),$5,'ready' FROM f`, ws, p, file, version, actor)
	must(err)
	archive := panelCommand{ID: file, Archived: true, TargetRef: uuid.NewString()}
	run(uuid.New(), "archive_file", archive, uuid.Nil, 409)
	archive.TargetRef = version.String()
	rejectElsewhere("archive_file", archive)
	write("archive_file", archive)
	run(uuid.New(), "archive_file", archive, uuid.Nil, 409)
	checkArchive := func(archived bool) {
		t.Helper()
		var rows []struct {
			ID, Actor uuid.UUID
			Archived  bool
			Version   string
		}
		read("archives", &rows)
		for _, row := range rows {
			if row.ID == file && row.Archived == archived && row.Version == version.String() && (!archived || row.Actor == actor) {
				return
			}
		}
		t.Fatal("missing archive state", archived)
	}
	checkArchive(true)
	archive.Archived = false
	write("archive_file", archive)
	checkArchive(false)

	// A repository can be connected only after approval of the specific target.
	transport := &businessProjectTransport{t: t, repo: githubapp.RepoInfo{ID: 4711, FullName: "example/workspace", Branch: "main"}, pulls: map[int64]githubapp.Pull{}}
	now := time.Now().UTC().Truncate(time.Second)
	for _, n := range []int64{7, 8} {
		pull := githubapp.Pull{Number: n, URL: fmt.Sprintf("https://github.com/%s/pull/%d", transport.repo.FullName, n), State: "closed", Merged: true, MergedAt: &now, Updated: now, SHA: strings.Repeat(fmt.Sprint(n), 40), Title: fmt.Sprintf("Change %d", n)}
		pull.Base.Repo = transport.repo
		transport.pulls[n] = pull
	}
	previous := http.DefaultTransport
	http.DefaultTransport = transport
	defer func() { http.DefaultTransport = previous }()
	run(uuid.New(), "sync", panelCommand{ID: uuid.New()}, uuid.Nil, 409)
	binding := panelCommand{ID: uuid.New(), Name: transport.repo.FullName}
	request := func(key uuid.UUID) uuid.UUID {
		t.Helper()
		var result struct {
			Decision uuid.UUID
			State    string
		}
		must(json.Unmarshal(run(key, "bind", binding, uuid.Nil, 200), &result))
		if result.State != "pending" || result.Decision == uuid.Nil {
			t.Fatal("expected owner confirmation of repository")
		}
		call("/owner/business-decision", "", map[string]any{"id": result.Decision, "approve": true}, nil, 204)
		return result.Decision
	}
	oldKey, bindKey := uuid.New(), uuid.New()
	old, decision := request(oldKey), request(bindKey)
	substitute := binding
	substitute.Name = "example/other"
	run(bindKey, "bind", substitute, decision, 403)
	if transport.calls != 0 {
		t.Fatal("unexpected provider access before approval was applied")
	}
	run(bindKey, "bind", binding, decision, 200)
	run(bindKey, "bind", binding, decision, 200)
	run(oldKey, "bind", binding, old, 409)
	if transport.calls != 1 {
		t.Fatal("replayed provider lookup")
	}
	var ok bool
	must(pool.QueryRow(ctx, `SELECT actor_id=$3 AND binding_revision=1 AND version=1 FROM project_repository_settings WHERE workspace_id=$1 AND project_id=$2`, ws, p, actor).Scan(&ok))
	if !ok {
		t.Fatal("binding actor or version mismatch")
	}

	imported := panelCommand{ID: uuid.New(), Body: transport.pulls[7].URL}
	run(uuid.New(), "import", panelCommand{ID: uuid.New(), Body: "invalid"}, uuid.Nil, 400)
	write("import", imported)
	if transport.calls != 2 {
		t.Fatal("replayed import fetched the pull twice")
	}
	var rows []changeRow
	read("changes", &rows)
	if len(rows) != 1 || rows[0].Number != 7 || rows[0].Status != "merged" || rows[0].SHA != transport.pulls[7].SHA {
		t.Fatal("missing verified merge")
	}
	id := rows[0].ID
	note := panelCommand{ID: uuid.New(), Body: id.String(), Note: "Follow-up"}
	rejectElsewhere("annotate", note)
	write("annotate", note)
	note.Note = "Changed"
	run(uuid.New(), "annotate", note, uuid.Nil, 409)
	fact := changeFact{Kind: "check", Coverage: "pass", Summary: "Checked", Evidence: "https://example.test/ci", SHA: rows[0].SHA}
	revision := panelCommand{ID: uuid.New(), Body: id.String(), Note: string(encode(fact))}
	rejectElsewhere("fact", revision)
	write("fact", revision)
	fact.Coverage = "fail"
	revision.Note = string(encode(fact))
	run(uuid.New(), "fact", revision, uuid.Nil, 409)
	revision.ID = uuid.New()
	revision.Body = uuid.NewString()
	run(uuid.New(), "fact", revision, uuid.Nil, 409)
	read("changes", &rows)
	if len(rows) != 1 || len(rows[0].Notes) != 1 || rows[0].Notes[0].Body != "Follow-up" || rows[0].Notes[0].Actor != actor || len(rows[0].Facts) != 1 || rows[0].Facts[0].Actor != actor || rows[0].Facts[0].Fact.Coverage != "pass" {
		t.Fatal("incorrect attribution or duplicate delivery evidence")
	}

	// A provider gap leaves no cursor or success receipt. Retry the original request.
	scan := panelCommand{ID: uuid.New()}
	key = uuid.New()
	transport.failScan = true
	run(key, "sync", scan, uuid.Nil, 503)
	must(pool.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM delivery_sync WHERE workspace_id=$1 AND project_id=$2)`, ws, p).Scan(&ok))
	if !ok {
		t.Fatal("failed sync advanced cursor")
	}
	transport.failScan = false
	run(key, "sync", scan, uuid.Nil, 200)
	count := transport.calls
	run(key, "sync", scan, uuid.Nil, 200)
	if count != transport.calls {
		t.Fatal("replayed sync made another provider request")
	}
	read("changes", &rows)
	must(pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM delivery_sync WHERE workspace_id=$1 AND project_id=$2 AND revision=1 AND cursor_at IS NOT NULL AND success_at IS NOT NULL)`, ws, p).Scan(&ok))
	if !ok {
		t.Fatal("successful scan did not advance cursor")
	}
	if len(rows) != 2 || rows[0].Number+rows[1].Number != 15 {
		t.Fatal("sync did not import the second PR")
	}
	testPullLinks(t, h, transport, p, actor, run, rejectElsewhere)
}
