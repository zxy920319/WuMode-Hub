package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

func TestMemorySpaces(t *testing.T) {
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	w, p, peer := uuid.New(), uuid.New(), uuid.New()
	s := &ownerServer{store: db.Owners{Pool: migratedTestPool(t), Workspace: w}}
	must(s.store.Bootstrap(ctx, uuid.NewString()))
	for id, key := range map[uuid.UUID]string{p: "WUWEB", peer: "PEER"} {
		_, err := db.New(s.store.Pool).CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: id, ProjectKey: key, Name: key, DefaultTicketType: "general"})
		must(err)
	}
	work := t.TempDir()
	bare := filepath.Join(t.TempDir(), "library.git")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = work
		if data, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(err, string(data))
		}
	}
	git("init", "-b", "main")
	for key, data := range map[string]string{
		"registry/projects.yaml":                          "projects:\n- project_id: " + peer.String() + "\n  slug: peer\n  spaces: [other]\n",
		"registry/spaces.yaml":                            "spaces: [{id: wumode, name: WuMode}, {id: other, name: Other}]\n",
		"data/spaces/wumode/architecture/ARCHITECTURE.md": "---\nschema_version: '1.0'\nid: reference:architecture\ntype: reference\nspace_id: wumode\ntitle: Architecture\nscope: space\nrevision: 1\nupdated_at: '2026-01-02T00:00:00Z'\nsource: {system: git, ref: architecture}\n---\n# Architecture\n\nOriginal\n",
		"data/spaces/wumode/collaboration.md":             "---\nschema_version: '1.0'\nid: reference:wumode-collaboration\ntype: reference\nspace_id: wumode\ntitle: Charter\nscope: space\nrevision: 1\nupdated_at: '2026-01-02T00:00:00Z'\nsource: {system: git, ref: team}\n---\n# Charter\n\nSpaceRecoveryMarker\n",
		"data/projects/peer/project.md":                   "---\nschema_version: '1.0'\nid: project:" + peer.String() + "\ntype: project\nproject_id: " + peer.String() + "\ntitle: PeerOnlyPrivate\nscope: project\nrevision: 1\nupdated_at: '2026-01-02T00:00:00Z'\nsource: {system: git, ref: peer}\n---\n# PeerOnlyPrivate\n",
	} {
		path := filepath.Join(work, key)
		must(os.MkdirAll(filepath.Dir(path), 0700))
		must(os.WriteFile(path, []byte(data), 0600))
	}
	git("add", ".")
	git("-c", "user.name=Tests", "-c", "user.email=test@localhost", "-c", "commit.gpgsign=false", "commit", "-m", "fixture")
	git("clone", "--bare", work, bare)
	git("--git-dir="+bare, "remote", "remove", "origin")
	t.Setenv("WUMODE_MEMORY_GIT_DIR", bare)
	t.Setenv("WUMODE_MEMORY_REPOSITORY_ID", "42")
	t.Setenv("WUMODE_MEMORY_BRANCH", "main")
	var err error
	s.memorySource, err = s.configureLibrary()
	must(err)
	idx := s.store.MemoryIndex(42, "main")
	must(idx.Sync(ctx, 42, "main", s.localMemory.Head, s.localMemory.Tree, false))
	must(s.localAdmin(ctx, "memory-local-enable"))
	owner := workCaller{owner: true, actor: w, project: p}
	type response struct {
		Commit, Preview, Status string
		Before, After           []string
	}
	run := func(c workCaller, in memoryCommand, want error) response {
		t.Helper()
		raw, e := s.runMemory(ctx, in, c)
		if !errors.Is(e, want) || bytes.Contains(raw, []byte("PeerOnlyPrivate")) {
			t.Fatalf("%s: %v, want %v", in.Action, e, want)
		}
		var r response
		if e == nil {
			must(json.Unmarshal(raw, &r))
		}
		return r
	}
	list := memoryCommand{Project: p, personalRequest: personalRequest{Action: "space_list"}}
	run(workCaller{actor: uuid.New(), project: p, mayWrite: true}, list, deniedMemory)
	run(workCaller{actor: w, project: peer, owner: true}, list, deniedMemory)
	must(s.localAdmin(ctx, "memory-local-freeze"))
	frozen := list
	frozen.Action, frozen.Space, frozen.Commit = "space_preview", "wumode", run(owner, list, nil).Commit
	run(owner, frozen, conflictMemory)
	must(s.localAdmin(ctx, "memory-local-enable"))
	prepare := func(origin, target string) memoryCommand {
		in := list
		in.Commit = run(owner, list, nil).Commit
		in.Action, in.Origin, in.Space = "space_preview", origin, target
		in.Preview = run(owner, in, nil).Preview
		in.Action, in.RequestID, in.Confirm, in.Decision = "space_apply", uuid.New(), true, "explicit"
		return in
	}
	join := prepare("", "wumode")
	invalid := join
	invalid.Confirm = false
	run(owner, invalid, deniedMemory)
	invalid.Confirm = true
	invalid.Space = "other"
	run(owner, invalid, conflictMemory)
	stale := prepare("", "other")
	lock := filepath.Join(bare, "refs", "heads", "main.lock")
	must(os.MkdirAll(filepath.Dir(lock), 0700))
	must(os.WriteFile(lock, nil, 0600))
	pending := run(owner, join, nil)
	if pending.Status != "saved_pending_index" {
		t.Fatal("failed publication reported as indexed")
	}
	// Git still points to the original commit. Membership isn't visible yet.
	_, before := s.foundationSources(ctx, db.MemoryIdentity{Project: p}, func() bool { return true })
	if before == nil || before.Status != "not_visible" || before.Document != "" || before.Commit != "" {
		t.Fatalf("pending membership leaked a reference: %+v", before)
	}
	must(os.Remove(lock))
	receipt := list
	receipt.Action, receipt.Receipt = "receipt", join.RequestID
	if r := run(owner, receipt, nil); r.Commit != pending.Commit || r.Status != "searchable" {
		t.Fatal("failed reconciliation")
	}
	if r := run(owner, join, nil); r.Commit != pending.Commit || r.Status != "searchable" {
		t.Fatal("replayed write")
	}
	run(owner, stale, conflictMemory)
	run(owner, invalid, conflictMemory)
	bad := list
	bad.Action, bad.Commit = "space_preview", pending.Commit
	for _, target := range []string{"", "wumode", "missing"} {
		bad.Space = target
		run(owner, bad, badMemory)
	}
	check := func(shared bool) string {
		t.Helper()
		view, err := idx.View(ctx, db.MemoryIdentity{Project: p}, true)
		must(err)
		_, ok := view.Documents["reference:wumode-collaboration"]
		who := db.MemoryIdentity{Project: p}
		_, ref := s.foundationSources(ctx, who, func() bool { return true })
		if ref == nil || (shared && (ref.Status != "verified" || ref.Commit != view.Commit || !s.currentCharter(ctx, ref))) || (!shared && ref.Status != "unconfigured") {
			t.Fatalf("charter scope: %+v", ref)
		}
		_, denied := s.foundationSources(ctx, who, func() bool { return false })
		if denied.Status != "not_visible" || denied.Document != "" || denied.Commit != "" {
			t.Fatal("ungranted reference")
		}
		_, leaked := view.Documents["project:"+peer.String()]
		if ok != shared || leaked {
			t.Fatal("unexpected visibility")
		}
		tree, err := s.localMemory.Tree(ctx, view.Commit)
		must(err)
		blob, ok := tree.BlobID("data/projects/" + p.String() + "/project.md")
		if !ok {
			t.Fatal("missing private project file")
		}
		return blob
	}
	original := check(true)
	_, err = s.store.Pool.Exec(ctx, "UPDATE memory_source_state SET target_commit=repeat('c',40) WHERE source_id=$1", idx.Source)
	must(err)
	_, lag := s.foundationSources(ctx, db.MemoryIdentity{Project: p}, func() bool { return true })
	if lag == nil || lag.Status != "index_changed" || lag.Document != "" || lag.Commit != "" {
		t.Fatalf("stale index leaked a reference: %+v", lag)
	}
	_, err = s.store.Pool.Exec(ctx, "UPDATE memory_source_state SET target_commit=$1 WHERE source_id=$2", pending.Commit, idx.Source)
	must(err)
	t.Run("managed architecture", func(t *testing.T) {
		before, err := idx.Active(ctx)
		must(err)
		edit := list
		edit.Action, edit.Commit, edit.Origin, edit.Revision, edit.Decision, edit.RequestID = "architecture_update", before.CommitSha, "reference:architecture", 1, "explicit", uuid.New()
		edit.Body, edit.Note = "# Architecture\n\nRevised\n", "Explain architecture"
		run(owner, edit, deniedMemory)
		edit.Confirm = true
		wrong := edit
		wrong.Origin = "reference:wumode-collaboration"
		run(owner, wrong, deniedMemory)
		must(os.WriteFile(lock, nil, 0600))
		first := run(owner, edit, nil)
		if first.Status != "saved_pending_index" {
			t.Fatal(first)
		}
		must(os.Remove(lock))
		again := run(owner, edit, nil)
		if again.Commit != first.Commit || again.Status != "searchable" {
			t.Fatal(again)
		}
		local, err := s.localProgress(ctx)
		must(err)
		view, err := idx.View(ctx, db.MemoryIdentity{Project: p}, true)
		must(err)
		d, err := db.New(s.store.Pool).MemoryDocument(ctx, view, edit.Origin)
		must(err)
		if local.GitHead != first.Commit || local.Head != view.Commit || local.Head != first.Commit || !strings.Contains(d.Markdown, "Revised") || !strings.Contains(d.Markdown, "revision: 2") {
			t.Fatal(local, d)
		}
		edit.Body += "concurrent"
		run(owner, edit, conflictMemory)
		edit.RequestID = uuid.New()
		run(owner, edit, conflictMemory)
	})
	run(owner, prepare("wumode", "other"), nil)
	if check(false) != original {
		t.Fatal("migration changed private data")
	}
	run(owner, prepare("other", "wumode"), nil)
	check(true)
	run(owner, prepare("", "other"), nil)
	if r := run(owner, prepare("wumode", ""), nil); strings.Join(r.After, ",") != "other" {
		t.Fatal("unrelated membership lost")
	}
	check(false)
	run(owner, prepare("other", ""), nil)
	for _, key := range []string{"SOLO", "SOLOGIT", "SPACE", "SPACEGIT", "WISH", "WISHGIT", "SPACEWISH", "SPACEWISHGIT"} {
		t.Run("first session "+key, func(t *testing.T) { checkProjectSetup(t, s, key, bare) })
	}
	if root := os.Getenv("WUMODE_RELOCATION_CLI"); root != "" {
		t.Run("trusted relocation", func(t *testing.T) { testSpaceRelocation(t, s, p, peer, root) })
	}
}

