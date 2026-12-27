package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewPatch(t *testing.T) {
	dir := t.TempDir()
	const id = "11111111-1111-4111-8111-111111111111"
	write := func(name, value string) {
		path := filepath.Join(dir, name)
		if os.MkdirAll(filepath.Dir(path), 0700) != nil || os.WriteFile(path, []byte(value), 0600) != nil {
			t.Fatal("setup")
		}
	}
	write("registry/projects.yaml", "projects:\n- project_id: "+id+"\n  slug: demo\n  repositories:\n  - {repository_id: \"4242\", name: example/demo, branch: main}\n")
	write("registry/spaces.yaml", "spaces: []")
	const file = "data/projects/demo/CHANGELOG.md"
	const page = `{"context":{"project_id":"11111111-1111-4111-8111-111111111111","items":[{"key":"change:github-4242-pr-17","archive":"ready","merge":{"repository_id":4242,"repository":"example/demo","pr":17,"url":"https://github.com/example/demo/pull/17","sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","merged_at":"2026-01-02T23:59:00Z","target":"main","summary":"合并验证。"}}]}}`
	write(file, "# Human note\n")
	var b bytes.Buffer
	if err := build(dir, id, strings.NewReader(page+"\n"+page), &b); err != nil {
		t.Fatal(err)
	}
	apply := func() error {
		c := exec.Command("git", "apply", "--whitespace=nowarn", "-")
		c.Dir = dir
		c.Stdin = bytes.NewReader(b.Bytes())
		return c.Run()
	}
	write(file, "# Changed by owner\n")
	if apply() == nil {
		t.Fatal("overwrote concurrent edit")
	}
	write(file, "# Human note\n")
	if err := apply(); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, file))
	got = bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n"))
	if !bytes.HasPrefix(got, []byte("# Human note\n")) || bytes.Count(got, []byte("change:github-")) != 1 {
		t.Fatalf("content %q", got)
	}
	b.Reset()
	if build(dir, id, strings.NewReader(page), &b) != nil || b.Len() != 0 {
		t.Fatal("repeated page")
	}
	if build(dir, id, strings.NewReader(strings.Replace(page, "11111111", "22222222", 1)), &b) == nil {
		t.Fatal("wrong project")
	}
}
