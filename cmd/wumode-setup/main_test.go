package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPreflight(t *testing.T) {
	for _, raw := range []string{"-1", "0", "65536", " 80", "80/tcp", "0080"} {
		if _, err := portNumber(raw); err == nil {
			t.Fatal("invalid port accepted")
		}
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if checkPort(l.Addr().(*net.TCPAddr).Port) == nil {
		t.Fatal("busy port accepted")
	}
	for _, raw := range []string{"short", strings.Repeat("x", 1025), strings.Repeat(" ", 16), "first\nsecond", strings.Repeat("字", 14)} {
		if b, err := password(strings.NewReader(raw)); err == nil || b != nil || strings.Contains(err.Error(), raw) {
			t.Fatal("bad input acceptance or disclosure")
		}
	}
	if b, err := password(strings.NewReader(strings.Repeat("字", 15) + "\r\n")); err != nil || len(b) != 45 {
		t.Fatal("valid pipe input rejected")
	}
}

func TestStateRecovery(t *testing.T) {
	dir := t.TempDir()
	if _, fresh, err := load(dir); err != nil || !fresh {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "initializing.json")
	i := instance{Workspace: uuid.New(), Port: 9443, Core: "sha256:" + strings.Repeat("a", 64), Postgres: "sha256:" + strings.Repeat("b", 64)}
	if err := publish(path, i); err != nil {
		t.Fatal(err)
	}
	if publish(path, instance{}) == nil {
		t.Fatal("overwrote installation record")
	}
	if got, fresh, err := load(dir); err != nil || fresh || got != i {
		t.Fatal("initialization was not resumable")
	}
	final := filepath.Join(dir, "instance.json")
	if err := os.Link(path, final); err != nil || !sameRecord(path, final) {
		t.Fatal("promotion failed")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got, fresh, err := load(dir); err != nil || fresh || got != i {
		t.Fatal("identity changed")
	}
	if err := os.WriteFile(final, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := load(dir); err == nil {
		t.Fatal("corrupt state accepted")
	}
}

func TestForeignDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "existing"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := load(dir); err == nil {
		t.Fatal("foreign directory accepted")
	}
	if _, _, err := load(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing directory accepted")
	}
}

// Opt in with an already built local Core image. Never touch another stack.
func TestDockerSetup(t *testing.T) {
	image := os.Getenv("WUMODE_TEST_SETUP_IMAGE")
	if image == "" {
		t.Skip("requires isolated local Docker with Core and postgres:17-alpine loaded")
	}
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	t.Setenv("WUMODE_INSTALL_IMAGE", image)
	t.Setenv("WUMODE_INSTALL_PORT", "39471")
	err := install(ctx, dir, nil)
	i, fresh, readErr := load(dir)
	if fresh || readErr != nil || i.Workspace == uuid.Nil {
		t.Fatalf("no resumable state: %v / %v", err, readErr)
	}
	// Only remove disposable volumes created under this test's fresh UUID.
	remove := func(part string) {
		t.Helper()
		name := i.name(part)
		owner, e := docker(ctx, nil, "volume", "inspect", "--format", `{{index .Labels "wumode.install"}}`, name)
		if e != nil || owner != i.Workspace.String() {
			t.Fatal("unexpected test volume identity")
		}
		if _, e := docker(ctx, nil, "volume", "rm", name); e != nil {
			t.Error("could not retire disposable volume")
		}
	}
	defer remove("db")
	defer remove("socket")
	defer remove("files")
	removedKeys := false
	defer func() {
		if !removedKeys {
			remove("keys")
		}
	}()
	if err == nil || !strings.Contains(err.Error(), "protected stdin") {
		t.Fatalf("expected interruption before enrollment, got %v", err)
	}
	keys := func() string {
		t.Helper()
		sum, e := docker(ctx, nil, "run", "--rm", "--network=none", "--pull=never", "--read-only", "--user", "65534:65534", "-v", i.name("keys")+":/keys:ro", "--entrypoint", "sha256sum", i.Postgres, "/keys/device/signing.key", "/keys/device/verifier.key")
		if e != nil || sum == "" {
			t.Fatal("cannot read both keys under service UID")
		}
		return sum
	}
	before := keys()
	secret := []byte(rand.Text())
	defer clear(secret)
	if err := install(ctx, dir, bytes.NewReader(secret)); err != nil {
		t.Fatal(err)
	}
	if err := install(ctx, dir, nil); err != nil {
		t.Fatal(err)
	}
	if got, fresh, err := load(dir); err != nil || fresh || got != i || keys() != before {
		t.Fatal("installation changed during retry")
	}
	if os.Getenv("WUMODE_TEST_LOCAL_HTTPS") == "1" {
		t.Run("local-https", func(t *testing.T) { checkLocalHTTPS(t, ctx, i, secret) })
	}
	// Change only the disposable fixture, never a user's installation.
	setMode := func(mode string) {
		t.Helper()
		if _, err := docker(ctx, nil, "run", "--rm", "--network=none", "--pull=never",
			"-v", i.name("keys")+":/keys", "--entrypoint", "chmod", i.Postgres,
			mode, "/keys/device/signing.key"); err != nil {
			t.Fatal("could not prepare permission check")
		}
	}
	setMode("0444")
	if err := install(ctx, dir, nil); !errors.Is(err, errUnsafeDeviceKeys) {
		t.Fatalf("unsafe key mode not refused: %v", err)
	}
	setMode("0400")
	if err := install(ctx, dir, nil); err != nil || keys() != before {
		t.Fatalf("original keys not preserved after permission recovery: %v", err)
	}
	remove("keys")
	removedKeys = true
	if err := install(ctx, dir, nil); err == nil || !strings.Contains(err.Error(), "missing or mismatched keys") {
		t.Fatalf("missing key volume not refused: %v", err)
	}
}
