// Package knowledge resolves Git knowledge metadata. Membership is never authorization.
package knowledge

import (
	"bytes"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
	"go.yaml.in/yaml/v3"
)

var ErrRegistry = errors.New("invalid Memory registry")
var slugRE = regexp.MustCompile("^[a-z0-9]+(-[a-z0-9]+)*$")

type Space struct {
	ID, Name, Description string
}
type Project struct {
	ID               string `yaml:"project_id"`
	Key              string `yaml:"project_key"`
	Slug, Name       string
	Status           string `yaml:"source_status"`
	Spaces, Includes []string
	Repositories     []Repository
}
type Repository struct {
	ID           string `yaml:"repository_id"`
	Name, Branch string
	URL          string `yaml:"-"`
}

func (r *Repository) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		name, ok := strings.CutPrefix(n.Value, "https://github.com/")
		if !ok || !repository.ValidFullName(strings.TrimSuffix(name, ".git")) {
			return ErrRegistry
		}
		*r = Repository{URL: n.Value}
		return nil
	}
	for i := 0; i < len(n.Content); i += 2 {
		if key := n.Content[i].Value; key != "repository_id" && key != "name" && key != "branch" {
			return ErrRegistry
		}
	}
	type binding Repository
	if n.Kind != yaml.MappingNode || n.Decode((*binding)(r)) != nil {
		return ErrRegistry
	}
	id, err := strconv.ParseInt(r.ID, 10, 64)
	remote := repository.Remote{ID: id, FullName: r.Name}
	if err != nil || strconv.FormatInt(id, 10) != r.ID || !remote.Valid() || !repository.ValidBranch(r.Branch) {
		return ErrRegistry
	}
	return nil
}

type Registry struct {
	Projects map[string]Project
	Slugs    map[string]string
	Spaces   map[string]Space
}

// Reject aliases, non-string keys, duplicate keys and additional documents
// before decoding to typed data. Registry metadata can contain timestamps.
func validNode(n *yaml.Node, depth int) bool {
	if depth > 64 || n.Kind == yaml.AliasNode || n.Style&yaml.TaggedStyle != 0 {
		return false
	}
	if n.Kind == yaml.MappingNode {
		seen := map[string]bool{}
		for i := 0; i < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.ShortTag() != "!!str" || seen[k.Value] {
				return false
			}
			seen[k.Value] = true
		}
	}
	for _, c := range n.Content {
		if !validNode(c, depth+1) {
			return false
		}
	}
	return true
}

func decodeRegistry(raw []byte, out any) error {
	d := yaml.NewDecoder(bytes.NewReader(raw))
	var n yaml.Node
	if d.Decode(&n) != nil || !validNode(&n, 0) || d.Decode(&yaml.Node{}) != io.EOF {
		return ErrRegistry
	}
	d = yaml.NewDecoder(bytes.NewReader(raw))
	d.KnownFields(true)
	if d.Decode(out) != nil {
		return ErrRegistry
	}
	return nil
}

func unique(items []string) bool {
	seen := map[string]bool{}
	for _, v := range items {
		if strings.TrimSpace(v) == "" || seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}

// ReadRegistry takes the two registry blobs from one pinned manifest.
// knownProject checks Hub identity, not the current caller's visibility.
func ReadRegistry(projects, spaces []byte, knownProject func(string) bool) (*Registry, error) {
	var p struct {
		Snapshot string `yaml:"snapshot_at"`
		Coverage string
		Projects []Project
	}
	var s struct{ Spaces []Space }
	if knownProject == nil || decodeRegistry(projects, &p) != nil || decodeRegistry(spaces, &s) != nil || p.Projects == nil || s.Spaces == nil {
		return nil, ErrRegistry
	}
	r := &Registry{
		Projects: map[string]Project{}, Slugs: map[string]string{},
		Spaces: map[string]Space{},
	}
	for _, v := range s.Spaces {
		if !slugRE.MatchString(v.ID) || r.Spaces[v.ID].ID != "" || strings.TrimSpace(v.Name) == "" {
			return nil, ErrRegistry
		}
		r.Spaces[v.ID] = v
	}
	for _, v := range p.Projects {
		id, err := uuid.Parse(v.ID)
		if err != nil || id == uuid.Nil || id.String() != v.ID || !knownProject(v.ID) || !slugRE.MatchString(v.Slug) || r.Slugs[v.Slug] != "" || r.Projects[v.ID].ID != "" || !unique(v.Spaces) || !unique(v.Includes) {
			return nil, ErrRegistry
		}
		for _, space := range v.Spaces {
			if _, ok := r.Spaces[space]; !ok {
				return nil, ErrRegistry
			}
		}
		seen := map[string]bool{}
		for _, repo := range v.Repositories {
			key := repo.ID + repo.URL
			if key == "" || seen[key] {
				return nil, ErrRegistry
			}
			seen[key] = true
		}
		r.Projects[v.ID] = v
		r.Slugs[v.Slug] = v.ID
	}
	return r, nil
}

// ValidateIncludes runs after parsing the same commit's standard records.
// No expansion through another project's memberships or references.
func (r *Registry) ValidateIncludes(standardIDs map[string]bool) error {
	for _, p := range r.Projects {
		for _, id := range p.Includes {
			if !standardIDs[id] || strings.HasPrefix(id, "note:free-") {
				return ErrRegistry
			}
		}
	}
	return nil
}
