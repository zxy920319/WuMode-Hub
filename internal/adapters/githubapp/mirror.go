package githubapp

import (
	"context"
	"encoding/base64"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/go-github/v93/github"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

type Freshness struct {
	Attempt, Success time.Time
	SHA              string
	Stale            bool
	Failure          string
}
type mirrorSource struct{ address, protocol, token, tip string }
type Mirror struct {
	root    string
	resolve func(context.Context, repository.Target) (mirrorSource, error)
	locks   sync.Map
	mu      sync.Mutex
	states  map[repository.Target]Freshness
}

// NewMirror owns a private service directory. Run a single Core writer per
// directory. No DB handles or caller-supplied Git URLs cross this boundary.
func (a *App) NewMirror(root string) (*Mirror, error) {
	if !filepath.IsAbs(root) {
		return nil, ErrInvalid
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, ErrUnavailable
	}
	return &Mirror{root: root, resolve: a.mirrorSource, states: make(map[repository.Target]Freshness)}, nil
}
func (a *App) mirrorSource(ctx context.Context, t repository.Target) (mirrorSource, error) {
	remote, err := a.Repository(ctx, t.Remote.ID)
	if err != nil {
		return mirrorSource{}, err
	}
	if remote != t.Remote {
		return mirrorSource{}, ErrDenied
	}
	var ref github.Reference
	if err = a.get(ctx, remote.ID, "repos/"+remote.FullName+"/git/ref/heads/"+url.PathEscape(t.BranchName), &ref); err != nil {
		return mirrorSource{}, err
	}
	tip := ref.GetObject().GetSHA()
	if ref.GetRef() != t.Ref() || ref.GetObject().GetType() != "commit" || !validSHA(tip) {
		return mirrorSource{}, ErrInvalid
	}
	token, err := a.token(ctx, remote.ID)
	if err != nil {
		return mirrorSource{}, err
	}
	return mirrorSource{remote.URL(), "https", token.raw, tip}, nil
}

func (m *Mirror) Status(t repository.Target, maxAge time.Duration) Freshness {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.states[t]
	if state.Success.IsZero() || time.Since(state.Success) >= maxAge {
		state.Stale = true
	}
	return state
}

func (m *Mirror) Fetch(ctx context.Context, t repository.Target) (Freshness, error) {
	if t.Check(t) != nil {
		return Freshness{Stale: true}, ErrInvalid
	}
	key := strconv.FormatInt(t.Remote.ID, 10)
	lock, _ := m.locks.LoadOrStore(key, make(chan struct{}, 1))
	sem := lock.(chan struct{})
	select {
	case sem <- struct{}{}:
		defer func() { <-sem }()
	case <-ctx.Done():
		return Freshness{Stale: true}, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	state := m.Status(t, 0)
	state.Attempt = time.Now().UTC()
	source, err := m.resolve(ctx, t)
	if err == nil {
		err = m.sync(ctx, key, t, source)
	}
	if err != nil {
		state.Failure = "MIRROR_UNAVAILABLE"
		if errors.Is(err, ErrLimited) {
			state.Failure = "RATE_LIMITED"
		}
		if errors.Is(err, ErrDenied) {
			state.Failure = "ACCESS_DENIED"
		}
		if errors.Is(err, ErrInvalid) {
			state.Failure = "TIP_MISMATCH"
		}
	} else {
		state.Success = time.Now().UTC()
		state.SHA, state.Failure, state.Stale = source.tip, "", false
	}
	m.mu.Lock()
	m.states[t] = state
	m.mu.Unlock()
	return state, err
}

func (m *Mirror) sync(ctx context.Context, key string, t repository.Target, s mirrorSource) error {
	dir := filepath.Join(m.root, key+".git")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return ErrUnavailable
	}
	git := func(args ...string) (string, error) {
		flags := []string{"-c", "core.hooksPath=" + os.DevNull, "-c", "credential.helper=", "-c", "http.followRedirects=false", "-c", "gc.auto=0", "-c", "fetch.fsckObjects=true", "-c", "push.default=nothing"}
		cmd := exec.CommandContext(ctx, "git", append(flags, args...)...)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=" + s.protocol, "GIT_NO_REPLACE_OBJECTS=1", "GIT_CEILING_DIRECTORIES=" + m.root}
		if args[0] == "fetch" && s.token != "" {
			auth := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + s.token))
			cmd.Env = append(cmd.Env, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.https://github.com/.extraHeader", "GIT_CONFIG_VALUE_0=Authorization: Basic "+auth)
		}
		out, err := cmd.Output()
		if err != nil {
			return "", ErrUnavailable
		}
		return strings.TrimSpace(string(out)), nil
	}
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); os.IsNotExist(err) {
		if _, err = git("init", "--bare", "--template=", "."); err != nil {
			return err
		}
	}
	if bare, err := git("rev-parse", "--is-bare-repository"); err != nil || bare != "true" {
		return ErrInvalid
	}
	if _, err := git("fetch", "--atomic", "--no-tags", "--no-write-fetch-head", "--no-recurse-submodules", "--no-auto-maintenance", "--", s.address, "+"+t.Ref()+":refs/wumode/incoming"); err != nil {
		return err
	}
	tip, err := git("rev-parse", "--verify", "refs/wumode/incoming^{commit}")
	if err != nil || !validSHA(tip) || tip != s.tip {
		return ErrInvalid
	}
	_, err = git("update-ref", t.Ref(), tip)
	return err
}

// Run refreshes immediately and at each tick. The service supplies targets
// after releasing its database transaction. A failure leaves polling active.
func (m *Mirror) Run(ctx context.Context, interval time.Duration, targets func() []repository.Target) error {
	if interval <= 0 || targets == nil {
		return ErrInvalid
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		for _, t := range targets() {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			_, _ = m.Fetch(ctx, t)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	return ctx.Err()
}
