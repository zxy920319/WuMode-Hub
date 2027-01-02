// Package localgit implements the immutable Memory manifest over an
// operator-provisioned bare repository. It never checks out or fetches data.
package localgit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var ErrSource = errors.New("local Memory source unavailable")
var sha = regexp.MustCompile("^[0-9a-f]{40}$")
var allowed = regexp.MustCompile(`^data/(global|projects/[a-z0-9_-]+|spaces/[a-z0-9_-]+)/lessons/[0-9a-f-]{36}\.md$`)

type Repo struct{ dir, ref string }
type blob struct {
	hash string
	size int64
}
type Tree struct {
	repo   *Repo
	commit string
	files  map[string]blob
}

func Open(ctx context.Context, dir, branch string) (*Repo, error) {
	if !filepath.IsAbs(dir) || branch == "" || strings.HasPrefix(branch, "-") {
		return nil, ErrSource
	}
	r := &Repo{dir, "refs/heads/" + branch}
	if _, err := r.run(ctx, "", nil, "check-ref-format", r.ref); err != nil {
		return nil, err
	}
	b, err := r.run(ctx, "", nil, "rev-parse", "--is-bare-repository")
	if err != nil || strings.TrimSpace(string(b)) != "true" {
		return nil, ErrSource
	}
	b, err = r.run(ctx, "", nil, "remote")
	if err != nil || len(b) != 0 {
		return nil, ErrSource
	}
	_, err = r.Head(ctx)
	return r, err
}
func (r *Repo) run(ctx context.Context, index string, input []byte, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"--git-dir=" + r.dir, "-c", "core.hooksPath=" + os.DevNull, "-c", "gc.auto=0", "-c", "commit.gpgSign=false", "-c", "core.fsmonitor=false", "-c", "core.splitIndex=false"}, args...)...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "SystemRoot=" + os.Getenv("SystemRoot"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_NO_REPLACE_OBJECTS=1", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_TERMINAL_PROMPT=0", "GIT_AUTHOR_NAME=WuMode Hub", "GIT_AUTHOR_EMAIL=memory@localhost", "GIT_COMMITTER_NAME=WuMode Hub", "GIT_COMMITTER_EMAIL=memory@localhost"}
	if index != "" {
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index)
	}
	cmd.Stdin = bytes.NewReader(input)
	out, err := cmd.Output()
	if err != nil {
		return nil, ErrSource
	}
	return out, nil
}
func (r *Repo) hash(ctx context.Context, index string, input []byte, args ...string) (string, error) {
	b, err := r.run(ctx, index, input, args...)
	s := strings.TrimSpace(string(b))
	if err != nil || !sha.MatchString(s) {
		return "", ErrSource
	}
	return s, nil
}
func (r *Repo) Head(ctx context.Context) (string, error) {
	return r.hash(ctx, "", nil, "rev-parse", "--verify", r.ref+"^{commit}")
}
func (r *Repo) Tree(ctx context.Context, commit string) (knowledge.Manifest, error) {
	return r.manifest(ctx, commit, false)
}

