package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	f "github.com/zxy920319/WuMode-Hub/internal/core/fulfillment"
)

type runConfig struct {
	db.RunTarget
	Checkout, Driver string
}

func releaseOnce(ctx context.Context) error {
	var config runConfig
	dsn := os.Getenv("WUMODE_RELEASE_DATABASE")
	if dsn == "" || json.NewDecoder(os.Stdin).Decode(&config) != nil || !filepath.IsAbs(config.Checkout) || !filepath.IsAbs(config.Driver) {
		return db.ErrInvalidCommand
	}
	root, err := filepath.EvalSymlinks(config.Checkout)
	if err != nil {
		return db.ErrInvalidCommand
	}
	driver, err := filepath.EvalSymlinks(config.Driver)
	if err != nil {
		return db.ErrInvalidCommand
	}
	if relative, e := filepath.Rel(root, driver); e == nil && filepath.IsLocal(relative) {
		return db.ErrInvalidCommand
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	return db.RunRelease(ctx, pool, config.RunTarget, config.step)
}

// Do not hand DB access, tokens or driver output to the checkout or ledger.
func (cfg runConfig) command(ctx context.Context, exe string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = cfg.Checkout
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "WUMODE_RELEASE_CHECKOUT=" + cfg.Checkout, "GIT_TERMINAL_PROMPT=0"}
	for _, name := range []string{"HOME", "USERPROFILE", "SYSTEMROOT", "TEMP", "TMP"} {
		if value := os.Getenv(name); value != "" {
			cmd.Env = append(cmd.Env, name+"="+value)
		}
	}
	return cmd.Output()
}
func (cfg runConfig) manifest(ctx context.Context, r f.Release) bool {
	git := func(args ...string) string {
		out, err := cfg.command(ctx, "git", args...)
		if err != nil {
			return "!"
		}
		return strings.TrimSpace(string(out))
	}
	if git("rev-parse", "HEAD") != r.Version || git("status", "--porcelain") != "" || git("rev-parse", "--is-shallow-repository") != "false" {
		return false
	}
	if _, err := cfg.command(ctx, "git", "merge-base", "--is-ancestor", r.Version, "refs/remotes/origin/"+cfg.Branch); err != nil {
		return false
	}
	origin := strings.TrimSuffix(git("remote", "get-url", "origin"), ".git")
	if origin != "https://github.com/"+cfg.Repository && origin != "git@github.com:"+cfg.Repository {
		return false
	}
	history := strings.Fields(git("rev-list", "--first-parent", r.Version))
	if r.Previous != "" {
		at := slices.Index(history, r.Previous)
		if at < 0 {
			return false
		}
		history = history[:at]
	}
	return slices.Equal(history, r.Commits)
}
func (cfg runConfig) step(ctx context.Context, phase string, r f.Release) (db.Probe, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Minute)
	defer cancel()
	var out db.Probe
	if phase == "preflight" && !cfg.manifest(ctx, r) {
		return out, db.ErrUnverified
	}
	data, err := cfg.command(ctx, cfg.Driver, phase, r.Version, r.Artifacts[0], r.Digest, r.Target.Environment, r.Previous)
	if err != nil || len(data) > 1024 || json.Unmarshal(data, &out) != nil {
		return out, db.ErrUnverified
	}
	return out, nil
}
