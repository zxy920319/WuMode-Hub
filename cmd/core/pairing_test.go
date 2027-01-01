package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/migrations"
)

// Build the CLI test binary with go test -c ./cmd/wumode. The disposable
// owner password and test certificate only travel over the test pipe.
func TestDeckBrowserPairing(t *testing.T) {
	exe, dsn := os.Getenv("PAIR_TEST_BINARY"), os.Getenv("WUMODE_TEST_POSTGRES")
	if exe == "" || dsn == "" {
		t.Skip("requires CLI test binary and disposable PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	must(err)
	schema := "pair_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	must(err)
	defer pool.Close()
	_, err = pool.Exec(ctx, "CREATE SCHEMA "+schema)
	must(err)
	defer func() { _, err := pool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); must(err) }()
	sql := stdlib.OpenDBFromPool(pool)
	defer sql.Close()
	provider, err := migrations.Provider(sql)
	must(err)
	_, err = provider.Up(ctx)
	must(err)
	store := db.Owners{Pool: pool, Workspace: uuid.New()}
	password := uuid.NewString()
	must(store.Bootstrap(ctx, password))
	project := uuid.New()
	_, err = db.New(pool).CreateProject(ctx, db.CreateProjectParams{WorkspaceID: store.Workspace, ID: project, ProjectKey: "PAIR", Name: "Pairing", DefaultTicketType: "general"})
	must(err)
	server := httptest.NewUnstartedServer(nil)
	origin := "https://" + server.Listener.Addr().String()
	handler, err := ownerHandler(store, origin, "")
	must(err)
	handler.keys = testKeys{}
	server.Config.Handler = handler
	server.StartTLS()
	defer server.Close()
	data, err := json.Marshal(map[string]any{"Origin": origin, "Cert": server.Certificate().Raw, "Password": password, "Project": project})
	must(err)
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestDeckBrowserExchange$", "-test.v")
	cmd.Env = append(os.Environ(), "PAIR_TEST_PIPE=1")
	cmd.Stdin = bytes.NewReader(data)
	// A Go test binary also exits successfully for an empty selection or a skip.
	// Keep child diagnostics private: the browser handles temporary credentials.
	out, err := cmd.Output()
	must(err)
	if !exchangePassed.Match(out) {
		t.Fatal("PAIR_TEST_BINARY did not pass TestDeckBrowserExchange; build the Windows Client test binary")
	}
	t.Log("TestDeckBrowserExchange passed in the Client test process")
}

var exchangePassed = regexp.MustCompile(`(?m)^--- PASS: TestDeckBrowserExchange \([0-9]+\.[0-9]+s\)\r?$`)

func TestPairingExchangeVerdict(t *testing.T) {
	for _, tc := range []struct {
		name, output string
		want         bool
	}{
		{"empty selection", "testing: warning: no tests to run\nPASS\n", false},
		{"skipped", "--- SKIP: TestDeckBrowserExchange (0.00s)\nPASS\n", false},
		{"failed", "--- FAIL: TestDeckBrowserExchange (0.10s)\nFAIL\n", false},
		{"different test", "--- PASS: TestDeckBrowserExchangeOther (0.02s)\nPASS\n", false},
		{"subtest only", "    --- PASS: TestDeckBrowserExchange/login (0.01s)\n", false},
		{"passed", "=== RUN   TestDeckBrowserExchange\n--- PASS: TestDeckBrowserExchange (1.63s)\nPASS\n", true},
		{"windows", "--- PASS: TestDeckBrowserExchange (0.01s)\r\nPASS\r\n", true},
	} {
		if got := exchangePassed.MatchString(tc.output); got != tc.want {
			t.Errorf("%s: got %t, want %t", tc.name, got, tc.want)
		}
	}
}