// ExportTree includes all managed blobs for the isolated migration only.
func (r *Repo) ExportTree(ctx context.Context, commit string) (knowledge.Manifest, error) {
	return r.manifest(ctx, commit, true)
}
func (r *Repo) manifest(ctx context.Context, commit string, all bool) (knowledge.Manifest, error) {
	if !sha.MatchString(commit) {
		return nil, ErrSource
	}
	b, err := r.run(ctx, "", nil, "ls-tree", "-rlz", commit, "--", "registry", "data")
	if err != nil {
		return nil, err
	}
	t := &Tree{r, commit, map[string]blob{}}
	for _, line := range strings.Split(string(b), "\x00") {
		if line == "" {
			continue
		}
		header, name, ok := strings.Cut(line, "\t")
		if !ok || !fs.ValidPath(name) || strings.Contains(name, "\\") {
			return nil, ErrSource
		}
		if !all && name != "registry/projects.yaml" && name != "registry/spaces.yaml" && !(strings.HasPrefix(name, "data/") && strings.HasSuffix(name, ".md")) {
			continue
		}
		f := strings.Fields(header)
		if len(f) != 4 || f[1] != "blob" || !sha.MatchString(f[2]) || f[0] != "100644" && f[0] != "100755" {
			return nil, ErrSource
		}
		size, e := strconv.ParseInt(f[3], 10, 64)
		if e != nil || size < 0 {
			return nil, ErrSource
		}
		t.files[name] = blob{f[2], size}
	}
	return t, nil
}
func (t *Tree) Commit() string { return t.commit }
func (t *Tree) Paths() []string {
	names := make([]string, 0, len(t.files))
	for k := range t.files {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}
func (t *Tree) BlobID(name string) (string, bool)  { b, ok := t.files[name]; return b.hash, ok }
func (t *Tree) BlobSize(name string) (int64, bool) { b, ok := t.files[name]; return b.size, ok }
func (t *Tree) Read(ctx context.Context, name string, limit int64) ([]byte, error) {
	b, ok := t.files[name]
	if !ok || b.size > limit {
		return nil, ErrSource
	}
	data, err := t.repo.run(ctx, "", nil, "cat-file", "blob", b.hash)
	if err != nil || int64(len(data)) != b.size {
		return nil, ErrSource
	}
	return data, nil
}

// Prepare creates objects only. Persist the returned hash with the command
// receipt before promoting the single managed ref by compare-and-swap.
func (r *Repo) Prepare(ctx context.Context, parent, name string, data []byte, key uuid.UUID) (string, error) {
	return r.prepare(ctx, parent, name, data, key, "save")
}

// Retire either keeps the blob under archive/ outside the live corpus or
// removes it from the new tree. Historical commits remain immutable.
func (r *Repo) Retire(ctx context.Context, parent, name string, key uuid.UUID, archive bool) (string, error) {
	mode := "delete"
	if archive {
		mode = "archive"
	}
	return r.prepare(ctx, parent, name, nil, key, mode)
}

const SharedArchitecture = "data/spaces/wumode/architecture/ARCHITECTURE.md"

// PrepareArchitecture is deliberately separate from lesson creation and
// retirement. Never accept a path or create a missing shared document.
func (r *Repo) PrepareArchitecture(ctx context.Context, parent string, data []byte, key uuid.UUID) (string, error) {
	if !sha.MatchString(parent) || key == uuid.Nil || len(data) == 0 {
		return "", ErrSource
	}
	tree, err := r.Tree(ctx, parent)
	if err != nil {
		return "", err
	}
	if _, exists := tree.BlobID(SharedArchitecture); !exists {
		return "", ErrSource
	}
	return r.writeObject(ctx, parent, SharedArchitecture, data, key, "save")
}

func (r *Repo) prepare(ctx context.Context, parent, name string, data []byte, key uuid.UUID, mode string) (string, error) {
	if !sha.MatchString(parent) || !allowed.MatchString(name) || key == uuid.Nil {
		return "", ErrSource
	}
	return r.writeObject(ctx, parent, name, data, key, mode)
}

func (r *Repo) writeObject(ctx context.Context, parent, name string, data []byte, key uuid.UUID, mode string) (string, error) {
	dir, err := os.MkdirTemp(r.dir, "memory-index-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	index := filepath.Join(dir, "index")
	if _, err = r.run(ctx, index, nil, "read-tree", parent); err != nil {
		return "", err
	}
	if mode == "save" {
		hash, err := r.hash(ctx, index, data, "hash-object", "-w", "--stdin")
		if err != nil {
			return "", err
		}
		if _, err = r.run(ctx, index, nil, "update-index", "--add", "--cacheinfo", "100644,"+hash+","+name); err != nil {
			return "", err
		}
	} else {
		blob, e := r.hash(ctx, index, nil, "rev-parse", "--verify", parent+":"+name)
		if e != nil {
			return "", e
		}
		if mode == "archive" {
			dest := "archive/" + name
			found, e := r.run(ctx, index, nil, "ls-files", "--", dest)
			if e != nil || len(found) > 0 {
				return "", ErrSource
			}
			if _, e = r.run(ctx, index, nil, "update-index", "--add", "--cacheinfo", "100644,"+blob+","+dest); e != nil {
				return "", e
			}
		}
		if _, e = r.run(ctx, index, []byte("0 "+strings.Repeat("0", len(blob))+"\t"+name+"\n"), "update-index", "--index-info"); e != nil {
			return "", e
		}
	}
	tree, err := r.hash(ctx, index, nil, "write-tree")
	if err != nil {
		return "", err
	}
	return r.hash(ctx, index, []byte(fmt.Sprintf("Memory request %s\n", key)), "commit-tree", tree, "-p", parent)
}
func (r *Repo) Publish(ctx context.Context, parent, commit string) error {
	if !sha.MatchString(parent) || !sha.MatchString(commit) {
		return ErrSource
	}
	head, err := r.Head(ctx)
	if err != nil {
		return err
	}
	if head == commit {
		return nil
	}
	if head != parent {
		return ErrSource
	}
	_, err = r.run(ctx, "", nil, "update-ref", r.ref, commit, parent)
	return err
}

// CheckAdvance accepts owner edits on the local branch, never a rewind,
// unrelated history, or edits to records that require Hub lesson receipts.
func (r *Repo) CheckAdvance(ctx context.Context, parent, tip string) error {
	if !sha.MatchString(parent) || !sha.MatchString(tip) || parent == tip {
		return ErrSource
	}
	if _, err := r.run(ctx, "", nil, "merge-base", "--is-ancestor", parent, tip); err != nil {
		return ErrSource
	}
	if _, err := r.run(ctx, "", nil, "diff", "--quiet", "--no-ext-diff", "--no-textconv", parent, tip, "--", ":(glob)data/**/lessons/**"); err != nil {
		return ErrSource
	}
	return nil
}
