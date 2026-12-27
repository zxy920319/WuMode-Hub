package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

func runWorkspaceSetupBrowser(t *testing.T) {
	runEmptyWorkspace(t, "workspace_setup.browser.mjs")
}

func TestFirstGoalBrowser(t *testing.T) {
	if os.Getenv("WUMODE_TEST_FIRST_GOAL") != "1" {
		t.Skip("requires disposable PostgreSQL, built web and browser")
	}
	for _, mode := range []string{"desktop", "touch"} {
		t.Run(mode, func(t *testing.T) { runEmptyWorkspace(t, "first_goal.browser.mjs", mode) })
	}
}

func runEmptyWorkspace(t *testing.T, script string, args ...string) {
	store := db.Owners{Pool: migratedTestPool(t), Workspace: uuid.New()}
	password := uuid.NewString()
	if err := store.Bootstrap(t.Context(), password); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	origin := "https://" + server.Listener.Addr().String()
	handler, err := ownerHandler(store, origin, "")
	if err != nil {
		t.Fatal(err)
	}
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	handler.keys = relocationFixture{key: key}
	if err := handler.installApp("../../apps/web/calendar-dist", ""); err != nil || handler.app == nil {
		t.Fatal("build Web assets before testing", err)
	}
	server.Config.Handler = handler
	server.StartTLS()
	defer server.Close()
	spki := sha256.Sum256(server.Certificate().RawSubjectPublicKeyInfo)
	cmd := exec.CommandContext(t.Context(), "node", append([]string{script}, args...)...)
	cmd.Stdin = strings.NewReader(password)
	cmd.Env = []string{"OWNER_TEST_ORIGIN=" + origin, "OWNER_TEST_SPKI=" + base64.StdEncoding.EncodeToString(spki[:])}
	for _, name := range []string{"PATH", "SystemRoot", "HOME", "USERPROFILE", "LOCALAPPDATA", "ProgramFiles", "ProgramFiles(x86)", "TEMP", "TMP", "COMSPEC", "APPDATA"} {
		if value, ok := os.LookupEnv(name); ok {
			cmd.Env = append(cmd.Env, name+"="+value)
		}
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	} else if len(out) > 0 {
		t.Log(string(out))
	}
}
