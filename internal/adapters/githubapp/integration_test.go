package githubapp

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/zxy920319/WuMode-Hub/internal/core/evidence"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

func TestIntegration(t *testing.T) {
	base, head, merge, mid, tip := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40), strings.Repeat("d", 40), strings.Repeat("e", 40)
	for _, method := range []string{"merge", "squash", "rebase"} {
		t.Run(method, func(t *testing.T) {
			scenario := ""
			a, _, _ := fake(t, func(r *http.Request) (*http.Response, error) {
				if scenario == "offline" {
					return nil, context.DeadlineExceeded
				}
				type obj = map[string]any
				send := func(x any) (*http.Response, error) { raw, _ := json.Marshal(x); return reply(200, string(raw)), nil }
				node := func(s string) obj { return obj{"sha": s} }
				switch strings.TrimPrefix(r.URL.Path, "/repos/team/renamed/") {
				case "/repositories/42":
					return reply(200, repoJSON), nil
				case "pulls/7":
					if scenario == "missing_PR" {
						return reply(404, "{}"), nil
					}
					h, branch, n := head, "parent/work", 7
					switch scenario {
					case "head":
						h = mid
					case "branch":
						branch = "main"
					case "pr":
						n = 9
					}
					repo := obj{"id": 42}
					return send(obj{"number": n, "state": "closed", "merged": scenario != "open", "merge_commit_sha": merge, "commits": 2, "base": obj{"ref": branch, "repo": repo}, "head": obj{"sha": h, "repo": repo}})
				case "commits/" + merge:
					parents := []obj{node(base)}
					if method == "merge" {
						parents = append(parents, node(head))
					}
					if method == "rebase" {
						parents = []obj{node(mid)}
					}
					if scenario == "parents" {
						parents = []obj{node(tip), node(mid)}
					}
					return send(obj{"sha": merge, "parents": parents})
				case "compare/" + base + "..." + merge:
					n := 2
					if scenario == "missing" {
						n = 1
					}
					return send(obj{"status": "ahead", "ahead_by": n, "behind_by": 0, "base_commit": node(base), "commits": []obj{{"sha": mid, "parents": []obj{node(base)}}, {"sha": merge, "parents": []obj{node(mid)}}}})
				case "git/ref/heads/parent/work":
					return send(obj{"ref": "refs/heads/parent/work", "object": obj{"type": "commit", "sha": tip}})
				case "compare/" + merge + "..." + tip:
					status := "ahead"
					if scenario == "diverged" {
						status = "diverged"
					}
					return send(obj{"status": status, "base_commit": node(merge), "ahead_by": 1, "behind_by": 0})
				}
				t.Fatal(r.URL.Path)
				return nil, nil
			})
			b := repository.Binding{ID: "binding", ProjectID: "project", Revision: 1, Branch: "main", Method: method, Remote: repository.Remote{ID: 42, FullName: "team/renamed"}}
			target, err := b.Resolve("parent/work")
			if err != nil {
				t.Fatal(err)
			}
			i := Integration{a, target, 7, head, base}
			s := evidence.Subject{ProjectID: b.ProjectID, RepositoryID: b.ID, ConfigurationRevision: 1, Ref: target.Ref(), Commit: head}
			cases := map[string]evidence.Outcome{"missing_PR": evidence.Unknown, "success": evidence.Pass, "offline": evidence.Unknown, "head": evidence.Fail, "pr": evidence.Fail, "open": evidence.Fail, "branch": evidence.Fail, "parents": evidence.Fail, "diverged": evidence.Fail}
			if method == "rebase" {
				cases["missing"] = evidence.Fail
			}
			for name, want := range cases {
				t.Run(name, func(t *testing.T) {
					scenario = name
					got, err := i.Verify(t.Context(), s, evidence.Integration)
					if err != nil || got.Observation.Outcome != want || got.Observation.Subject != s {
						t.Fatalf("%s got %v %v", name, got, err)
					}
				})
			}
			s.Commit = mid
			if _, err := i.Verify(t.Context(), s, evidence.Integration); err != evidence.ErrInvalid {
				t.Fatal("stale subject")
			}
		})
	}
}