func testSpaceRelocation(t *testing.T, s *ownerServer, p, peer uuid.UUID, root string) {
	if runtime.GOOS != "windows" {
		t.Skip("requires DPAPI")
	}
	if !filepath.IsAbs(root) {
		t.Fatal("absolute CLI checkout required")
	}
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	must(err)
	keys := relocationFixture{key: priv}
	serve := func() (*httptest.Server, func()) {
		srv := httptest.NewUnstartedServer(nil)
		var live atomic.Pointer[ownerServer]
		restart := func() {
			h, e := ownerHandler(s.store, "https://"+srv.Listener.Addr().String(), "")
			must(e)
			h.keys = keys
			h.memorySource, e = h.configureLibrary()
			must(e)
			must(h.resumeLocalMemory(ctx))
			h.app = &installedCalendar{root: "../../apps/web/calendar-dist", project: p}
			live.Store(h)
		}
		restart()
		srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { live.Load().ServeHTTP(w, r) })
		srv.StartTLS()
		t.Cleanup(srv.Close)
		return srv, restart
	}
	old, _ := serve()
	token, err := s.store.OpenBrowserSession(ctx)
	must(err)
	who, err := s.store.Resolve(ctx, token)
	must(err)
	owner := uuid.MustParse(who.SessionID)
	grants := db.Grants{Owners: s.store, Keys: keys}
	var raw [32]byte
	rand.Read(raw[:])
	challenge := sha256.Sum256(raw[:])
	must(grants.ApproveDevice(ctx, owner, db.Consent{Business: true, Label: "Space recovery", Challenge: hex.EncodeToString(challenge[:])}))
	native := uuid.New()
	b, err := grants.Connect(ctx, hex.EncodeToString(raw[:]), native, t.TempDir(), "main")
	must(err)
	dir, exe := isolatedRelocationClient(t, root, old, b)
	env := append(os.Environ(), "APPDATA="+filepath.Join(dir, "empty-config"), "WUMODE_SESSION_ID="+native.String(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"), "PYTHONUTF8=1")
	type fields = map[string]any
	run := func(body any, want string, ok bool, args ...string) []byte {
		t.Helper()
		data, e := json.Marshal(body)
		must(e)
		cmd := exec.CommandContext(ctx, exe, append([]string{"--project", p.String()}, args...)...)
		cmd.Dir, cmd.Env, cmd.Stdin = dir, env, bytes.NewReader(data)
		var log bytes.Buffer
		cmd.Stderr = &log
		out, e := cmd.Output()
		if (e == nil) != ok || ok && (!json.Valid(out) || !bytes.Contains(out, []byte(want))) || !ok && len(out) > 0 || bytes.Contains(out, []byte("PeerOnlyPrivate")) {
			t.Fatalf("unexpected result for %v, want %q (%v), %v: %.150s", args, want, ok, e, log.String())
		}
		return out
	}
	work := func(in fields, want string) fields {
		t.Helper()
		var res fields
		must(json.Unmarshal(run(in, want, true, "memory", "work"), &res))
		return res
	}
	change := func(from, to string) fields {
		t.Helper()
		in := fields{"Action": "space_preview", "Commit": work(fields{"Action": "space_list"}, "Writable")["Commit"], "Origin": from, "Space": to}
		in["Preview"] = work(in, "After")["Preview"]
		in["Action"], in["RequestID"], in["Decision"] = "space_apply", uuid.New(), "explicit"
		return in
	}
	run(fields{"Action": "space_list", "Project": peer}, "", false, "memory", "work")
	join := change("", "wumode")
	commit := work(join, "searchable")["Commit"].(string)
	run(nil, "SpaceRecoveryMarker", true, "memory", "local-charter")
	run(fields{"query": "PeerOnlyPrivate", "include_shared": true}, "hits", true, "memory", "search")
	sample := func(origin, mode, want string, ok bool) {
		t.Helper()
		script := os.Getenv("WUMODE_TEST_MEMORY_RECOVERY")
		if script == "" {
			return
		}
		cmd := exec.CommandContext(ctx, "python", "-B", script, "--origin", origin, "--project", p.String(), "--device", b.Device.String(), "--space", "wumode", "--document", "reference:wumode-collaboration", "--query", "SpaceRecoveryMarker", mode, filepath.Join(dir, "sample.json"))
		cmd.Dir, cmd.Env = dir, env
		out, e := cmd.CombinedOutput()
		if (e == nil) != ok || !bytes.Contains(out, []byte(want)) {
			t.Fatalf("recovery sample: %v %.240s", e, out)
		}
		t.Logf("recovery: %s", out)
	}
	sample(old.URL, "--capture", commit, true)
	run(nil, "remembered", true, "hub", "remember", old.URL)
	next, restart := serve()
	old.Close()
	sample(old.URL, "--compare", "未验证", false)
	run(nil, "verified_preview", true, "hub", "products", old.URL, next.URL)
	run(nil, "applied", true, "hub", "products", old.URL, next.URL, "--confirm")
	run(nil, "unchanged", true, "hub", "products", old.URL, next.URL, "--confirm")
	sample(next.URL, "--compare", commit, true)
	restart()
	sample(next.URL, "--compare", commit, true)
	work(fields{"Action": "receipt", "Receipt": join["RequestID"]}, commit)
	work(join, commit)
	run(nil, "SpaceRecoveryMarker", true, "memory", "local-charter")
	if os.Getenv("WUMODE_TEST_SPACE_BROWSER") == "1" {
		input, e := json.Marshal(fields{"url": next.URL, "project": p, "name": ownerCookie, "value": token})
		must(e)
		browser := exec.CommandContext(ctx, "node", "memory_spaces.browser.mjs")
		browser.Stdin, browser.Stderr = bytes.NewReader(input), os.Stderr
		must(browser.Run())
	}
	work(change("", "other"), "searchable")
	sample(next.URL, "--compare", "样本冲突", false)
	snapshot := workSnapshot(t, run(fields{"query": "SpaceRecoveryMarker", "include_shared": true}, "reference:wumode-collaboration", true, "memory", "search"))
	work(change("wumode", ""), "searchable")
	run(fields{"snapshot": snapshot, "document_id": "reference:wumode-collaboration", "include_shared": true}, "", false, "memory", "document")
	run(nil, "", false, "memory", "local-charter")
	back := change("", "wumode")
	head, err := s.localMemory.Head(ctx)
	must(err)
	must(grants.RevokeDevice(ctx, owner, b.Device))
	sample(next.URL, "--compare", "未验证", false)
	run(back, "", false, "memory", "work")
	run(nil, "", false, "memory", "spaces")
	actual, err := s.localMemory.Head(ctx)
	must(err)
	if head != actual {
		t.Fatal("revoked client changed Git")
	}
	var sources int
	must(s.store.Pool.QueryRow(ctx, "SELECT count(*) FROM memory_sources WHERE workspace_id=$1", s.store.Workspace).Scan(&sources))
	if sources != 1 {
		t.Fatal("relocation duplicated the library")
	}
}

func workSnapshot(t *testing.T, data []byte) string {
	t.Helper()
	var res struct{ Snapshot string }
	if json.Unmarshal(data, &res) != nil || res.Snapshot == "" {
		t.Fatal("missing search snapshot")
	}
	return res.Snapshot
}
