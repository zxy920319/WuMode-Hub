package knowledge

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"go.yaml.in/yaml/v3"
)

var ErrDocument = errors.New("invalid Memory document")
var ErrSkip = errors.New("not an indexable Markdown document")

type Document struct {
	ID, Type, Title, Scope, ProjectID, SpaceID, RepositoryID, ComponentID string
	Path, Markdown, Body                                                  string
	BodyLine                                                              int
	Metadata                                                              map[string]any
	Free                                                                  bool
}

func firstHeading(body string) string {
	data := []byte(body)
	tree := goldmark.DefaultParser().Parse(text.NewReader(data))
	for node := tree.FirstChild(); node != nil; node = node.NextSibling() {
		if h, ok := node.(*ast.Heading); ok && h.Level == 1 {
			return strings.TrimSpace(string(h.Lines().Value(data)))
		}
	}
	return ""
}

func freeID(project, name string) string {
	var buf bytes.Buffer
	e := json.NewEncoder(&buf)
	e.SetEscapeHTML(false)
	_ = e.Encode([]string{project, name})
	return fmt.Sprintf("note:free-%x", sha256.Sum256(bytes.TrimSuffix(buf.Bytes(), []byte("\n"))))
}

func normalizeScalars(n *yaml.Node) {
	// yaml.v3 resolves plain timestamps as time.Time. The Memory YAML 1.2
	// JSON-compatible model keeps the original scalar and its UTC offset.
	if n.ShortTag() == "!!timestamp" {
		n.Tag = "!!str"
	}
	for _, child := range n.Content {
		normalizeScalars(child)
	}
}

// front reports the first body line in the original file, including the YAML delimiters.
func front(raw string) (map[string]any, string, int, error) {
	if !strings.HasPrefix(raw, "---\n") {
		return nil, raw, 1, nil
	}
	if strings.HasPrefix(raw, "---\n---\n") {
		return nil, raw[8:], 3, nil
	}
	header, body, ok := strings.Cut(raw[4:], "\n---\n")
	if !ok {
		if strings.HasSuffix(raw, "\n---") {
			header = strings.TrimSuffix(raw[4:], "\n---")
			body = ""
		} else if strings.Contains("\n"+raw[4:], "\nschema_version:") && strings.Contains("\n"+raw[4:], "\nid:") {
			return nil, "", 0, ErrDocument
		} else {
			return nil, raw, 1, nil
		}
	}
	var n yaml.Node
	if yaml.Unmarshal([]byte(header), &n) != nil || !validNode(&n, 0) {
		return nil, "", 0, ErrDocument
	}
	normalizeScalars(&n)
	var meta map[string]any
	if n.Kind != 0 && n.Decode(&meta) != nil {
		return nil, "", 0, ErrDocument
	}
	if _, err := json.Marshal(meta); err != nil {
		return nil, "", 0, ErrDocument
	}
	return meta, body, strings.Count(header, "\n") + 4, nil
}

func field(m map[string]any, k string) string { v, _ := m[k].(string); return v }

func (r *Registry) ParseDocument(name, raw string) (Document, error) {
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00") {
		return Document{}, ErrDocument
	}
	if !strings.HasSuffix(name, ".md") || path.Base(name) == "index.md" {
		return Document{}, ErrSkip
	}
	parts := strings.Split(name, "/")
	if len(parts) < 3 || parts[0] != "data" {
		return Document{}, ErrSkip
	}
	d := Document{Path: name, Markdown: raw}
	var project Project
	entry := false
	switch parts[1] {
	case "global":
		d.Scope = "global"
	case "spaces":
		space := parts[2]
		if len(parts) < 4 || r.Spaces[space].ID == "" {
			return Document{}, ErrDocument
		}
		d.Scope = "space"
		d.SpaceID = space
	case "projects":
		if len(parts) < 4 || r.Slugs[parts[2]] == "" {
			return Document{}, ErrDocument
		}
		project = r.Projects[r.Slugs[parts[2]]]
		d.Scope = "project"
		d.ProjectID = project.ID
		entry = len(parts) == 4 && parts[3] == "project.md"
		if len(parts) == 4 && parts[3] == "CHANGELOG.md" {
			return Document{}, ErrSkip
		}
	default:
		return Document{}, ErrSkip
	}
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
		return Document{}, ErrDocument
	}
	m, body, line, err := front(strings.ReplaceAll(raw, "\r\n", "\n"))
	if err != nil {
		return Document{}, err
	}
	d.Body, d.BodyLine = body, line
	d.Title = firstHeading(body)
	_, schema := m["schema_version"]
	_, id := m["id"]
	if !entry && !(schema && id) {
		if d.Scope != "project" {
			return Document{}, ErrSkip
		}
		d.Free = true
		d.Type = "note"
		d.ID = freeID(d.ProjectID, name)
		if d.Title == "" {
			d.Title = path.Base(name)
		}
		return d, nil
	}
	if strings.ContainsRune(raw, '\r') || field(m, "schema_version") != "1.0" || d.Title == "" || d.Title != field(m, "title") {
		return Document{}, ErrDocument
	}
	revision, _ := m["revision"].(int)
	source, _ := m["source"].(map[string]any)
	if _, err = time.Parse(time.RFC3339, field(m, "updated_at")); err != nil || revision < 1 || strings.TrimSpace(field(source, "system")) == "" || strings.TrimSpace(field(source, "ref")) == "" {
		return Document{}, ErrDocument
	}
	d.ID, d.Type = field(m, "id"), field(m, "type")
	switch d.Type {
	case "project":
		if !entry || d.ID != "project:"+d.ProjectID {
			return Document{}, ErrDocument
		}
	case "spec", "instruction", "decision", "knowledge", "reference", "note":
		suffix, ok := strings.CutPrefix(d.ID, d.Type+":")
		if entry || !ok || strings.TrimSpace(suffix) == "" || strings.HasPrefix(d.ID, "note:free-") {
			return Document{}, ErrDocument
		}
	default:
		return Document{}, ErrDocument
	}
	scope := field(m, "scope")
	if d.Scope == "project" {
		switch scope {
		case "project":
		case "repository":
			d.RepositoryID = field(m, "repository_id")
			found := false
			for _, repo := range project.Repositories {
				if repo.ID != "" && repo.ID == d.RepositoryID {
					found = true
				}
			}
			if !found {
				return Document{}, ErrDocument
			}
		case "component":
			d.ComponentID = field(m, "component_id")
			if strings.TrimSpace(d.ComponentID) == "" {
				return Document{}, ErrDocument
			}
		default:
			return Document{}, ErrDocument
		}
		d.Scope = scope
	} else if d.Scope != scope {
		return Document{}, ErrDocument
	}
	for key, want := range map[string]string{"project_id": d.ProjectID, "space_id": d.SpaceID, "repository_id": d.RepositoryID, "component_id": d.ComponentID} {
		value, present := m[key]
		if present != (want != "") || present && value != want {
			return Document{}, ErrDocument
		}
	}
	d.Metadata = m
	return d, nil
}
