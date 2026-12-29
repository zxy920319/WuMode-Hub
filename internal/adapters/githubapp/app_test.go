package githubapp

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (r roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return r(req) }
func reply(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

const repoJSON = `{"id":42,"full_name":"team/renamed","clone_url":"https://github.com/team/renamed.git"}`

func fake(t *testing.T, read roundTrip) (*App, *time.Time, *int) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	a, err := New("test-app", 123, key, []int64{42})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	a.now = func() time.Time { return now }
	calls := 0
	a.transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.Scheme != "https" || req.URL.Host != "api.github.com" {
			t.Fatal("non-GitHub request")
		}
		if req.Method == "POST" {
			calls++
			if req.URL.Path != "/app/installations/123/access_tokens" {
				t.Fatal("write to GitHub")
			}
			parts := strings.Split(strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer "), ".")
			if len(parts) != 3 {
				t.Fatal("no JWT")
			}
			digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
			sig, err := base64.RawURLEncoding.DecodeString(parts[2])
			if err != nil || rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], sig) != nil {
				t.Fatal("JWT signature")
			}
			var input struct {
				IDs         []int64           `json:"repository_ids"`
				Permissions map[string]string `json:"permissions"`
			}
			if json.NewDecoder(req.Body).Decode(&input) != nil || len(input.IDs) != 1 || input.IDs[0] != 42 || len(input.Permissions) != 5 {
				t.Fatal("unexpected installation grant")
			}
			for _, level := range input.Permissions {
				if level != "read" {
					t.Fatal("write capability")
				}
			}
			body, _ := json.Marshal(map[string]any{"token": "temporary-secret", "expires_at": now.Add(time.Hour), "repositories": []map[string]int{{"id": 42}}, "permissions": input.Permissions})
			return reply(201, string(body)), nil
		}
		if req.Method != "GET" || req.Header.Get("Authorization") != "Bearer temporary-secret" {
			t.Fatal("invalid repository operation")
		}
		return read(req)
	})
	return a, &now, &calls
}

func TestReadOnlyApp(t *testing.T) {
	a, now, count := fake(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/repositories/42" {
			t.Fatal("unexpected path")
		}
		return reply(200, repoJSON), nil
	})
	if _, err := a.Repository(t.Context(), 8); err != ErrDenied || *count != 0 {
		t.Fatal("unselected repository")
	}
	for i := range 3 {
		if i == 2 {
			*now = now.Add(time.Hour)
		}
		got, err := a.Repository(t.Context(), 42)
		if err != nil || got.FullName != "team/renamed" {
			t.Fatal(got, err)
		}
	}
	if *count != 2 {
		t.Fatal("token refresh", *count)
	}
	if strings.Contains(fmt.Sprintf("%+v %#v", a, a), "temporary-secret") {
		t.Fatal("secret in diagnostics")
	}
}

func TestLimitedDelay(t *testing.T) {
	for _, tc := range []struct {
		retry, remaining, reset string
		want                    int64
	}{
		{"", "0", "160", 60},
		{"37", "0", "160", 37},
		{"", "1", "160", 0},
		{"-1", "0", "100", 0},
		{"private", "0", "9223372036854775807", 0},
	} {
		h := http.Header{}
		h.Set("Retry-After", tc.retry)
		h.Set("X-RateLimit-Remaining", tc.remaining)
		h.Set("X-RateLimit-Reset", tc.reset)
		err := limited(h, time.Unix(100, 0))
		var delay RateLimit
		if !errors.Is(err, ErrLimited) || errors.As(err, &delay) != (tc.want > 0) || delay.Seconds != tc.want {
			t.Errorf("unexpected delay for %+v", tc)
		}
	}
}

func TestProviderFailures(t *testing.T) {
	for _, tc := range []struct {
		code int
		want error
	}{{401, ErrDenied}, {403, ErrLimited}, {429, ErrLimited}, {500, ErrUnavailable}, {302, ErrUnavailable}, {200, repository.ErrMismatch}, {0, ErrUnavailable}} {
		a, _, _ := fake(t, func(r *http.Request) (*http.Response, error) {
			if tc.code == 0 {
				return nil, errors.New("temporary-secret")
			}
			resp := reply(tc.code, `{"id":13,"message":"temporary-secret"}`)
			resp.Header.Set("X-RateLimit-Remaining", "0")
			if tc.code == 302 {
				resp.Header.Set("Location", "https://example.org/")
			}
			return resp, nil
		})
		if _, err := a.Repository(t.Context(), 42); err != tc.want {
			t.Fatal(tc.code, err)
		}
	}
}

func TestRefuseExcessAccess(t *testing.T) {
	for _, bad := range []string{"write", "extra", "expired", "other"} {
		a, now, _ := fake(t, func(*http.Request) (*http.Response, error) { t.Fatal("used invalid grant"); return nil, nil })
		base := a.transport
		a.transport = roundTrip(func(r *http.Request) (*http.Response, error) {
			res, err := base.RoundTrip(r)
			if err != nil {
				return nil, err
			}
			var obj map[string]any
			if err = json.NewDecoder(res.Body).Decode(&obj); err != nil {
				t.Fatal(err)
			}
			switch bad {
			case "write":
				obj["permissions"].(map[string]any)["contents"] = "write"
			case "extra":
				obj["permissions"].(map[string]any)["admin"] = "read"
			case "other":
				obj["repositories"] = []map[string]int{{"id": 42}, {"id": 99}}
			case "expired":
				obj["expires_at"] = *now
			}
			body, _ := json.Marshal(obj)
			return reply(201, string(body)), nil
		})
		if _, err := a.Repository(t.Context(), 42); err != ErrDenied {
			t.Fatal(bad, err)
		}
	}
}
