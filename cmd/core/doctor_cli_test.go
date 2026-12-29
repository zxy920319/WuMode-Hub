package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// No desktop process, UI, checkout or installed profile participates.
func testDoctorCLI(t *testing.T, store db.Owners, root string, b db.DeviceBundle, in remote.Request, second uuid.UUID, revoke func()) {
	if runtime.GOOS != "windows" {
		t.Skip("requires DPAPI")
	}
	if !filepath.IsAbs(root) {
		t.Fatal("absolute Client checkout required")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	server := httptest.NewUnstartedServer(nil)
	handler, e := ownerHandler(store, "https://"+server.Listener.Addr().String(), "")
	must(e)
	handler.keys = testKeys{}
	server.Config.Handler = handler
	server.StartTLS()
	defer server.Close()
	dir := t.TempDir()
	exe, helper := filepath.Join(dir, "client.exe"), filepath.Join(dir, "fixture.test.exe")
	for _, args := range [][]string{{"build", "-o", exe, "./cmd/wumode"}, {"test", "-c", "-o", helper, "./cmd/wumode"}} {
		cmd := exec.CommandContext(t.Context(), "go", args...)
		cmd.Dir = root
		cmd.Stderr = os.Stderr
		must(cmd.Run())
	}
	data, err := json.Marshal(map[string]any{"Origin": server.URL, "Roots": pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), "Bundle": b})
	must(err)
	setup := exec.CommandContext(t.Context(), helper, "-test.run=^TestMemoryFixtureProfiles$")
	setup.Dir = dir
	setup.Env = append(os.Environ(), "WUMODE_TEST_MEMORY_FIXTURE=1")
	setup.Stdin = bytes.NewReader(data)
	must(setup.Run())
	project := in.Project
	cursor := "cursor:" + uuid.NewString()
	invoke := func(session string, p uuid.UUID, body any, action ...string) ([]byte, error) {
		args := []string{"--session", session}
		if p != uuid.Nil {
			args = append(args, "--project", p.String())
		}
		cmd := exec.CommandContext(t.Context(), exe, append(args, action...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "APPDATA="+filepath.Join(dir, "empty-config"))
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		cmd.Stdin = bytes.NewReader(raw)
		return cmd.Output()
	}
	check := func(session string, p uuid.UUID, want int, reason string) {
		t.Helper()
		out, err := invoke(session, p, nil, "doctor", "--json")
		must(err)
		var got struct {
			Projects []struct {
				ID      uuid.UUID `json:"project_id"`
				Current bool
				Scopes  []string `json:"project_scopes"`
			}
			Checks []deviceCheck
		}
		must(json.Unmarshal(out, &got))
		if len(got.Projects) != want || !bytes.Contains(out, []byte(reason)) || bytes.Contains(out, []byte(b.Hub[project])) || bytes.Contains(out, []byte(session)) {
			t.Fatalf("invalid diagnosis, expected %s, got %d projects", reason, len(got.Projects))
		}
		for _, route := range got.Projects {
			if (p != uuid.Nil && (route.ID != p || !route.Current)) || len(route.Scopes) == 0 {
				t.Fatal("wrong project or permissions")
			}
		}
		var hook bool
		for _, c := range got.Checks {
			if c.Observed <= 0 || c.Revision < 1 || c.Operation == "" {
				t.Fatal("incomplete WI-119 fields")
			}
			if c.Code == "HOOK_WORKING" && c.Operation == "hook" && c.State == "unknown" {
				hook = true
			}
		}
		if !hook {
			t.Fatal("unobserved hook presented as working")
		}
	}
	check(cursor, uuid.Nil, 2, "authorized")
	check(cursor, second, 1, "authorized")
	check(cursor, uuid.New(), 0, "unconfigured")
	check(in.Native, project, 1, "authorized")
	type result struct {
		data []byte
		err  error
		id   uuid.UUID
	}
	results := make(chan result, 2)
	for _, id := range []uuid.UUID{project, second} {
		session := cursor
		if id == project {
			session = in.Native
		}
		go func() { data, err := invoke(session, id, nil, "doctor", "--json"); results <- result{data, err, id} }()
	}
	for range 2 {
		r := <-results
		must(r.err)
		var payload struct {
			Projects []struct {
				ID uuid.UUID `json:"project_id"`
			}
		}
		must(json.Unmarshal(r.data, &payload))
		if len(payload.Projects) != 1 || payload.Projects[0].ID != r.id {
			t.Fatal("concurrent selection leaked")
		}
	}
	original := in.Native
	in.Project = uuid.Nil
	in.Native = ""
	in.Workspace = nil
	in.Summary = "explicit project report"
	if _, err := invoke(original, second, in, "report"); err == nil {
		t.Fatal("cross-project write")
	}
	_, err = invoke(original, project, in, "report")
	must(err)
	ctx, err := invoke(original, project, remote.Request{Ticket: in.Ticket}, "context")
	must(err)
	if !bytes.Contains(ctx, []byte(in.Summary)) || !bytes.Contains(ctx, []byte(project.String())) {
		t.Fatal("wrong project readback")
	}
	out, err := invoke(cursor, uuid.Nil, nil, "projects", "--access")
	must(err)
	for _, p := range []uuid.UUID{project, second} {
		if !bytes.Contains(out, []byte(p.String())) {
			t.Fatal("lost access")
		}
	}
	revoke()
	check(cursor, second, 0, "credential_inactive")
	server.Close()
	check(original, project, 0, "offline")
}
