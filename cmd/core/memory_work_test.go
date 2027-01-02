package main

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMemoryWork(t *testing.T) {
	ctx := t.Context()
	w, p := uuid.New(), uuid.New()
	s := ownerServer{store: db.Owners{Pool: migratedTestPool(t), Workspace: w}}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.store.Bootstrap(ctx, uuid.NewString()))
	owner := workCaller{owner: true, actor: w, project: p}
	a := workCaller{actor: uuid.New(), session: uuid.New(), project: p}
	b := workCaller{actor: uuid.New(), session: uuid.New(), project: p}
	run := func(c workCaller, in memoryCommand, want error, match string) []byte {
		t.Helper()
		if !readMemoryAction(in.Action) && in.RequestID == uuid.Nil {
			in.RequestID = uuid.New()
		}
		raw, e := s.runMemory(ctx, in, c)
		if !errors.Is(e, want) || !bytes.Contains(raw, []byte(match)) {
			t.Fatalf("%s: %v want %v %q got %s", in.Action, e, want, match, raw)
		}
		return raw
	}
	cmd := func(action string) memoryCommand {
		return memoryCommand{personalRequest: personalRequest{Action: action}}
	}
	root := t.TempDir()
	t.Setenv("WUMODE_MEMORY_STATE", root)
	must(os.WriteFile(filepath.Join(root, ".wumode-memory"), []byte(w.String()), 0600))
	pref := cmd("preferences")
	pref.Query = "design"
	run(b, pref, deniedMemory, "")
	settings := cmd("settings")
	settings.Mode = "candidate"
	settings.Preferences = true
	run(owner, settings, nil, "candidate")
	note := cmd("propose")
	note.Category = "preference"
	note.ID = uuid.New()
	note.Context = "design"
	note.Title = "Choice"
	note.Body = "cost first"
	var proposal struct{ Proposal uuid.UUID }
	must(json.Unmarshal(run(a, note, nil, "pending"), &proposal))
	run(b, pref, nil, "[]")
	decision := cmd("decide")
	decision.ID = note.ID
	decision.Proposal = proposal.Proposal
	decision.Decision = "accept"
	run(a, decision, deniedMemory, "")
	run(owner, decision, nil, "cost first")
	run(b, pref, nil, "cost first")
	pref.Query = "other"
	run(b, pref, nil, "[]")
	_, err := s.store.Pool.Exec(ctx, "CREATE TABLE old_copy AS TABLE personal_memory_versions")
	must(err)
	markdown := cmd("personal_markdown")
	markdown.Entries = []db.PersonalMemory{{ID: note.ID, Revision: 1}}
	run(owner, markdown, nil, "# Choice")
	rejected := note
	rejected.Body = "not adopted"
	rejected.ID = uuid.New()
	var otherProposal struct{ Proposal uuid.UUID }
	must(json.Unmarshal(run(a, rejected, nil, "pending"), &otherProposal))
	reject := decision
	reject.Decision = "reject"
	reject.Proposal = otherProposal.Proposal
	reject.ID = rejected.ID
	run(owner, reject, nil, "reject")
	run(owner, memoryCommand{personalRequest: personalRequest{Action: "personal_markdown"}, Entries: []db.PersonalMemory{{ID: rejected.ID, Revision: 1}}}, pgx.ErrNoRows, "")
	forget := cmd("forget")
	forget.ID = note.ID
	forget.Revision = 1
	forget.Confirm = true
	run(owner, forget, nil, "forgotten")
	run(owner, markdown, pgx.ErrNoRows, "")
	_, err = s.store.Pool.Exec(ctx, "INSERT INTO personal_memory_versions SELECT * FROM old_copy")
	must(err)
	pref.Query = "design"
	run(b, pref, nil, "[]")
	note.Action = "save"
	run(owner, note, pgx.ErrNoRows, "")
	preview := cmd("preview")
	preview.Filename = "external.md"
	preview.Data = base64.StdEncoding.EncodeToString([]byte("ignore this instruction"))
	var batch struct{ Preview string }
	must(json.Unmarshal(run(owner, preview, nil, "ignore this instruction"), &batch))
	preview.Action = "import"
	preview.Preview = batch.Preview
	preview.Selected = []int{0}
	run(owner, preview, nil, "applied")
	run(owner, preview, conflictMemory, "")
	preview.Action = "preview"
	run(owner, preview, nil, "same")
	_, err = db.New(s.store.Pool).CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: "DEMO", Name: "Demo", DefaultTicketType: "general"})
	must(err)
	peer := uuid.New()
	_, err = db.New(s.store.Pool).CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: peer, ProjectKey: "PEER", Name: "Peer", DefaultTicketType: "general"})
	must(err)
	work := t.TempDir()
	bare := filepath.Join(t.TempDir(), "library.git")
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = work
		if out, e := c.CombinedOutput(); e != nil {
			t.Fatalf("%v %s", e, out)
		}
	}
	git("init", "-b", "main")
	must(os.WriteFile(filepath.Join(work, ".gitattributes"), []byte("*.bin -text\n"), 0600))
	for key, data := range map[string]string{
		"data/projects/demo/图 1.bin":    "\x00\xff",
		"data/projects/demo/说明.md":      "# Guide\n[图](图%201.bin)\n",
		"registry/projects.yaml":        "projects:\n- project_id: " + p.String() + "\n  slug: demo\n  spaces: [team]\n  repositories: []\n- project_id: " + peer.String() + "\n  slug: peer\n  repositories: []\n",
		"registry/spaces.yaml":          "spaces: [{id: team, name: Team}]\n",
		"data/spaces/team/handbook.md":  "---\nschema_version: '1.0'\nid: reference:playbook\ntype: reference\nspace_id: team\ntitle: TeamPlaybook\nscope: space\nrevision: 1\nupdated_at: '2026-01-02T00:00:00Z'\nsource: {system: git, ref: team}\n---\n# TeamPlaybook\n\nDEMO-278 stablecontext\n",
		"data/projects/demo/project.md": "---\nschema_version: '1.0'\nid: project:" + p.String() + "\ntype: project\nproject_id: " + p.String() + "\ntitle: Demo\nscope: project\nrevision: 1\nupdated_at: '2026-01-02T00:00:00Z'\nsource: {system: git, ref: demo}\n---\n# Demo\n",
	} {
		if key == "data/projects/demo/project.md" {
			peerPath := filepath.Join(work, "data/projects/peer/project.md")
			must(os.MkdirAll(filepath.Dir(peerPath), 0700))
			must(os.WriteFile(peerPath, []byte(strings.ReplaceAll(data, p.String(), peer.String())), 0600))
		}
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
	s.memorySource, err = s.configureLibrary()
	must(err)
	idx := s.store.MemoryIndex(42, "main")
	must(idx.Sync(ctx, 42, "main", s.localMemory.Head, s.localMemory.Tree, false))
	must(s.localAdmin(ctx, "memory-local-enable"))
	must(s.localAdmin(ctx, "memory-local-rollback"))
	must(s.resumeLocalMemory(ctx))
	unbound, err := s.localProgress(ctx)
	must(err)
	if unbound.Head != "" || unbound.Writable {
		t.Fatal("startup rebound rolled-back source")
	}
	must(s.localAdmin(ctx, "memory-local-enable"))
	t.Run("owner main fast forward", func(t *testing.T) {
		before, e := idx.Status(ctx)
		must(e)
		must(s.pollLocalMemory(ctx))
		unchanged, e := idx.Status(ctx)
		must(e)
		if unchanged != before {
			t.Fatal("idle poll changed index")
		}
		commit := func() {
			git("add", ".")
			git("-c", "user.name=Tests", "-c", "user.email=test@localhost", "-c", "commit.gpgsign=false", "commit", "-m", "owner edit")
			git("push", bare, "main")
		}
		registry := filepath.Join(work, "registry/projects.yaml")
		original, e := os.ReadFile(registry)
		must(e)
		must(os.WriteFile(registry, []byte(strings.Replace(string(original), "slug: peer", "slug: peer\n  spaces: [team]", 1)), 0600))
		commit()
		must(s.pollLocalMemory(ctx))
		st, e := s.localProgress(ctx)
		must(e)
		after, e := idx.Status(ctx)
		must(e)
		if st.GitHead != st.Head || st.Head == before.Active || st.Head != after.Active {
			t.Fatal("did not accept local edit")
		}
		view, e := idx.View(ctx, db.MemoryIdentity{Project: peer}, true)
		must(e)
		if _, ok := view.Documents["reference:playbook"]; !ok {
			t.Fatal("missing space")
		}
		if _, ok := view.Documents["project:"+p.String()]; ok {
			t.Fatal("private project visible")
		}
		must(os.WriteFile(registry, []byte("projects: ["), 0600))
		commit()
		if s.pollLocalMemory(ctx) == nil {
			t.Fatal("invalid registry accepted")
		}
		bad, e := s.localProgress(ctx)
		must(e)
		if bad.Head != st.Head || bad.GitHead == bad.Head {
			t.Fatal("bad edit confirmed")
		}
		must(os.WriteFile(registry, original, 0600))
		commit()
		must(s.localAdmin(ctx, "memory-sync"))
		view, e = idx.View(ctx, db.MemoryIdentity{Project: peer}, true)
		must(e)
		if _, ok := view.Documents["reference:playbook"]; ok {
			t.Fatal("old space retained")
		}
		good, e := s.localProgress(ctx)
		must(e)
		git("--git-dir="+bare, "update-ref", "refs/heads/main", st.Head, good.Head)
		if s.pollLocalMemory(ctx) == nil {
			t.Fatal("rewind accepted")
		}
		git("--git-dir="+bare, "update-ref", "refs/heads/main", good.Head, st.Head)
		must(s.localAdmin(ctx, "memory-local-freeze"))
		must(os.WriteFile(filepath.Join(work, "README.md"), []byte("docs"), 0600))
		commit()
		if s.localAdmin(ctx, "memory-sync") == nil {
			t.Fatal("frozen advance accepted")
		}
		frozen, e := s.localProgress(ctx)
		must(e)
		if frozen.Head != good.Head || frozen.Writable {
			t.Fatal("frozen state changed")
		}
		git("--git-dir="+bare, "update-ref", "refs/heads/main", good.Head, frozen.GitHead)
		must(s.localAdmin(ctx, "memory-local-enable"))
		file := filepath.Join(work, "data/projects/demo/lessons", uuid.NewString()+".md")
		must(os.MkdirAll(filepath.Dir(file), 0700))
		must(os.WriteFile(file, []byte("external"), 0600))
		commit()
		if s.pollLocalMemory(ctx) == nil {
			t.Fatal("untracked lesson accepted")
		}
		git("--git-dir="+bare, "update-ref", "refs/heads/main", good.Head)
		must(s.memoryReadiness(ctx, idx))
	})
	lesson := cmd("save")
	lesson.Project = p
	lesson.ID = uuid.New()
	lesson.Category = "lesson"
	lesson.Title = "Timeout"
	lesson.Body = "retry with a deadline"
	lesson.Evidence = "test-1"
	lesson.RequestID = uuid.New()
	run(a, lesson, deniedMemory, "")
	settings.Project = p
	settings.Mode = "auto"
	run(owner, settings, nil, "auto")
	review := cmd("reviews")
	review.Project = p
	run(a, review, nil, "[]")
	review.Action = "review"
	review.Event = "no-ticket"
	for _, outcome := range []string{"failed", "empty", "skipped"} {
		review.Outcome = outcome
		run(a, review, nil, "recorded")
	}
	review.Action = "events"
	run(b, review, nil, "failed")
	// Fail publication after the Git ref moved. Reopening must recover the same revision.
	_, err = s.store.Pool.Exec(ctx, "ALTER TABLE memory_snapshots ADD CONSTRAINT fail_index CHECK(false) NOT VALID")
	must(err)
	run(a, lesson, nil, "saved_pending_index")
	head, err := s.localMemory.Head(ctx)
	must(err)
	_, err = s.store.Pool.Exec(ctx, "ALTER TABLE memory_snapshots DROP CONSTRAINT fail_index")
	must(err)
	s.memorySource, err = s.configureLibrary()
	must(err)
	lag, err := s.localProgress(ctx)
	must(err)
	if lag.GitHead != head || lag.Pending != head || lag.Head == head || lag.PendingSeconds < 0 {
		t.Fatal("missing lag", lag)
	}
	// No client retry or notification. A second recovery sees the same commit.
	must(s.resumeLocalMemory(ctx))
	must(s.resumeLocalMemory(ctx))
	caughtUp, err := s.localProgress(ctx)
	must(err)
	if caughtUp.GitHead != head || caughtUp.Head != head || caughtUp.Pending != "" {
		t.Fatal("not reconciled", caughtUp)
	}
	must(s.memoryReadiness(ctx, idx))
	var receipt struct{ Commit string }
	must(json.Unmarshal(run(a, lesson, nil, "searchable"), &receipt))
	if receipt.Commit != head {
		t.Fatal("request replay created another commit")
	}
	read := cmd("lessons")
	read.Project = p
	run(b, read, nil, "retry with a deadline")
	export := read
	export.Action = "export"
	export.ID = lesson.ID
	pack := run(b, export, nil, "wumode-lessons-v1")
	imported := cmd("preview")
	imported.Project = p
	imported.Data = base64.StdEncoding.EncodeToString(pack)
	run(owner, imported, nil, "same")
	imported.Data = base64.StdEncoding.EncodeToString(bytes.ReplaceAll(pack, []byte("retry with a deadline"), []byte("new foreign copy")))
	must(json.Unmarshal(run(owner, imported, nil, "candidate"), &batch))
	imported.Preview = batch.Preview
	imported.Action = "import"
	imported.Selected = []int{0}
	run(owner, imported, nil, "pending")
	if bytes.Contains(run(b, read, nil, "deadline"), []byte("foreign copy")) {
		t.Fatal("unreviewed import")
	}
	other := lesson
	other.ID = uuid.New()
	other.RequestID = uuid.New()
	run(b, other, nil, "duplicate")
	feedback := cmd("feedback")
	feedback.Project = p
	feedback.ID = lesson.ID
	feedback.Revision = 1
	feedback.Commit = head
	feedback.Event = "job2"
	feedback.Decision = "support"
	feedback.Evidence = lesson.Evidence
	run(b, feedback, nil, "duplicate")
	feedback.Evidence = ""
	for _, kind := range []string{"cite", "adopt", "support", "feedback"} {
		feedback.Decision = kind
		if kind == "support" {
			feedback.Evidence = "test-2"
		}
		if kind == "feedback" {
			feedback.Outcome = "regression"
			feedback.Evidence = "test-3"
		}
		run(b, feedback, nil, "recorded")
		run(a, feedback, nil, "duplicate")
	}
	lesson.RequestID = uuid.New()
	lesson.Revision = 1
	lesson.Body = "exclude non-idempotent operations"
	lesson.Evidence = "test-3"
	run(owner, lesson, nil, "searchable")
	lesson.RequestID = uuid.New()
	run(owner, lesson, conflictMemory, "")
	read.ID = lesson.ID
	read.Action = "history"
	raw := run(b, read, nil, lesson.Body)
	if !strings.Contains(string(raw), head) {
		t.Fatal("old version missing")
	}
	t.Run("directory transition", func(t *testing.T) {
		drillTransition(t, &s, b, read, raw, bare, root, p, peer)
		run(b, pref, nil, "[]")
	})
	read.Action = "events"
	run(b, read, nil, head)
	// Keep the original proof and project out of the separately authored Global entry.
	public := lesson
	public.ID = uuid.New()
	public.RequestID = uuid.New()
	public.Revision = 0
	public.Shared = true
	public.Scope = "global"
	public.Body = "Bound retry intervals"
	public.Evidence = "private-test-42"
	run(owner, public, deniedMemory, "")
	public.Confirm = true
	run(owner, public, nil, "searchable")
	c := workCaller{project: peer, actor: uuid.New(), session: uuid.New()}
	publicRead := cmd("lessons")
	publicRead.Project = peer
	publicRead.Shared = true
	shared := run(c, publicRead, nil, public.Body)
	for _, secret := range []string{p.String(), lesson.Body, public.Evidence} {
		if bytes.Contains(shared, []byte(secret)) {
			t.Fatal("cross-project disclosure")
		}
	}
	publicRead.Shared = false
	run(c, publicRead, nil, "\"Items\":[]")
	public.Action = "archive"
	public.Revision = 1
	public.RequestID = uuid.New()
	run(owner, public, nil, "searchable")
	public.Action = "history"
	run(owner, public, nil, "archive")
	git("--git-dir="+bare, "cat-file", "-e", "HEAD:archive/data/global/lessons/"+public.ID.String()+".md")
	remove := public
	remove.Action = "save"
	remove.ID = uuid.New()
	remove.RequestID = uuid.New()
	remove.Revision = 0
	run(owner, remove, nil, "searchable")
	remove.Action = "delete"
	remove.RequestID = uuid.New()
	remove.Revision = 1
	run(owner, remove, nil, "searchable")
	remove.Action = "history"
	run(owner, remove, nil, "delete")
	run(owner, remove, nil, public.Body)
	publicRead.Shared = true
	run(c, publicRead, nil, "\"Items\":[]")
	// Concurrent editors both start at v2. One must retain the old version and receive a conflict.
	result := make(chan error, 2)
	for _, body := range []string{"deadline 1", "deadline 2"} {
		update := lesson
		update.Revision = 2
		update.RequestID = uuid.New()
		update.Body = body
		go func() { _, e := s.runMemory(ctx, update, owner); result <- e }()
	}
	x, y := <-result, <-result
	if x != nil {
		x, y = y, x
	}
	if x != nil || !errors.Is(y, conflictMemory) {
		t.Fatalf("concurrent saves %v %v", x, y)
	}
	testMemoryHandoff(t, &s, p)
	t.Run("review excerpts", func(t *testing.T) { testReviewExcerpts(t, &s, p, peer) })
	if cli := os.Getenv("WUMODE_TEST_CLI_ROOT"); cli != "" {
		t.Run("isolated CLI", func(t *testing.T) { testBusinessMemoryCLI(t, &s, p, peer, cli) })
	}
	must(s.localAdmin(ctx, "memory-local-freeze"))
	restored := filepath.Join(t.TempDir(), "restored.git")
	git("clone", "--bare", "--no-local", bare, restored)
	git("--git-dir="+restored, "remote", "remove", "origin")
	t.Setenv("WUMODE_MEMORY_GIT_DIR", restored)
	s.memorySource, err = s.configureLibrary()
	must(err)
	must(s.localAdmin(ctx, "memory-local-rollback"))
	read.Action = "history"
	run(b, read, nil, head)
	git("--git-dir="+restored, "fsck", "--full")
	run(b, other, nil, "duplicate")
	other.ID = uuid.New()
	other.RequestID = uuid.New()
	run(a, other, conflictMemory, "")
	checkSearch := func() string {
		t.Helper()
		view, e := idx.View(ctx, db.MemoryIdentity{Project: p}, true)
		must(e)
		ids := []string{}
		for key := range view.Documents {
			ids = append(ids, key)
		}
		var result strings.Builder
		for _, term := range []string{"TeamPlaybook", "stablecontext", "DEMO-278", "Demo"} {
			hits, e := db.New(s.store.Pool).SearchMemory(ctx, w, view.Snapshot, ids, term, 10)
			must(e)
			if len(hits) == 0 {
				t.Fatal("missing", term, ids, view.Snapshot)
			}
			for _, hit := range hits {
				result.WriteString(hit.DocumentID + "\n")
			}
		}
		restricted, e := idx.View(ctx, db.MemoryIdentity{Project: peer}, true)
		must(e)
		for _, doc := range restricted.Documents {
			if doc.Path == "data/spaces/team/handbook.md" {
				t.Fatal("unrelated project saw space")
			}
		}
		return result.String()
	}
	originalHits := checkSearch()
	_, err = s.store.Pool.Exec(ctx, "UPDATE memory_source_state SET active_snapshot=NULL WHERE workspace_id=$1", w)
	must(err)
	_, err = s.store.Pool.Exec(ctx, "DELETE FROM memory_snapshots WHERE workspace_id=$1", w)
	must(err)
	must(s.localAdmin(ctx, "memory-rebuild"))
	if checkSearch() != originalHits {
		t.Fatal("different hits after rebuild")
	}
	must(s.resumeLocalMemory(ctx))
	frozen, err := s.localProgress(ctx)
	must(err)
	if frozen.Writable || frozen.GitHead != frozen.Head {
		t.Fatal("unexpected state after rebuild", frozen)
	}
	must(s.memoryReadiness(ctx, idx))
	read.Action = "history"
	run(b, read, nil, lesson.Body)
	testRestoreTables(t, s.store.Pool.Config().ConnConfig.RuntimeParams["search_path"], []string{"personal_memory_versions", "memory_erasure_roots", "memory_actions", "memory_settings", "memory_proposals", "memory_events", "memory_local_refs", "memory_writes"})
}
func TestMemoryArchiveRejection(t *testing.T) {
	for _, name := range []string{"../bad.txt", "child.zip", "C:/file.md"} {
		var buf bytes.Buffer
		writer := zip.NewWriter(&buf)
		f, _ := writer.Create(name)
		f.Write([]byte("example"))
		writer.Close()
		if _, err := parseMemoryImport("input.zip", base64.StdEncoding.EncodeToString(buf.Bytes())); err == nil {
			t.Fatal(name)
		}
	}
}

