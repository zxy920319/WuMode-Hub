package main

import (
	f "github.com/zxy920319/WuMode-Hub/internal/core/fulfillment"
	"os/exec"
	"strings"
	"testing"
)

func TestReleaseManifest(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("requires git")
	}
	cfg := runConfig{Checkout: t.TempDir()}
	cfg.Repository = "local/fixture"
	cfg.Branch = "main"
	git := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = cfg.Checkout
		data, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(err, string(data))
		}
		return strings.TrimSpace(string(data))
	}
	git("init", "-b", "main")
	git("remote", "add", "origin", "https://github.com/local/fixture")
	commit := func() string {
		git("-c", "user.name=Fixture", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "fixture")
		return git("rev-parse", "HEAD")
	}
	a, b := commit(), commit()
	git("update-ref", "refs/remotes/origin/main", b)
	r := f.Release{Version: b, Commits: []string{b}}
	if cfg.manifest(t.Context(), r) {
		t.Fatal("hidden ancestor")
	}
	r.Commits = append(r.Commits, a)
	if !cfg.manifest(t.Context(), r) {
		t.Fatal("full manifest")
	}
	r.Previous = a
	r.Commits = r.Commits[:1]
	if !cfg.manifest(t.Context(), r) {
		t.Fatal("delta")
	}
	cfg.Repository = "other/project"
	if cfg.manifest(t.Context(), r) {
		t.Fatal("wrong repository")
	}
}
