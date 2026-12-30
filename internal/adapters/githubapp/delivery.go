package githubapp

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type PRSource struct {
	Remote repository.Remote
	Number int64
}

func (s PRSource) URL() string {
	return fmt.Sprintf("https://github.com/%s/pull/%d", s.Remote.FullName, s.Number)
}

func ParsePR(link string, id int64) (PRSource, error) {
	name, n, ok := repository.ParsePullLink(link)
	s := PRSource{repository.Remote{ID: id, FullName: name}, n}
	if !ok || !s.Remote.Valid() {
		return PRSource{}, ErrInvalid
	}
	return s, nil
}

type RepoInfo struct {
	ID       int64
	FullName string `json:"full_name"`
	Branch   string `json:"default_branch"`
}
type pullRef struct {
	SHA  string
	Ref  string
	Repo RepoInfo
}
type Pull struct {
	ID                 int64
	Draft              bool
	Number             int64
	URL                string `json:"html_url"`
	State, Title, Body string
	Merged             bool
	MergedAt           *time.Time `json:"merged_at"`
	Updated            time.Time  `json:"updated_at"`
	SHA                string     `json:"merge_commit_sha"`
	Base, Head         pullRef
}

func (p Pull) Validate(s PRSource) error {
	if p.Number != s.Number || p.Base.Repo.ID != s.Remote.ID || !strings.EqualFold(p.Base.Repo.FullName, s.Remote.FullName) || !strings.EqualFold(s.URL(), p.URL) || p.Updated.IsZero() || p.State != "closed" && p.State != "open" || p.Merged != (p.MergedAt != nil) {
		return ErrInvalid
	}
	if p.Merged && (p.State != "closed" || p.MergedAt.IsZero() || !regexp.MustCompile("^[0-9a-f]{40}$").MatchString(p.SHA)) {
		return ErrInvalid
	}
	return nil
}

// Public reads never carry owner cookies or installation credentials.
func public(ctx context.Context, path string, out any) error {
	c := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, e := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/"+path, nil)
	if e != nil {
		return ErrInvalid
	}
	res, e := c.Do(r)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode == 429 || res.StatusCode == 403 && (res.Header.Get("Retry-After") != "" || res.Header.Get("X-RateLimit-Remaining") == "0") {
		return limited(res.Header, time.Now())
	}
	if res.StatusCode != 200 {
		return ErrDenied
	}
	return json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(out)
}
func LookupPublic(ctx context.Context, name string) (RepoInfo, error) {
	var info RepoInfo
	if !(repository.Remote{ID: 1, FullName: name}).Valid() {
		return info, ErrInvalid
	}
	if err := public(ctx, "repos/"+name, &info); err != nil {
		return info, err
	}
	if info.ID <= 0 || !strings.EqualFold(name, info.FullName) || !repository.ValidBranch(info.Branch) {
		return info, ErrInvalid
	}
	return info, nil
}
func (a *App) Selected(id int64) bool { return a != nil && a.selected[id] }
func (a *App) Lookup(ctx context.Context, id int64) (RepoInfo, error) {
	var info RepoInfo
	if !a.Selected(id) {
		return info, ErrDenied
	}
	if err := a.get(ctx, id, "repositories/"+strconv.FormatInt(id, 10), &info); err != nil {
		return info, err
	}
	if id != info.ID || !(repository.Remote{ID: id, FullName: info.FullName}).Valid() || !repository.ValidBranch(info.Branch) {
		return RepoInfo{}, ErrInvalid
	}
	return info, nil
}
func (a *App) ReadPull(ctx context.Context, s PRSource) (Pull, error) {
	return (repoReader{ctx: ctx, app: a, remote: s.Remote}).pull(s.Number)
}

func (r repoReader) pull(number int64) (Pull, error) {
	var p Pull
	if number < 1 {
		return p, ErrInvalid
	}
	if err := r.get("pull", fmt.Sprintf("/pulls/%d", number), &p); err != nil {
		return Pull{}, err
	}
	return p, p.Validate(PRSource{Remote: r.remote, Number: number})
}
