package milestonegit

import (
	"github.com/google/uuid"
	"os"
	"path/filepath"
	"testing"
)

func TestSerialIntegration(t *testing.T) {
	dir := t.TempDir()
	l := local{t.Context(), dir}
	run := func(work local, args ...string) string {
		t.Helper()
		v, err := work.git("", args...)
		if err != nil {
			t.Fatal(args, err)
		}
		return v
	}
	run(l, "init", "-b", "main")
	run(l, "config", "user.email", "integration@example.invalid")
	run(l, "config", "user.name", "integration")
	run(l, "commit", "--allow-empty", "-m", "base")
	base := run(l, "rev-parse", "HEAD")
	remote := filepath.Join(t.TempDir(), "remote.git")
	run(l, "init", "--bare", remote)
	run(l, "remote", "add", "origin", remote)
	run(l, "push", "origin", "HEAD:refs/heads/ms/test")
	task := func(name, path string) Request {
		work := local{t.Context(), filepath.Join(t.TempDir(), name)}
		run(l, "worktree", "add", "-b", name, work.dir, base)
		if err := os.WriteFile(filepath.Join(work.dir, path), []byte(name+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		run(work, "add", path)
		run(work, "commit", "-m", name)
		return Request{Repository: Repository{Repository: "team/result", GitHubID: 42, Branch: "ms/test", TargetBranch: "main", Protection: "direct", BaseCommit: base}, TicketID: uuid.New(), WorkBranch: name, Revision: 1, Merge: &MergeRequest{ResultID: uuid.New(), Base: base, Source: run(work, "rev-parse", "HEAD"), Paths: []string{path}, Before: base}}
	}
	a, b, c := task("one", "file"), task("two", "docs"), task("three", "file")
	a.Protection = "pr"
	if _, err := l.integrate(a); err == nil {
		t.Fatal("bypassed PR")
	}
	a.Protection = "direct"
	a.Merge.Paths = []string{"wrong"}
	if _, err := l.integrate(a); err == nil {
		t.Fatal("wrong scope")
	}
	a.Merge.Paths = []string{"file"}
	first, err := l.integrate(a)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.integrate(b); err == nil {
		t.Fatal("racing target accepted")
	}
	b.Merge.Before = first.Head
	second, err := l.integrate(b)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := l.integrate(a)
	if err != nil || *replay.Integration != *first.Integration || replay.Head != second.Head {
		t.Fatal("replayed merge", err)
	}
	c.Merge.Before = second.Head
	if _, err = l.integrate(c); err == nil {
		t.Fatal("conflict accepted")
	}
	tip, err := l.remoteHead("ms/test")
	if err != nil || tip != second.Head || run(l, "rev-parse", "three") != c.Merge.Source {
		t.Fatal("lost work")
	}
	for _, item := range []Request{a, b} {
		run(l, "merge-base", "--is-ancestor", item.Merge.Source, tip)
	}
	if run(l, "rev-list", "--count", "--merges", tip) != "2" {
		t.Fatal("unexpected extra merge")
	}
}
