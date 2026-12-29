package milestonegit

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestLocalPreparation(t *testing.T) {
	dir := t.TempDir()
	l := local{t.Context(), dir}
	git := func(args ...string) string {
		t.Helper()
		out, err := l.git("", args...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return out
	}
	git("init", "-b", "main")
	git("config", "user.email", "test@example.invalid")
	git("config", "user.name", "test")
	git("commit", "--allow-empty", "-m", "base")
	bare := filepath.Join(t.TempDir(), "remote.git")
	git("init", "--bare", bare)
	git("remote", "add", "origin", bare)
	git("push", "origin", "main")
	r := Request{MilestoneID: uuid.New(), Repository: Repository{GitHubID: 42, Repository: "owner/repo", Branch: "ms/shared", TargetBranch: "main", Protection: "direct"}}
	if _, err := Prepare(t.Context(), dir, r); err == nil {
		t.Fatal("unbound repository accepted")
	}
	count := 0
	create := func(oid string) error {
		count++
		git("push", "origin", oid+":refs/heads/"+r.Branch)
		return errors.New("lost response")
	}
	if _, err := l.prepare(r, create); err == nil {
		t.Fatal("missing error")
	}
	b, err := l.prepare(r, create)
	if err != nil || count != 1 || b.BaseCommit != git("rev-parse", "HEAD") {
		t.Fatal(b, err, count)
	}
	other := r
	other.MilestoneID = uuid.New()
	if _, err = l.prepare(other, create); err == nil {
		t.Fatal("conflicting branch reused")
	}
	other.Branch = "foreign"
	git("push", "origin", "main:refs/heads/foreign")
	if _, err = l.prepare(other, create); err == nil {
		t.Fatal("foreign branch reused")
	}
	r.Repository = b.Repository
	r.Revision = 1
	r.TicketID, r.WorkBranch, r.Checkout = uuid.New(), "feature/a", filepath.Join(t.TempDir(), "a")
	a, err := l.prepare(r, nil)
	if err != nil || a.Head != b.BaseCommit {
		t.Fatal(a, err)
	}
	if _, err = l.prepare(r, nil); err != nil {
		t.Fatal(err)
	}
	git("commit", "--allow-empty", "-m", "advance")
	git("push", "origin", "main:refs/heads/ms/shared")
	second := r
	second.TicketID, second.WorkBranch, second.Checkout = uuid.New(), "feature/b", filepath.Join(t.TempDir(), "b")
	c, err := l.prepare(second, nil)
	if err != nil || c.Head == a.Head || c.Head != git("rev-parse", "HEAD") {
		t.Fatal(c, err)
	}
	occupied := second
	occupied.TicketID, occupied.WorkBranch = uuid.New(), "feature/bad"
	if _, err = l.prepare(occupied, nil); err == nil {
		t.Fatal("reused occupied checkout")
	}
	if err = os.WriteFile(filepath.Join(c.Checkout, "dirty"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = l.prepare(second, nil); err == nil {
		t.Fatal("dirty checkout accepted")
	}
}
