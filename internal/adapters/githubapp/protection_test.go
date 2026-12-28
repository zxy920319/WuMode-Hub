package githubapp

import (
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
	"net/http"
	"testing"
)

func TestReadProtection(t *testing.T) {
	for _, tc := range []struct {
		branch, rules string
		want          Protection
	}{
		{`{"name":"main","protected":false}`, "", Protection{"off", "off"}},
		{`{"name":"main","protected":true}`, `[{"type":"pull_request"},{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"wumode/ticket-v1","integration_id":12}]}}]`, Protection{"active", "mismatch"}},
		{`{"name":"main","protected":true}`, `[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"wumode/ticket-v1","integration_id":34}]}}]`, Protection{"unknown", "configured"}},
		{`{"name":"main","protected":true}`, "", Protection{"unknown", "unknown"}},
	} {
		a, _, _ := fake(t, func(r *http.Request) (*http.Response, error) {
			if r.Method != "GET" {
				t.Fatal("unexpected write")
			}
			switch r.URL.Path {
			case "/repositories/42":
				return reply(200, `{"id":42,"full_name":"team/demo","default_branch":"main"}`), nil
			case "/repos/team/demo/branches/main":
				return reply(200, tc.branch), nil
			case "/repos/team/demo/rules/branches/main":
				if tc.rules != "" {
					return reply(200, tc.rules), nil
				}
			}
			return reply(403, "{}"), nil
		})
		base := a.transport
		a.transport = roundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Method == "GET" && r.URL.Path == "/app" && r.URL.Host == "api.github.com" {
				return reply(200, `{"id":34}`), nil
			}
			return base.RoundTrip(r)
		})
		if got := a.Protection(t.Context(), repository.Remote{ID: 42, FullName: "team/demo"}, "main"); got != tc.want {
			t.Fatalf("%v want %v", got, tc.want)
		}
	}
}
