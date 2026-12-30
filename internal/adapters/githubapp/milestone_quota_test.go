package githubapp

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

func usePublic(t *testing.T, read roundTrip) {
	t.Helper()
	old := http.DefaultTransport
	http.DefaultTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Fatal("credentials in public request")
		}
		return read(r)
	})
	t.Cleanup(func() { http.DefaultTransport = old })
}

func comparison(r *http.Request) *http.Response {
	_, commits, _ := strings.Cut(r.URL.Path, "/compare/")
	pair := strings.Split(commits, "...")
	return reply(200, fmt.Sprintf(`{"status":"ahead","base_commit":{"sha":%q},"behind_by":0}`, pair[0]))
}

// CLIENT-028 topology: seven direct merges, mixed work bases, one more
// candidate commit and one final PR. Count actual GETs at the transport.
func TestMilestoneSevenTickets(t *testing.T) {
	repo := repository.Remote{ID: 42, FullName: "team/renamed"}
	sha := func(n int) string { return fmt.Sprintf("%040x", n) }
	main, head, merge := sha(1), sha(9), sha(10)
	var tip string
	calls := 0
	pairs := map[string][2]string{merge: {main, head}}
	usePublic(t, func(r *http.Request) (*http.Response, error) {
		calls++
		path := strings.TrimPrefix(r.URL.Path, "/repos/team/renamed")
		switch {
		case path == "":
			return reply(200, repoJSON), nil
		case strings.HasPrefix(path, "/compare/"):
			return comparison(r), nil
		case strings.HasPrefix(path, "/git/commits/"):
			s := strings.TrimPrefix(path, "/git/commits/")
			p := pairs[s]
			return reply(200, fmt.Sprintf(`{"sha":%q,"parents":[{"sha":%q},{"sha":%q}]}`, s, p[0], p[1])), nil
		case strings.HasPrefix(path, "/git/ref/heads/"):
			name := strings.TrimPrefix(path, "/git/ref/heads/")
			s := tip
			if name == "main" && tip != merge {
				s = main
			}
			return reply(200, fmt.Sprintf(`{"ref":"refs/heads/%s","object":{"type":"commit","sha":%q}}`, name, s)), nil
		case path == "/pulls/50":
			return reply(200, fmt.Sprintf(`{"number":50,"html_url":"https://github.com/team/renamed/pull/50","state":"closed","merged":true,"merged_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","merge_commit_sha":%q,"base":{"ref":"main","repo":{"id":42,"full_name":"team/renamed"}},"head":{"ref":"ms/dev","sha":%q,"repo":{"id":42}}}`, merge, head)), nil
		}
		t.Fatal("unexpected endpoint")
		return nil, ErrInvalid
	})
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	run := func(reuse bool) [3]int {
		var q MilestoneQuota
		begin := func() *MilestoneCheck {
			c, err := q.Begin(t.Context(), nil, "client", 1, repo)
			must(err)
			if !reuse {
				c.reader.check = nil
			}
			return c
		}
		calls = 0
		contributions := map[string]string{}
		for i, b := range []int{1, 1, 1, 2, 1, 3, 1} {
			base, before, source, after := sha(b), sha(i+1), sha(i+20), sha(i+2)
			pairs[after] = [2]string{before, source}
			tip = after
			c := begin()
			must(c.Ancestor(sha(100), base))
			must(c.VerifyIntegration("feature", "ms/dev", base, source, before, after, 0))
			contributions[strconv.Itoa(i)] = after
		}
		integrated := calls
		tip = head
		if reuse {
			c := begin()
			for _, branch := range []string{"ms/dev", "main"} {
				_, err := c.BranchHead(branch)
				must(err)
			}
			_, err := c.Contributions(main, head, contributions)
			must(err)
		} else {
			reader := repoReader{ctx: t.Context(), remote: repo}
			for _, branch := range []string{"ms/dev", "main"} {
				_, err := reader.branchHead(branch)
				must(err)
			}
			must(reader.ancestor(main, head))
			for _, s := range contributions {
				must(reader.ancestor(s, head))
			}
		}
		candidate := calls - integrated
		tip = merge
		final := begin()
		must(final.VerifyIntegration("ms/dev", "main", main, head, main, merge, 50))
		if reuse && !errors.Is(final.VerifyIntegration("ms/dev", "main", main, head, sha(11), merge, 50), ErrInvalid) {
			t.Fatal("cached parent mismatch accepted")
		}
		return [3]int{integrated, candidate, calls - integrated - candidate}
	}
	before, after := run(false), run(true)
	t.Log("integration/candidate/delivery", before, after)
	if before != [3]int{41, 10, 4} || after != [3]int{29, 4, 4} {
		t.Fatal(before, after)
	}
}

