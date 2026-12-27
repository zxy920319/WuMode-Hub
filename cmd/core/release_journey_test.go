package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	f "github.com/zxy920319/WuMode-Hub/internal/core/fulfillment"
)

func TestIsolatedReleasePostgres(t *testing.T) {
	pool := migratedTestPool(t)
	ctx := t.Context()
	q := db.New(pool)
	w, p, owner := uuid.New(), uuid.New(), uuid.New()
	if err := q.CreateWorkspace(ctx, w); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateActor(ctx, db.CreateActorParams{WorkspaceID: w, ID: owner, Role: "owner"}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: "LAB", Name: "Release", DefaultTicketType: "code"}); err != nil {
		t.Fatal(err)
	}
	runJourney(t, pool, w, p, owner)
}

// Real Git, external driver, loopback HTTP and migrated database. Repository
// provider facts and authorization are fixtures, never production approvals.
func runJourney(t *testing.T, pool *pgxpool.Pool, w, p, owner uuid.UUID) string {
	ctx := t.Context()
	q := db.New(pool)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root, repo := t.TempDir(), t.TempDir()
	driver := filepath.Join(root, "fixture.exe")
	build := exec.CommandContext(ctx, "go", "build", "-o", driver, "./testdata/release-driver.go")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	site := filepath.Join(root, "site")
	must(os.Mkdir(site, 0700))
	srv := httptest.NewServer(http.FileServer(http.Dir(site)))
	defer srv.Close()
	write := func(name, value string) { must(os.WriteFile(filepath.Join(root, name), []byte(value), 0600)) }
	write("endpoint", srv.URL)
	git := func(args ...string) string {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-b", "main")
	git("remote", "add", "origin", "https://github.com/local/fixture")
	_, err := pool.Exec(ctx, "INSERT INTO repository_bindings(workspace_id,project_id,binding_id,revision,github_id,full_name,canonical_branch,merge_method) VALUES($1,$2,$3,1,42,'local/fixture','main','merge')", w, p, uuid.New())
	must(err)
	ledger := func() db.DeliveryLedger { v, err := q.DeliveryView(ctx, w, p); must(err); return v }
	cmd := db.Command{WorkspaceID: w, ProjectID: p, ActorID: owner}
	change := func(c f.Change) {
		t.Helper()
		raw, err := json.Marshal(c)
		must(err)
		_, _, err = q.ChangeDelivery(ctx, cmd, ledger().Revision, raw)
		must(err)
	}
	target := f.Target{Kind: "service", Environment: "loopback", Branch: "main", Repository: 42, FullName: "local/fixture"}
	targets := map[string]f.Target{"Hub": target}
	add := func(n int, exempt bool) string {
		if n != 0 {
			git("switch", "main")
		}
		must(os.WriteFile(filepath.Join(repo, "title"), []byte(fmt.Sprintf("Release %d", n)), 0600))
		git("add", "title")
		git("-c", "user.name=Fixture", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "commit", "-m", "fixture")
		sha := git("rev-parse", "HEAD")
		git("update-ref", "refs/remotes/origin/main", sha)
		if n == 0 {
			change(f.Change{Action: "main_commit", Product: "Hub", Version: sha, Targets: targets, Evidence: "direct commit"})
			return sha
		}
		if n == 101 {
			_, err := pool.Exec(ctx, `INSERT INTO project_deliveries(workspace_id,project_id,id,github_id,pr,binding_revision,source_url,status,merged_at,sha,provider_updated,data)
 VALUES($1,$2,$3,42,101,1,'https://github.com/local/fixture/pull/101','merged',clock_timestamp(),$4,clock_timestamp(),'{"Base":"main"}')`, w, p, uuid.New(), sha)
			must(err)
			return sha
		}
		id := uuid.New()
		_, err := pool.Exec(ctx, "INSERT INTO ticket_work(workspace_id,project_id,id,state) VALUES($1,$2,$3,'done')", w, p, id)
		must(err)
		change(f.Change{Action: "plan", Tickets: []string{id.String()}, Reason: "empty plan"})
		must(q.RecordMain(ctx, cmd, id, &db.VerifiedDelivery{Target: "main", Repository: 42, Result: sha, Merges: json.RawMessage(fmt.Sprintf(`[{"pr":%d,"result":"%s"}]`, n, sha))}))
		if exempt {
			change(f.Change{Action: "no_release", Tickets: []string{id.String()}, Reason: "local only", Version: sha})
		}
		return sha
	}
	cfg := runConfig{Checkout: repo, Driver: driver, RunTarget: db.RunTarget{Workspace: w, Project: p, Worker: uuid.New(), Product: "Hub", Environment: "loopback", RepositoryID: 42, Repository: "local/fixture", Branch: "main"}}
	prepare := func(name, decision string) {
		row := ledger().Inventory[0]
		previous := row.Running
		sha := git("rev-parse", "HEAD")
		revision := sha
		if previous != "" {
			revision = previous + ".." + sha
		}
		commits := strings.Fields(git("rev-list", "--first-parent", revision))
		preview := &f.Preview{CI: "fixture", Migration: "none", Downtime: "short", Backup: "copy", Rollback: "restore last", Carry: "explicit fixture inclusion"}
		var ids []string
		for _, m := range row.Main {
			if m.Status == "delivered" {
				continue
			}
			preview.Changes = append(preview.Changes, f.Entry{SHA: m.SHA, Ticket: m.Ticket, PR: m.PR, Status: m.Status})
			if m.Ticket != "" {
				ids = append(ids, m.Ticket)
			}
		}
		change(f.Change{Action: "request", Product: "Hub", Environment: "loopback", Targets: targets, Scope: "full", Version: sha, Previous: previous, Commits: commits, Release: name, Artifacts: []string{"site"}, Tickets: ids, Preview: preview})
		change(f.Change{Action: "decision", Product: "Hub", Environment: "loopback", Scope: "full", Version: sha, Release: name, Stage: decision})
		cfg.Release = name
		cfg.Version = sha
	}
	execute := func() error { return db.RunRelease(ctx, pool, cfg.RunTarget, cfg.step) }
	if os.Getenv("WUMODE_TEST_RELEASE_JOURNEY") == "1" {
		// Exercise the standalone entry point against this test schema only.
		core := filepath.Join(root, "core.exe")
		build := exec.CommandContext(ctx, "go", "build", "-o", core, ".")
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
		urlDB, err := url.Parse(pool.Config().ConnString())
		must(err)
		if urlDB.Scheme != "postgres" && urlDB.Scheme != "postgresql" {
			t.Fatal("use disposable PostgreSQL URL")
		}
		params := urlDB.Query()
		schema := pool.Config().ConnConfig.RuntimeParams["search_path"]
		if !strings.HasPrefix(schema, "core_test_") {
			t.Fatal("test schema required")
		}
		params.Set("search_path", schema)
		urlDB.RawQuery = params.Encode()
		execute = func() error {
			body, err := json.Marshal(cfg)
			must(err)
			command := exec.CommandContext(ctx, core, "release-once")
			command.Stdin = bytes.NewReader(body)
			command.Env = append(os.Environ(), "WUMODE_RELEASE_DATABASE="+urlDB.String())
			return command.Run()
		}
	}
	run := func() error {
		t.Helper()
		err := execute()
		r := ledger().Releases[cfg.Release]
		t.Logf("batch=%s phase=%s version=%.10s", cfg.Release, r.Phase, r.Version)
		return err
	}
	add(0, false)
	add(101, false)
	add(351, false)
	first := add(352, false)
	if v := ledger(); v.ProjectStage != db.Developing || v.Inventory[0].Pending != 4 || len(v.Inventory[0].Attention) > 0 {
		t.Fatal(v.Inventory)
	}
	if row := ledger().Inventory[0].Main[2]; row.Ticket != "" || row.PR != 101 {
		t.Fatal("unlinked PR missing", row)
	}
	prepare("first", "approved")
	must(run())
	if v := ledger(); v.ProjectStage != db.InUse || v.Inventory[0].Running != first || v.Inventory[0].Pending != 0 {
		t.Fatal(v.Inventory)
	}
	add(353, true)
	if row := ledger().Inventory[0]; row.Pending != 0 || len(row.Attention) != 0 || row.Main[0].Status != "exempt" {
		t.Fatal("version exception", row)
	}
	add(354, false)
	prepare("deferred", "paused")
	if v := ledger(); len(v.Inventory[0].Attention) > 0 || v.Inventory[0].Pending == 0 {
		t.Fatal("paused", v.Inventory)
	}
	second := add(355, false)
	if len(ledger().Inventory[0].Attention) == 0 {
		t.Fatal("new work suppressed")
	}
	prepare("second", "approved")
	add(356, false)
	git("switch", "--detach", second)
	write("disconnect", "fault")
	if run() == nil || ledger().Releases["second"].Phase != "unknown" {
		t.Fatal("missing probe")
	}
	must(os.Remove(filepath.Join(root, "disconnect")))
	must(run())
	must(run())
	if v := ledger(); v.Inventory[0].Running != second || v.Inventory[0].Pending != 1 || len(v.Releases["second"].Included) != 3 {
		t.Fatal(v.Inventory)
	}
	git("switch", "main")
	prepare("rollback", "approved")
	write("rollback", "fault")
	if run() == nil || ledger().Releases["rollback"].Phase != "rollback" {
		t.Fatal("rollback missing")
	}
	content, err := os.ReadFile(filepath.Join(site, "live"))
	must(err)
	if !bytes.HasPrefix(content, []byte(second)) {
		t.Fatal("rollback did not restore real bytes")
	}
	for _, archived := range []bool{true, false} {
		_, err := pool.Exec(ctx, "UPDATE projects SET archived=$3 WHERE workspace_id=$1 AND id=$2", w, p, archived)
		must(err)
		v := ledger()
		if (v.ProjectStage == db.Archived) != archived || v.Inventory[0].Running != second || v.Inventory[0].Pending != 1 || archived != (len(v.Inventory[0].Attention) == 0) {
			t.Fatal(v.Inventory)
		}
	}
	return second
}
