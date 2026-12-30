package main

import (
	"io"
	"net/http"
	"strings"
)

type integrationFixture struct {
	chain              map[string][2]string
	tip                string
	calls, pulls       int
	merged, wrong      bool
	reject             bool
	second             bool
	candidate, limited bool
}

func (f *integrationFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	f.calls++
	path := r.URL.Path
	if f.limited && strings.Contains(path, "/git/ref/") {
		return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": []string{"2"}}, Body: io.NopCloser(strings.NewReader("private provider details"))}, nil
	}
	extra := strings.HasPrefix(path, "/repos/team/tool/")
	if extra || path == "/repos/team/tool" {
		path = strings.Replace(path, "team/tool", "team/result", 1)
	}
	var body string
	switch {
	case f.tip != "" && path == "/repos/team/result/git/ref/heads/ms/early":
		body = `{"ref":"refs/heads/ms/early","object":{"type":"commit","sha":"` + f.tip + `"}}`
	case f.chain[strings.TrimPrefix(path, "/repos/team/result/git/commits/")][0] != "":
		sha := strings.TrimPrefix(path, "/repos/team/result/git/commits/")
		parents := f.chain[sha]
		body = `{"sha":"` + sha + `","parents":[{"sha":"` + parents[0] + `"},{"sha":"` + parents[1] + `"}]}`
	case path == "/repos/team/result/git/ref/heads/main":
		tip := "b"
		if f.merged {
			tip = "1"
		}
		body = `{"ref":"refs/heads/main","object":{"type":"commit","sha":"` + strings.Repeat(tip, 40) + `"}}`
	case path == "/repos/team/result/git/commits/"+strings.Repeat("1", 40):
		body = `{"sha":"` + strings.Repeat("1", 40) + `","parents":[{"sha":"` + strings.Repeat("b", 40) + `"},{"sha":"` + strings.Repeat("f", 40) + `"}]}`
	case path == "/repos/team/result/pulls/51":
		f.pulls++
		target := "main"
		if f.wrong {
			target = "other"
		}
		body = `{"number":51,"html_url":"https://github.com/team/result/pull/51","state":"closed","merged":true,"merged_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","merge_commit_sha":"` + strings.Repeat("1", 40) + `","base":{"ref":"` + target + `","repo":{"id":42,"full_name":"team/result"}},"head":{"ref":"ms/dev","sha":"` + strings.Repeat("f", 40) + `","repo":{"id":42}}}`
	case path == "/repos/team/result":
		body = `{"id":42,"full_name":"team/result"}`
	case path == "/repos/team/result/git/commits/"+strings.Repeat("d", 40):
		second := "c"
		if f.reject {
			second = "a"
		}
		body = `{"sha":"` + strings.Repeat("d", 40) + `","parents":[{"sha":"` + strings.Repeat("b", 40) + `"},{"sha":"` + strings.Repeat(second, 40) + `"}]}`
	case path == "/repos/team/result/git/commits/"+strings.Repeat("f", 40):
		second := "e"
		if f.reject {
			second = "a"
		}
		body = `{"sha":"` + strings.Repeat("f", 40) + `","parents":[{"sha":"` + strings.Repeat("d", 40) + `"},{"sha":"` + strings.Repeat(second, 40) + `"}]}`
	case path == "/repos/team/result/git/ref/heads/ms/dev":
		body = `{"ref":"refs/heads/ms/dev","object":{"type":"commit","sha":"` + strings.Repeat("d", 40) + `"}}`
		if f.second {
			body = strings.ReplaceAll(body, strings.Repeat("d", 40), strings.Repeat("f", 40))
		}
		if f.candidate {
			body = strings.ReplaceAll(body, strings.Repeat("f", 40), strings.Repeat("9", 40))
		}
	case strings.HasPrefix(path, "/repos/team/result/compare/"):
		if f.reject && f.candidate && strings.Contains(path, strings.Repeat("f", 40)+"...") {
			body = `{"status":"diverged","base_commit":{"sha":"` + strings.Repeat("f", 40) + `"},"behind_by":1}`
			break
		}
		r.URL.Path = strings.Replace(path, "team/result", "team/demo", 1)
		return mergeFixture{rejectChild: f.reject}.RoundTrip(r)
	default:
		return nil, io.ErrUnexpectedEOF
	}
	if f.tip != "" {
		body = strings.NewReplacer("ms/dev", "ms/early", strings.Repeat("1", 40), strings.Repeat("7", 40), strings.Repeat("f", 40), strings.Repeat("8", 40)).Replace(body)
	}
	if extra || r.URL.Path == "/repos/team/tool" {
		body = strings.NewReplacer("team/result", "team/tool", `"id":42`, `"id":93`).Replace(body)
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
}