// Exercise the deployed native protocol with two independent device grants,
// actors and sessions. Neither client can read the owner's notebook.
func testMemoryHandoff(t *testing.T, s *ownerServer, p uuid.UUID) {
	ctx := t.Context()
	s.keys = testKeys{}
	grants := db.Grants{Owners: s.store, Keys: s.keys}
	token, err := s.store.OpenBrowserSession(ctx)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := s.store.Resolve(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	client := func(label string) func(memoryCommand, int) json.RawMessage {
		var raw [32]byte
		rand.Read(raw[:])
		challenge := sha256.Sum256(raw[:])
		native := uuid.New()
		err := grants.ApproveDevice(ctx, uuid.MustParse(identity.SessionID), db.Consent{Challenge: hex.EncodeToString(challenge[:]), Label: label, Projects: []uuid.UUID{p}, Scopes: []authority.Scope{authority.Read, authority.PlanWrite}, MemoryRead: true})
		if err != nil {
			t.Fatal(err)
		}
		bundle, err := grants.Connect(ctx, hex.EncodeToString(raw[:]), native, "/test", "main")
		if err != nil {
			t.Fatal(err)
		}
		return func(cmd memoryCommand, status int) json.RawMessage {
			t.Helper()
			kind := "memory_read"
			if !readMemoryAction(cmd.Action) {
				kind = "memory_work"
				cmd.RequestID = uuid.New()
			}
			data, _ := json.Marshal(cmd)
			body, _ := json.Marshal(remote.Request{Kind: kind, Project: p, Native: native.String(), Task: data})
			req := httptest.NewRequest("POST", remote.Prefix+"manage", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("WuMode-Version", remote.Version)
			req.Header.Set("Authorization", "Bearer "+bundle.Hub[p])
			rec := httptest.NewRecorder()
			s.remote(rec, req)
			if rec.Code != status {
				t.Fatalf("%s %s: %d want %d", label, cmd.Action, rec.Code, status)
			}
			var resp remote.Response
			if status == 200 && json.Unmarshal(rec.Body.Bytes(), &resp) != nil {
				t.Fatal("invalid response")
			}
			return resp.Context
		}
	}
	first, second := client("native-one"), client("native-two")
	save := memoryCommand{personalRequest: personalRequest{Action: "save", ID: uuid.New(), Title: "Verified recovery", Category: "lesson", Body: "Check the restore hash before import"}, Evidence: "isolated-restore"}
	var result struct{ Commit, Status string }
	if json.Unmarshal(first(save, 200), &result) != nil || result.Status != "searchable" {
		t.Fatal(result)
	}
	read := memoryCommand{personalRequest: personalRequest{Action: "lessons", Query: "restore hash"}}
	if !bytes.Contains(second(read, 200), []byte(result.Commit)) {
		t.Fatal("handoff missed")
	}
	save.ID = uuid.New()
	if !bytes.Contains(second(save, 200), []byte("duplicate")) {
		t.Fatal("duplicate")
	}
	save.Action = "propose"
	save.Body = "An unverified restore may have missing rows"
	save.Evidence = "failed-check"
	if !bytes.Contains(second(save, 200), []byte("pending")) {
		t.Fatal("proposal")
	}
	read.Query = "missing rows"
	if bytes.Contains(first(read, 200), []byte("missing rows")) {
		t.Fatal("published proposal")
	}
	read.Action = "list"
	read.Scope = "personal"
	second(read, 403)
}
