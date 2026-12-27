package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"github.com/zxy920319/WuMode-Hub/internal/compat"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMemorySourceDisabledByDefault(t *testing.T) {
	if source, err := configuredMemory(nil, "", ""); source != nil || err != nil {
		t.Fatal(source, err)
	}
	for _, c := range [][2]string{{"42", ""}, {"", "main"}, {"x", "main"}, {"42", "main"}} {
		if source, err := configuredMemory(nil, c[0], c[1]); source != nil || err == nil {
			t.Fatal(c, source, err)
		}
	}
}

func TestIntegrationConfig(t *testing.T) {
	if compat.Getenv("WUMODE_TEST_CONFIG_CHILD") == "yes" {
		os.Args = []string{"core", "integration-config"}
		main()
		os.Exit(0)
	}
	for _, key := range []string{"WUMODE_SYNC_PROJECT", "WUMODE_GITHUB_APP_FILE", "WUMODE_GITHUB_WEBHOOK_SECRET_FILE", "WUMODE_MEMORY_GIT_DIR", "WUMODE_MEMORY_REPOSITORY_ID", "WUMODE_MEMORY_BRANCH"} {
		t.Setenv(key, "")
	}
	verify := func(app, webhook, memory string, bad bool) {
		t.Helper()
		var server ownerServer
		report, err := server.integrationConfig()
		if (err != nil) != bad || report["github_app"] != app || report["webhook"] != webhook || report["memory"] != memory {
			t.Fatal(report, err)
		}
		child := exec.Command(os.Args[0], "-test.run=^TestIntegrationConfig$")
		child.Env = append(os.Environ(), "WUMODE_TEST_CONFIG_CHILD=yes")
		output, childErr := child.CombinedOutput()
		raw, _ := json.Marshal(report)
		if (childErr != nil) != bad || strings.TrimSpace(string(output)) != string(raw) {
			t.Fatal("preflight mismatch")
		}
		if strings.Contains(string(raw), "private-fixture") {
			t.Fatal("diagnostic disclosed value")
		}
	}
	verify("disabled", "disabled", "disabled", false)
	dir := t.TempDir()
	file, hook := filepath.Join(dir, "private-fixture.json"), filepath.Join(dir, "private-fixture")
	t.Setenv("WUMODE_GITHUB_APP_FILE", file)
	t.Setenv("WUMODE_GITHUB_WEBHOOK_SECRET_FILE", hook)
	t.Setenv("WUMODE_MEMORY_REPOSITORY_ID", "42")
	t.Setenv("WUMODE_MEMORY_BRANCH", "main")
	verify("invalid", "invalid", "invalid", true)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"Key": string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})), "Installation": 1, "Repositories": []int{42}, "ClientID": "private-fixture"})
	if err != nil || os.WriteFile(file, raw, 0600) != nil || os.WriteFile(hook, []byte(strings.Repeat("private-fixture", 4)), 0600) != nil {
		t.Fatal("write fixtures")
	}
	verify("configured", "configured", "configured", false)
	t.Setenv("WUMODE_MEMORY_REPOSITORY_ID", "43")
	verify("configured", "configured", "invalid", true)
	t.Setenv("WUMODE_MEMORY_REPOSITORY_ID", "42")
	t.Setenv("WUMODE_GITHUB_WEBHOOK_SECRET_FILE", "")
	verify("configured", "disabled", "configured", false)
}
