package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNotebookRollbackAndRestore(t *testing.T) {
	f := notebookFixture(t)
	f.links()
	a, b := f.twoGroups()
	a.View, b.View = "cards", "date"
	for _, g := range []notebookRequest{a, b} {
		f.run(book("set_view", uuid.Nil, g))
	}
	f.run(book("set_day", f.n, notebookRequest{Day: "2026-03-01"}))
	f.clip(notebookRequest{Kind: "idea", Target: f.i, Revision: 1})
	read := book("notebook_list", uuid.Nil, notebookRequest{})
	before := f.run(read)
	t.Setenv("WUMODE_NOTEBOOK_MODE", "read")
	if !bytes.Equal(before, f.run(read)) {
		t.Fatal("read-only changed data")
	}
	if _, err := f.s.runMemory(t.Context(), book("unlink_record", f.n, notebookRequest{Kind: "project", Target: f.a}), f.owner); err != deniedMemory {
		t.Fatal(err)
	}
	t.Setenv("WUMODE_NOTEBOOK_MODE", "off")
	if _, err := f.s.runMemory(t.Context(), read, f.owner); err != deniedMemory {
		t.Fatal(err)
	}
	f.save(1, false)
	if !bytes.Contains(f.run(memoryCommand{personalRequest: personalRequest{Action: "list"}}), []byte("Private body")) {
		t.Fatal("legacy list")
	}
	t.Setenv("WUMODE_NOTEBOOK_MODE", "write")
	if !bytes.Contains(f.run(read), []byte("2026-03-01")) || bytes.Count(f.run(book("references", f.n, notebookRequest{Kind: "project"})), []byte("true")) != 2 {
		t.Fatal("lost organization")
	}
	if os.Getenv("WUMODE_TEST_NOTEBOOK_DUMP") != "1" {
		return
	}
	ctx := t.Context()
	pool := f.s.store.Pool
	cfg := pool.Config().ConnConfig.Copy()
	schema := cfg.RuntimeParams["search_path"]
	if !strings.HasPrefix(schema, "core_test_") || cfg.Host != "127.0.0.1" {
		t.Fatal("requires local disposable database")
	}
	target := "restore_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err := pool.Exec(ctx, "CREATE DATABASE "+target)
	f.must(err)
	defer func() {
		if _, err := pool.Exec(context.Background(), "DROP DATABASE "+target); err != nil {
			t.Error(err)
		}
	}()
	file := filepath.Join(t.TempDir(), "workspace.dump")
	run := func(name string, args ...string) {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Env = append(os.Environ(), "PGHOST="+cfg.Host, "PGUSER="+cfg.User, "PGPORT="+fmt.Sprint(cfg.Port), "PGPASSWORD="+cfg.Password)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", name, err, out)
		}
	}
	run("pg_dump", "-Fc", "-n", schema, "-f", file, cfg.Database)
	run("pg_restore", "--exit-on-error", "-d", target, file)
	cfg.Database = target
	restored, err := pgx.ConnectConfig(ctx, cfg)
	f.must(err)
	defer restored.Close(ctx)
	for _, table := range []string{"personal_memory_versions", "notebook_links", "notebook_groups", "notebook_members", "notebook_days", "notebook_sources", "memory_actions"} {
		query := "SELECT jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t))::text FROM " + table + " t"
		var left, right string
		f.must(pool.QueryRow(ctx, query).Scan(&left))
		f.must(restored.QueryRow(ctx, query).Scan(&right))
		if left != right {
			t.Fatal(table)
		}
	}
	t.Log("Isolated custom dump restore: all seven tables match, every column and revision")
}

func notebookDevice(t *testing.T, project uuid.UUID, native string, send func(remote.Request, *remote.Response, int)) func() {
	t.Helper()
	n := notebookRequest{Group: uuid.New(), Name: "Device"}
	invoke := func(in memoryCommand, kind string, status int) []byte {
		t.Helper()
		in.Scope = "personal"
		data, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		var reply remote.Response
		var out *remote.Response
		if status == 200 {
			out = &reply
		}
		send(remote.Request{Kind: kind, Project: project, Native: native, Task: data}, out, status)
		return reply.Context
	}
	write := book("make_group", uuid.Nil, n)
	invoke(write, "memory_read", 403)
	missing := write
	missing.Decision = ""
	invoke(missing, "memory_work", 403)
	invoke(write, "memory_work", 200) // drop the first response
	invoke(write, "memory_work", 200)
	if bytes.Count(invoke(book("notebook_list", uuid.Nil, notebookRequest{}), "memory_read", 200), []byte(n.Group.String())) != 1 {
		t.Fatal("lost response replay")
	}
	return func() { invoke(write, "memory_work", 401) }
}
