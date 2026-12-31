package knowledge

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

// Manifest contains regular files from one immutable commit. Filtering links
// and submodules is the source adapter's responsibility.
type Manifest interface {
	Commit() string
	Paths() []string
	BlobID(string) (string, bool)
	Read(context.Context, string, int64) ([]byte, error)
}

type Corpus struct {
	Commit    string
	Registry  *Registry
	Documents map[string]Document
	Blobs     map[string]string
}

var changeLine = regexp.MustCompile(`^- ([0-9]{4}-[0-9]{2}-[0-9]{2}) \[([^\]]+)#([1-9][0-9]*)\]\(([^ )]+)\) (.+) <!-- (change:github-([1-9][0-9]*)-pr-([1-9][0-9]*)) ([^ ]+) -->$`)

func changes(project Project, name, raw string) ([]Document, error) {
	if !utf8.ValidString(raw) || strings.ContainsAny(raw, "\x00\r") {
		return nil, ErrDocument
	}
	var out []Document
	for i, line := range strings.Split(raw, "\n") {
		m := changeLine.FindStringSubmatch(line)
		if m == nil {
			if strings.Contains(line, "change:github-") {
				return nil, fmt.Errorf("%w at line %d", ErrDocument, i+1)
			}
			continue // headings and human annotations
		}
		when, err := time.Parse(time.RFC3339, m[9])
		if err != nil || when.UTC().Format("2006-01-02") != m[1] || !repository.ValidFullName(m[2]) || m[3] != m[8] || m[4] != "https://github.com/"+m[2]+"/pull/"+m[3] || strings.TrimSpace(m[5]) == "" {
			return nil, fmt.Errorf("%w at line %d", ErrDocument, i+1)
		}
		bound := false
		for _, repo := range project.Repositories {
			if repo.ID == m[7] {
				bound = true
			}
		}
		if !bound {
			return nil, fmt.Errorf("%w at line %d", ErrRegistry, i+1)
		}
		out = append(out, Document{ID: m[6], Type: "change", Title: m[5], Scope: "repository", RepositoryID: m[7], ProjectID: project.ID, Path: name, Markdown: line, Body: line, BodyLine: i + 1, Metadata: map[string]any{"merged_at": m[9], "pr": m[3], "url": m[4], "repository": m[2]}})
	}
	return out, nil
}

func corpusMarkdown(name string) bool {
	return strings.HasPrefix(name, "data/") && strings.HasSuffix(name, ".md") && path.Base(name) != "index.md"
}

// LoadCorpus returns no candidate unless the entire manifest validates.
// A shared byte budget bounds raw input; the caller sets it for its host.
func LoadCorpus(ctx context.Context, tree Manifest, known func(string) bool, budget int64) (*Corpus, error) {
	read := func(name string) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		data, err := tree.Read(ctx, name, budget)
		if err != nil {
			return "", err
		}
		if int64(len(data)) > budget {
			return "", ErrDocument
		}
		budget -= int64(len(data))
		return string(data), nil
	}
	projects, err := read("registry/projects.yaml")
	if err != nil {
		return nil, err
	}
	spaces, err := read("registry/spaces.yaml")
	if err != nil {
		return nil, err
	}
	r, err := ReadRegistry([]byte(projects), []byte(spaces), known)
	if err != nil {
		return nil, err
	}
	c := &Corpus{tree.Commit(), r, map[string]Document{}, map[string]string{}}
	standard := map[string]bool{}
	for _, name := range tree.Paths() {
		if !corpusMarkdown(name) {
			continue
		}
		raw, err := read(name)
		if err != nil {
			return nil, err
		}
		blob, ok := tree.BlobID(name)
		if !ok {
			return nil, ErrDocument
		}
		c.Blobs[name] = blob
		var docs []Document
		parts := strings.Split(name, "/")
		if len(parts) == 4 && parts[1] == "projects" && parts[3] == "CHANGELOG.md" {
			p, exists := r.Projects[r.Slugs[parts[2]]]
			if !exists {
				return nil, ErrRegistry
			}
			docs, err = changes(p, name, raw)
		} else {
			var d Document
			d, err = r.ParseDocument(name, raw)
			if errors.Is(err, ErrSkip) {
				continue
			}
			docs = []Document{d}
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		for _, d := range docs {
			if prev, exists := c.Documents[d.ID]; exists {
				if d.Type == "change" && d.Path == prev.Path && d.Markdown == prev.Markdown {
					continue
				}
				return nil, fmt.Errorf("%w: duplicate ID in %s and %s", ErrDocument, prev.Path, name)
			}
			c.Documents[d.ID] = d
			if !d.Free && d.Type != "change" {
				standard[d.ID] = true
			}
		}
	}
	for id := range r.Projects {
		if _, ok := c.Documents["project:"+id]; !ok {
			return nil, fmt.Errorf("%w: missing project entry %s", ErrRegistry, id)
		}
	}
	if err := r.ValidateIncludes(standard); err != nil {
		return nil, err
	}
	return c, nil
}
