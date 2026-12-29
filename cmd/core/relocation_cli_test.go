package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Two temporary endpoints over the same live workspace. The first is shut
// down before the CLI is told about the second. No real profile is loaded.
func testRelocationCLI(t *testing.T, store db.Owners, root string, b db.DeviceBundle, in remote.Request) {
	if runtime.GOOS != "windows" {
		t.Skip("requires DPAPI")
	}
	if !filepath.IsAbs(root) {
		t.Fatal("absolute CLI checkout required")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	must(err)
	serve := func() *httptest.Server {
		server := httptest.NewUnstartedServer(nil)
		h, e := ownerHandler(store, "https://"+server.Listener.Addr().String(), "")
		must(e)
		h.keys = relocationFixture{key: priv}
		server.Config.Handler = h
		server.StartTLS()
		t.Cleanup(server.Close)
		return server
	}
	old, next := serve(), serve()
	dir, exe := isolatedRelocationClient(t, root, old, b)
	project, native := in.Project, in.Native
	run := func(body any, want string, args ...string) []byte {
		t.Helper()
		if args[0] != "projects" {
			args = append([]string{"--project", project.String()}, args...)
		}
		cmd := exec.CommandContext(t.Context(), exe, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "APPDATA="+filepath.Join(dir, "empty-config"), "WUMODE_SESSION_ID="+native)
		data, e := json.Marshal(body)
		must(e)
		cmd.Stdin = bytes.NewReader(data)
		output, e := cmd.Output()
		if e != nil || !json.Valid(output) || !bytes.Contains(output, []byte(want)) || bytes.Contains(output, []byte(b.Hub[project])) {
			t.Fatalf("expected %s on isolated client: %v", want, e)
		}
		return output
	}
	run(nil, "remembered", "hub", "remember", old.URL)
	old.Close()
	run(nil, "verified_preview", "hub", "relocate", old.URL, next.URL)
	run(nil, old.URL, "hub", "location")
	run(nil, "verified_preview", "hub", "products", old.URL, next.URL)
	moved := run(nil, "applied", "hub", "products", old.URL, next.URL, "--confirm")
	for _, name := range []string{"cli", "vault", "memory"} {
		if !bytes.Contains(moved, []byte(`"`+name+`":"applied"`)) {
			t.Fatalf("missing product: %s", name)
		}
	}
	run(nil, "memory:read", "memory", "status")
	run(nil, `"vault":"unchanged"`, "hub", "products", old.URL, next.URL, "--confirm")
	run(nil, "unchanged", "hub", "relocate", old.URL, next.URL, "--confirm")
	run(nil, next.URL, "projects", "--access-read-only")
	run(nil, b.Device.String(), "status")
	read := remote.Request{Ticket: in.Ticket}
	run(read, in.Execution.String(), "context")
	in.Project = read.Project
	in.Native = ""
	in.Workspace = nil
	in.Summary = "relocation confirmed"
	run(in, "in_progress", "report")
	run(read, in.Summary, "context")
	run(in, "in_progress", "report")
	var count int
	must(store.Pool.QueryRow(t.Context(), "SELECT count(*) FROM remote_progress WHERE execution_id=$1", in.Execution).Scan(&count))
	if count != 1 {
		t.Fatalf("expected one report, got %d", count)
	}
}

func isolatedRelocationClient(t *testing.T, root string, old *httptest.Server, b db.DeviceBundle) (string, string) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	exe, helper := filepath.Join(dir, "wumode.exe"), filepath.Join(dir, "fixture.test.exe")
	for _, args := range [][]string{{"build", "-o", exe, "./cmd/wumode"}, {"test", "-c", "-o", helper, "./cmd/wumode"}} {
		cmd := exec.CommandContext(t.Context(), "go", args...)
		cmd.Dir = root
		cmd.Stderr = os.Stderr
		must(cmd.Run())
	}
	data, err := json.Marshal(map[string]any{"Origin": old.URL, "Roots": pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: old.Certificate().Raw}), "Bundle": b})
	must(err)
	setup := exec.CommandContext(t.Context(), helper, "-test.run=^TestMemoryFixtureProfiles$")
	setup.Dir = dir
	setup.Env = append(os.Environ(), "WUMODE_TEST_MEMORY_FIXTURE=1")
	setup.Stdin = bytes.NewReader(data)
	must(setup.Run())
	return dir, exe
}
