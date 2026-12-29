package localgit

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
	"go.yaml.in/yaml/v3"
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
	known := map[string]bool{}
	for _, id := range projects {
		known[id.String()] = true
	}
	valid := func(id string) bool { return known[id] }
	corpus, err := knowledge.LoadCorpus(ctx, tree, valid, knowledge.CorpusLimit)
	if err != nil {
		return "", err
	}
	const registry = "registry/projects.yaml"
	raw, err := tree.Read(ctx, registry, knowledge.CorpusLimit)
	if err != nil {
		return "", err
	}
	var root yaml.Node
	if yaml.Unmarshal(raw, &root) != nil || len(root.Content) != 1 {
		return "", ErrSource
	}
	fields := root.Content[0].Content
	var list *yaml.Node
	for i := 0; i+1 < len(fields); i += 2 {
		if fields[i].Value == "projects" {
			list = fields[i+1]
		}
	}
	if list == nil || list.Kind != yaml.SequenceNode {
		return "", ErrSource
	}
	additions := map[string][]byte{}
	for _, project := range projects {
		if target != uuid.Nil && target != project {
			continue
		}
		id := project.String()
		if _, ok := corpus.Registry.Projects[id]; ok {
			continue
		}
		path := "data/projects/" + id + "/project.md"
		if _, exists := tree.BlobID(path); exists || corpus.Registry.Slugs[id] != "" || project == uuid.Nil {
			return "", ErrSource
		}
		var item yaml.Node
		if err = item.Encode(map[string]string{"project_id": id, "slug": id}); err != nil {
			return "", err
		}
		list.Content = append(list.Content, &item)
		additions[path] = []byte(fmt.Sprintf(`---
schema_version: '1.0'
id: project:%[1]s
type: project
project_id: %[1]s
title: Project %[1]s
scope: project
revision: 1
updated_at: '%[2]s'
source: {system: hub, ref: '%[1]s'}
---
# Project %[1]s
`, id, time.Now().UTC().Format(time.RFC3339)))
	}
	if target != uuid.Nil {
		if !known[target.String()] || !replaceSpaces(list, target.String(), spaces) {
			return "", ErrSource
		}
	} else if len(additions) == 0 {
		return parent, nil
	}
	list.Style = 0
	additions[registry], err = yaml.Marshal(&root)
	if err != nil {
		return "", err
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
	_, err = knowledge.LoadCorpus(ctx, next, valid, knowledge.CorpusLimit)
	return commit, err
}

func (r *Repo) kitCommit(ctx context.Context, parent string, files map[string][]byte) (string, error) {
	return r.commitFiles(ctx, parent, files, "Initialize local Memory records")
}

func replaceSpaces(list *yaml.Node, project string, spaces []string) bool {
	for _, entry := range list.Content {
		var id struct {
			ID string `yaml:"project_id"`
		}
		if entry.Decode(&id) != nil || id.ID != project {
			continue
		}
		for i := 0; i+1 < len(entry.Content); i += 2 {
			if entry.Content[i].Value == "spaces" {
				return entry.Content[i+1].Encode(spaces) == nil
			}
		}
		var key, value yaml.Node
		if key.Encode("spaces") != nil || value.Encode(spaces) != nil {
			return false
		}
		entry.Content = append(entry.Content, &key, &value)
		return true
	}
	return false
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
