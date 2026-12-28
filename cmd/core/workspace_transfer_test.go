package main

import (
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/compat"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Opt in only on a dedicated disposable PostgreSQL container. Never touch
// installations, external files, credentials or application services.
func testWorkspaceDrill(t *testing.T, schema string) {
	testRestoreTables(t, schema, []string{"projects", "ticket_numbers", "ticket_counters", "document_revisions", "execution_results", "owner_stops", "project_records", "run_events", "context_snapshots", "retrospectives", "personal_memory_versions", "memory_actions"})
}
func testRestoreTables(t *testing.T, schema string, tables []string) {
	container := compat.Getenv("WUMODE_TEST_DRILL_CONTAINER")
	if container == "" {
		return
	}
	script, err := os.ReadFile("../../deploy/pi/workspace-transfer.sh")
	if err != nil {
		t.Fatal(err)
	}
	run := func(input string, ok bool, args ...string) string {
		cmd := exec.CommandContext(t.Context(), "docker", append([]string{"exec", "-i", "-u", "postgres", "-e", "PGDATABASE=postgres", container}, args...)...)
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.CombinedOutput()
		if (err == nil) != ok {
			t.Fatalf("drill %v %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")
	file := "/tmp/" + suffix + ".dump"
	target := "wumode_review_" + suffix
	hash := run(string(script), true, "sh", "-s", "--", "export", file, schema)
	preview := run(string(script), true, "sh", "-s", "--", "preview", file)
	if len(hash) != 64 || !strings.HasSuffix(preview, hash) || !strings.Contains(preview, "project_records") {
		t.Fatal("invalid preview", preview)
	}
	run(string(script), false, "sh", "-s", "--", "import", file, "wrong", target)
	run(string(script), true, "sh", "-s", "--", "import", file, hash, target)
	run(string(script), false, "sh", "-s", "--", "import", file, hash, target)
	for _, table := range tables {
		query := "SELECT count(*),md5(string_agg(to_jsonb(t)::text,'' ORDER BY to_jsonb(t)::text)) FROM " + schema + "." + table + " t"
		fingerprint := func(database string) string { return run("", true, "psql", "-XAt", "-d", database, "-c", query) }
		before := fingerprint("postgres")
		if strings.HasPrefix(before, "0|") || before != fingerprint(target) {
			t.Fatal("restored history differs", table)
		}
	}
	t.Log("verified isolated restore, preview hash, no overwrite and historical data including attachment bytes")
}
