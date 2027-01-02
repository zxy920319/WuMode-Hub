package knowledge

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	"go.yaml.in/yaml/v3"
	"time"
)

// MembershipFiles updates only the selected project's memberships. A missing
// project entry and its registry row form a single validated change.
func MembershipFiles(ctx context.Context, tree Manifest, projects []uuid.UUID, target uuid.UUID, spaces []string) (map[string][]byte, error) {
	known := map[string]bool{}
	for _, id := range projects {
		known[id.String()] = true
	}
	valid := func(id string) bool { return known[id] }
	corpus, err := LoadCorpus(ctx, tree, valid, CorpusLimit)
	if err != nil {
		return nil, err
	}
	const registry = "registry/projects.yaml"
	raw, err := tree.Read(ctx, registry, CorpusLimit)
	if err != nil {
		return nil, err
	}
	var root yaml.Node
	if yaml.Unmarshal(raw, &root) != nil || len(root.Content) != 1 {
		return nil, ErrRegistry
	}
	fields := root.Content[0].Content
	var list *yaml.Node
	for i := 0; i+1 < len(fields); i += 2 {
		if fields[i].Value == "projects" {
			list = fields[i+1]
		}
	}
	if list == nil || list.Kind != yaml.SequenceNode {
		return nil, ErrRegistry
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
			return nil, ErrRegistry
		}
		var item yaml.Node
		if err = item.Encode(map[string]string{"project_id": id, "slug": id}); err != nil {
			return nil, err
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
			return nil, ErrRegistry
		}
	} else if len(additions) == 0 {
		return nil, nil
	}
	list.Style = 0
	additions[registry], err = yaml.Marshal(&root)
	if err != nil {
		return nil, err
	}
	return additions, nil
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
