package memorydir

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRecoverDirectoryIntent(t *testing.T) {
	for _, cut := range []string{"before", "half", "after", "conflict"} {
		t.Run(cut, func(t *testing.T) {
			dir := library(t)
			ctx := t.Context()
			must := func(e error) {
				t.Helper()
				if e != nil {
					t.Fatal(e)
				}
			}
			s, e := Scan(ctx, dir)
			must(e)
			next, e := s.Candidate(map[string][]byte{"data/projects/alpha/project.md": []byte("# alpha"), "registry/projects.yaml": []byte("projects: []\n")})
			must(e)
			plan, e := s.Stage(dir, next)
			must(e)
			if cut == "half" || cut == "after" {
				c := plan.Changes[0]
				must(os.Rename(filepath.Join(dir, c.Temp), filepath.Join(dir, c.Path)))
			}
			if cut == "after" {
				must(plan.Apply(ctx, dir))
			}
			if cut == "conflict" {
				c := plan.Changes[1]
				must(os.WriteFile(filepath.Join(dir, c.Path), []byte("external"), 0600))
				if !errors.Is(plan.Apply(ctx, dir), ErrConflict) {
					t.Fatal("external edit")
				}
				for _, change := range plan.Changes {
					_, e = os.Stat(filepath.Join(dir, change.Temp))
					must(e)
				}
				b, e := os.ReadFile(filepath.Join(dir, c.Path))
				must(e)
				if string(b) != "external" {
					t.Fatal("overwritten")
				}
				return
			}
			must(plan.Apply(ctx, dir))
			must(plan.Apply(ctx, dir))
			finished, e := Scan(ctx, dir)
			must(e)
			if finished.Commit() != next.Commit() {
				t.Fatal("partial recovery")
			}
		})
	}
}
