package githubapp

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestMemoryPinned(t *testing.T) {
	commit, tree := strings.Repeat("a", 40), strings.Repeat("b", 40)
	const blob = "ce013625030ba8dba906f756967f9e9ca394464a" // hello plus LF
	const base = "/repos/team/renamed/git/"
	const doc = "data/projects/demo/project.md"
	tip := commit
	var failure string
	reads := 0
	a, _, _ := fake(t, func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/repositories/42":
			return reply(200, repoJSON), nil
		case base + "ref/heads/main":
			return reply(200, fmt.Sprintf(`{"ref":"refs/heads/main","object":{"type":"commit","sha":"%s"}}`, tip)), nil
		case base + "commits/" + commit:
			if failure == "missing" {
				return reply(404, "{}"), nil
			}
			return reply(200, fmt.Sprintf(`{"sha":"%s","tree":{"sha":"%s"}}`, commit, tree)), nil
		case base + "trees/" + tree:
			if r.URL.Query().Get("recursive") != "1" {
				t.Fatal("missing recursive flag")
			}
			if failure == "limit" {
				return reply(429, "{}"), nil
			}
			if failure == "denied" {
				return reply(403, "{}"), nil
			}
			names := []string{doc, "registry/projects.yaml", "registry/spaces.yaml", "standard/example.md", "data/file.svg"}
			if failure == "registry" {
				names = names[:2]
			}
			if failure == "path" {
				names = append(names, "data/../secret.md")
			}
			if failure == "duplicate" {
				names = append(names, doc)
			}
			entries := []string{`{"path":"data/link.md","mode":"120000","type":"blob"}`}
			for _, name := range names {
				entries = append(entries, fmt.Sprintf(`{"path":"%s","mode":"100644","type":"blob","size":6,"sha":"%s"}`, name, blob))
			}
			return reply(200, fmt.Sprintf(`{"sha":"%s","truncated":%t,"tree":[%s]}`, tree, failure == "short", strings.Join(entries, ","))), nil
		case base + "blobs/" + blob:
			reads++
			if failure == "gone" {
				return reply(404, "{}"), nil
			}
			content := "aGVsbG8K"
			if failure == "corrupt" {
				content = "aGVsbG9B"
			}
			return reply(200, fmt.Sprintf(`{"sha":"%s","encoding":"base64","size":6,"content":"%s"}`, blob, content)), nil
		default:
			t.Fatalf("unexpected request %s", r.URL.Path)
			return nil, nil
		}
	})
	ctx := t.Context()
	head, paths, e := a.DocumentPaths(ctx, MemorySource{42, "main"})
	if e != nil || head != commit || !slices.Equal(paths, []string{doc, "standard/example.md"}) || reads != 0 {
		t.Fatal(paths, e)
	}
	pin, err := a.MemoryTip(ctx, MemorySource{42, "main"})
	if err != nil || pin != commit {
		t.Fatal(pin, err)
	}
	tip = strings.Repeat("c", 40)
	s, err := a.OpenMemoryTree(ctx, 42, pin)
	if err != nil || s.Commit() != commit || !slices.Equal(s.Paths(), []string{doc, "registry/projects.yaml", "registry/spaces.yaml"}) {
		t.Fatal(err)
	}
	if id, ok := s.BlobID(doc); !ok || id != blob {
		t.Fatal("blob lookup")
	}
	for _, name := range []string{"data/link.md", "standard/example.md", "../secret", doc} {
		if data, err := s.Read(ctx, name, 5); err == nil || data != nil {
			t.Fatal(name)
		}
	}
	if reads != 0 {
		t.Fatal("unnecessary blob fetch")
	}
	data, err := s.Read(ctx, doc, 6)
	if err != nil || string(data) != "hello\n" {
		t.Fatal(err)
	}
	for _, failure = range []string{"gone", "corrupt"} {
		if data, err := s.Read(ctx, doc, 6); err == nil || data != nil {
			t.Fatal(failure)
		}
	}
	for mode, want := range map[string]error{"short": ErrInvalid, "missing": ErrDenied, "limit": ErrLimited, "denied": ErrDenied, "registry": ErrInvalid, "path": ErrInvalid, "duplicate": ErrInvalid} {
		failure = mode
		if result, err := a.OpenMemoryTree(ctx, 42, pin); result != nil || err != want {
			t.Errorf("%s: %v", mode, err)
		}
	}
}

func TestMemoryConfig(t *testing.T) {
	a := &App{selected: map[int64]bool{42: true}}
	if _, err := a.ConfigureMemory(43, "main"); err != ErrDenied {
		t.Fatal(err)
	}
	if _, err := a.ConfigureMemory(42, "../bad"); err != ErrInvalid {
		t.Fatal(err)
	}
	if s, err := a.ConfigureMemory(42, "docs/main"); err != nil || s.RepositoryID != 42 || s.Branch != "docs/main" {
		t.Fatal(s, err)
	}
}