func TestMilestoneQuotaScopeAndRevocation(t *testing.T) {
	var q MilestoneQuota
	repo := repository.Remote{ID: 42, FullName: "team/renamed"}
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	revoked := false
	app, _, _ := fake(t, func(r *http.Request) (*http.Response, error) {
		if revoked {
			return reply(403, "denied"), nil
		}
		if strings.Contains(r.URL.Path, "/compare/") {
			return comparison(r), nil
		}
		return reply(200, repoJSON), nil
	})
	usePublic(t, func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Path, "/compare/") {
			return comparison(r), nil
		}
		if r.URL.Path == "/repos/team/other" {
			return reply(200, `{"id":93,"full_name":"team/other"}`), nil
		}
		return reply(200, repoJSON), nil
	})
	test := func(app *App, remote repository.Remote, rev uint64, auth string, want int) {
		t.Helper()
		c, err := q.Begin(t.Context(), app, "p", rev, remote)
		if err != nil || c.Auth != auth || c.Ancestor(a, b) != nil || c.Requests["compare"] != want {
			t.Fatal(err, c.Auth, c.Requests)
		}
	}
	test(app, repo, 1, "installation", 1)
	test(app, repo, 1, "installation", 0)
	test(nil, repo, 1, "public_no_app", 1)
	test(app, repository.Remote{ID: 93, FullName: "team/other"}, 1, "public_unselected", 1)
	test(app, repo, 2, "installation", 1)
	revoked = true
	if _, err := q.Begin(t.Context(), app, "p", 1, repo); !errors.Is(err, ErrDenied) {
		t.Fatal("revocation", err)
	}
	revoked = false
	test(app, repo, 1, "installation", 1)
}

func TestMilestoneCooldown(t *testing.T) {
	for _, code := range []int{403, 429} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			now := time.Now()
			q := MilestoneQuota{now: func() time.Time { return now }}
			repo := repository.Remote{ID: 42, FullName: "team/renamed"}
			calls := 0
			a, b, s := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)
			usePublic(t, func(r *http.Request) (*http.Response, error) {
				calls++
				if calls == 3 {
					res := reply(code, "private")
					if code == 403 {
						res.Header.Set("X-RateLimit-Remaining", "0")
						res.Header.Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Unix()+37, 10))
					} else {
						res.Header.Set("Retry-After", "37")
					}
					return res, nil
				}
				if strings.Contains(r.URL.Path, "/compare/") {
					return comparison(r), nil
				}
				return reply(200, repoJSON), nil
			})
			c, err := q.Begin(t.Context(), nil, "p", 1, repo)
			if err != nil || c.Ancestor(a, b) != nil {
				t.Fatal("preflight", err)
			}
			var limit RateLimit
			if !errors.As(c.Ancestor(s, b), &limit) || limit.Seconds < 36 || limit.Seconds > 37 {
				t.Fatal(limit)
			}
			now = now.Add(10 * time.Second)
			if _, err = q.Begin(t.Context(), nil, "other", 1, repository.Remote{ID: 93, FullName: "team/other"}); !errors.As(err, &limit) || limit.Seconds > 27 || calls != 3 {
				t.Fatal("shared cooldown", err, calls)
			}
			app, _, _ := fake(t, func(*http.Request) (*http.Response, error) { return reply(200, repoJSON), nil })
			if _, err = q.Begin(t.Context(), app, "p", 1, repo); err != nil {
				t.Fatal("blocked independent installation", err)
			}
			now = now.Add(28 * time.Second)
			c, err = q.Begin(t.Context(), nil, "p", 1, repo)
			if err != nil || c.Ancestor(a, b) != nil || c.Ancestor(s, b) != nil || calls != 5 {
				t.Fatal("resume", err, calls)
			}
		})
	}
}
