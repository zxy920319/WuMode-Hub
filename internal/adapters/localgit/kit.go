package localgit

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
	"slices"
)

// CheckKit only creates a repository during initial volume preparation. An
// interrupted initialization leaves the final path absent or completely seeded.
func CheckKit(ctx context.Context, dir string, create bool) error {
	if !filepath.IsAbs(dir) {
		return ErrSource
	}
	info, err := os.Lstat(dir)
	if os.IsNotExist(err) && create {
		stage, e := os.MkdirTemp(filepath.Dir(dir), ".init-")
		if e != nil {
			return e
		}
		defer os.RemoveAll(stage)
		r := &Repo{stage, "refs/heads/main"}
		if _, e = r.run(ctx, "", nil, "init", "--bare", "--initial-branch=main", "--template="); e != nil {
			return e
		}
		seed := map[string][]byte{
			"registry/projects.yaml": []byte("projects: []\n"),
			"registry/spaces.yaml":   []byte("spaces: []\n"),
			"data/global/local-storage.md": []byte(fmt.Sprintf(`---
schema_version: '1.0'
id: reference:local-storage
type: reference
title: Local Memory storage
scope: global
revision: 1
updated_at: '%s'
source: {system: hub, ref: offline-kit}
---
# Local Memory storage

Back up the Memory volume together with the matching database, keys, certificate and instance directory. Keep the original kit for recovery.
`, time.Now().UTC().Format(time.RFC3339))),
		}
		commit, e := r.kitCommit(ctx, "", seed)
		if e != nil {
			return e
		}
		if _, e = r.run(ctx, "", nil, "update-ref", r.ref, commit, ""); e != nil {
			return e
		}
		if e = os.Rename(stage, dir); e != nil {
			return e
		}
	} else if err != nil || !info.IsDir() {
		return ErrSource
	}
	if _, err = Open(ctx, dir, "main"); err != nil {
		return err
	}
	probe, err := os.MkdirTemp(dir, ".write-check-")
	if err != nil {
		return err
	}
	return os.Remove(probe)
}

// Register prepares a validated fast-forward. Only Hub project IDs become
// paths. Neither existing documents nor space memberships can be replaced.
func (r *Repo) Register(ctx context.Context, parent string, projects []uuid.UUID) (string, error) {
	return r.updateRegistry(ctx, parent, projects, uuid.Nil, nil)
}

// SetSpaces only edits the selected Hub project's membership. A project
// missing from an older library gets its entry in the same commit.
func (r *Repo) SetSpaces(ctx context.Context, parent string, projects []uuid.UUID, target uuid.UUID, spaces []string) (string, error) {
	if target == uuid.Nil {
		return "", ErrSource
	}
	return r.updateRegistry(ctx, parent, projects, target, spaces)
}

func (r *Repo) updateRegistry(ctx context.Context, parent string, projects []uuid.UUID, target uuid.UUID, spaces []string) (string, error) {
	tree, err := r.Tree(ctx, parent)
	if err != nil {
		return "", err
	}
	additions, err := knowledge.MembershipFiles(ctx, tree, projects, target, spaces)
	if err != nil {
		return "", err
	}
	if len(additions) == 0 {
		return parent, nil
	}
	message := "Initialize local Memory records"
	if target != uuid.Nil {
		message = "Update Memory space membership for " + target.String()
	}
	commit, err := r.commitFiles(ctx, parent, additions, message)
	if err != nil {
		return "", err
	}
	next, err := r.Tree(ctx, commit)
	if err != nil {
		return "", err
	}
	_, err = knowledge.LoadCorpus(ctx, next, func(id string) bool { return slices.Contains(projects, uuid.MustParse(id)) }, knowledge.CorpusLimit)
	return commit, err
}

func (r *Repo) kitCommit(ctx context.Context, parent string, files map[string][]byte) (string, error) {
	return r.commitFiles(ctx, parent, files, "Initialize local Memory records")
}

func (r *Repo) commitFiles(ctx context.Context, parent string, files map[string][]byte, message string) (string, error) {
	dir, err := os.MkdirTemp(r.dir, "kit-index-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	index := filepath.Join(dir, "index")
	if parent != "" {
		if _, err = r.run(ctx, index, nil, "read-tree", parent); err != nil {
			return "", err
		}
	}
	for name, data := range files {
		hash, err := r.hash(ctx, index, data, "hash-object", "-w", "--stdin")
		if err != nil {
			return "", err
		}
		if _, err = r.run(ctx, index, nil, "update-index", "--add", "--cacheinfo", "100644,"+hash+","+name); err != nil {
			return "", err
		}
	}
	tree, err := r.hash(ctx, index, nil, "write-tree")
	if err != nil {
		return "", err
	}
	args := []string{"commit-tree", tree}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	return r.hash(ctx, index, []byte(message+"\n"), args...)
}
