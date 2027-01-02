package memorydir

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
)

func library(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, area := range []string{"registry", "data/projects/alpha", "data/.git"} {
		if err := os.MkdirAll(filepath.Join(dir, area), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"projects", "spaces"} {
		if err := os.WriteFile(filepath.Join(dir, "registry", name+".yaml"), []byte(name+": []"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestImmutableDirectory(t *testing.T) {
	dir := library(t)
	scan := func() *Snapshot {
		t.Helper()
		s, err := Scan(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	empty := scan()
	write("data/.git/hidden.md", "ignored")
	write("data/projects/alpha/.tmp.md", "ignored")
	if scan().Commit() != empty.Commit() {
		t.Fatal("temporary file indexed")
	}
	name := "data/projects/alpha/文件.md"
	write(name, "raw\r\n")
	first := scan()
	write(name, "raw\n")
	second := scan()
	if first.Commit() == second.Commit() || !strings.HasPrefix(first.Commit(), "dir:") {
		t.Fatal("raw content digest")
	}
	b, err := first.Read(t.Context(), name, 10)
	if err != nil || string(b) != "raw\r\n" {
		t.Fatal("capture changed")
	}
	b[0] = 0
	b, _ = first.Read(t.Context(), name, 10)
	if b[0] != 'r' {
		t.Fatal("mutable read")
	}
	if _, err = first.Read(t.Context(), "../registry/projects.yaml", 100); err == nil {
		t.Fatal("traversal")
	}
	if err = os.Rename(filepath.Join(dir, name), filepath.Join(dir, "data/projects/alpha/new.md")); err != nil {
		t.Fatal(err)
	}
	if scan().Commit() == second.Commit() {
		t.Fatal("move not detected")
	}
	if err = os.Remove(filepath.Join(dir, "registry/projects.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err = Scan(t.Context(), dir); err == nil || !strings.Contains(err.Error(), "registry/projects.yaml") {
		t.Fatal(err)
	}
}
func TestRejectLink(t *testing.T) {
	dir := library(t)
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "data", "outside")); err != nil {
		t.Skip(err)
	}
	if _, err := Scan(t.Context(), filepath.Join(dir, "data", "outside")); err == nil {
		t.Fatal("linked root accepted")
	}
	if _, err := Scan(t.Context(), dir); err == nil {
		t.Fatal("link accepted")
	}
}
func TestDirectoryLimit(t *testing.T) {
	dir := library(t)
	f, err := os.Create(filepath.Join(dir, "data/projects/alpha", "big.md"))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(knowledge.CorpusLimit); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = Scan(t.Context(), dir); !errors.Is(err, knowledge.ErrCorpusBudget) {
		t.Fatal(err)
	}
}
