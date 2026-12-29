package main

import (
	"io"
	"net/http"
	"strings"
)

type integrationFixture struct {
	calls  int
	reject bool
	second bool
}

func (f *integrationFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	f.calls++
	path := r.URL.Path
	var body string
	switch {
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
	case strings.HasPrefix(path, "/repos/team/result/compare/"):
		r.URL.Path = strings.Replace(path, "team/result", "team/demo", 1)
		return mergeFixture{}.RoundTrip(r)
	default:
		return nil, io.ErrUnexpectedEOF
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
}
