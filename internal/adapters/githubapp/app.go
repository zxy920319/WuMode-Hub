// Package githubapp keeps App read-only. Ticket status publication requires
// a distinct TicketWriter and never shares an installation credential.
package githubapp

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/go-github/v93/github"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

var (
	ErrDenied      = errors.New("GITHUB_ACCESS_DENIED")
	ErrLimited     = errors.New("GITHUB_RATE_LIMITED")
	ErrUnavailable = errors.New("GITHUB_UNAVAILABLE")
	ErrInvalid     = errors.New("GITHUB_INVALID_RESPONSE")
)

type App struct {
	clientID     string
	installation int64
	signer       crypto.Signer
	selected     map[int64]bool
	transport    http.RoundTripper
	now          func() time.Time
	mu           sync.Mutex
	tokens       map[int64]credential
}
type credential struct {
	raw     string
	expires time.Time
}

func (*App) String() string   { return "[GitHub App]" }
func (*App) GoString() string { return "[GitHub App]" }

func New(clientID string, installation int64, signer crypto.Signer, selected []int64) (*App, error) {
	if clientID == "" || installation <= 0 || signer == nil || len(selected) == 0 {
		return nil, ErrDenied
	}
	pub, ok := signer.Public().(*rsa.PublicKey)
	if !ok || pub == nil || pub.N == nil || pub.N.BitLen() < 2048 {
		return nil, ErrDenied
	}
	a := &App{clientID: clientID, installation: installation, signer: signer, now: time.Now, transport: http.DefaultTransport, selected: map[int64]bool{}, tokens: map[int64]credential{}}
	for _, id := range selected {
		if id <= 0 {
			return nil, ErrDenied
		}
		a.selected[id] = true
	}
	return a, nil
}

func (a *App) jwt() (string, error) {
	now := a.now()
	claims, _ := json.Marshal(map[string]any{"iss": a.clientID, "iat": now.Add(-time.Minute).Unix(), "exp": now.Add(8 * time.Minute).Unix()})
	encode := base64.RawURLEncoding.EncodeToString
	data := encode([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + encode(claims)
	hash := sha256.Sum256([]byte(data))
	signature, err := a.signer.Sign(rand.Reader, hash[:], crypto.SHA256)
	if err != nil {
		return "", ErrDenied
	}
	return data + "." + encode(signature), nil
}

func (a *App) client(token string) (*github.Client, error) {
	return github.NewClient(github.WithHTTPClient(&http.Client{Transport: a.transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}), github.WithAuthToken(token))
}

// Retain only a validated delay, never raw provider headers or error bodies.
type RateLimit struct{ Seconds int64 }

func (RateLimit) Error() string { return ErrLimited.Error() }
func (RateLimit) Unwrap() error { return ErrLimited }

func limited(h http.Header, now time.Time) error {
	const maxDelay = 86400
	if seconds, err := strconv.ParseInt(h.Get("Retry-After"), 10, 64); err == nil && seconds > 0 && seconds <= maxDelay {
		return RateLimit{seconds}
	}
	if reset, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil && h.Get("X-RateLimit-Remaining") == "0" && reset > now.Unix() && reset <= now.Unix()+maxDelay {
		return RateLimit{reset - now.Unix()}
	}
	return ErrLimited
}

// Never propagate provider messages, request URLs, headers or transport errors.
func classify(response *github.Response, err error) error {
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	if response == nil || response.Response == nil {
		return ErrUnavailable
	}
	switch response.StatusCode {
	case 429:
		return limited(response.Header, time.Now())
	case 403:
		if response.Header.Get("X-RateLimit-Remaining") == "0" || response.Header.Get("Retry-After") != "" {
			return limited(response.Header, time.Now())
		}
		return ErrDenied
	case 401, 404:
		return ErrDenied
	}
	if err != nil || response.StatusCode < 200 || response.StatusCode >= 300 {
		return ErrUnavailable
	}
	return nil
}

func (a *App) token(ctx context.Context, id int64) (credential, error) {
	if !a.selected[id] {
		return credential{}, ErrDenied
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if token := a.tokens[id]; token.expires.After(a.now().Add(time.Minute)) {
		return token, nil
	}
	delete(a.tokens, id)
	jwt, err := a.jwt()
	if err != nil {
		return credential{}, err
	}
	permissions := map[string]string{"metadata": "read", "contents": "read", "pull_requests": "read", "checks": "read", "statuses": "read"}
	token, err := a.exchange(ctx, id, jwt, permissions)
	if err == nil {
		a.tokens[id] = token
	}
	return token, err
}

func (a *App) exchange(ctx context.Context, id int64, jwt string, permissions map[string]string) (credential, error) {
	client, err := a.client(jwt)
	if err != nil {
		return credential{}, ErrInvalid
	}
	req, err := client.NewRequest(ctx, "POST", fmt.Sprintf("app/installations/%d/access_tokens", a.installation), map[string]any{"repository_ids": []int64{id}, "permissions": permissions})
	if err != nil {
		return credential{}, ErrInvalid
	}
	// Keep the permission map open to detect unexpected capability names.
	var data struct {
		Token        string            `json:"token"`
		Expires      time.Time         `json:"expires_at"`
		Permissions  map[string]string `json:"permissions"`
		Repositories []struct {
			ID int64 `json:"id"`
		} `json:"repositories"`
	}
	res, err := client.Do(req, &data)
	if err = classify(res, err); err != nil {
		return credential{}, err
	}
	if data.Token == "" || strings.ContainsAny(data.Token, " \r\n\t") || !data.Expires.After(a.now().Add(time.Minute)) || len(data.Repositories) != 1 || data.Repositories[0].ID != id || len(data.Permissions) != len(permissions) {
		return credential{}, ErrDenied
	}
	for k := range permissions {
		if data.Permissions[k] != permissions[k] {
			return credential{}, ErrDenied
		}
	}
	return credential{data.Token, data.Expires}, nil
}

// get is intentionally unexported. Public methods build all paths from typed
// identifiers. Disable redirects, including repository rename redirects.
func (a *App) get(ctx context.Context, id int64, path string, out any) error {
	token, err := a.token(ctx, id)
	if err != nil {
		return err
	}
	client, err := a.client(token.raw)
	if err != nil {
		return ErrInvalid
	}
	req, err := client.NewRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return ErrInvalid
	}
	res, err := client.Do(req, out)
	if res != nil && res.StatusCode == 401 {
		a.mu.Lock()
		if a.tokens[id] == token {
			delete(a.tokens, id)
		}
		a.mu.Unlock()
	}
	return classify(res, err)
}

func (a *App) Repository(ctx context.Context, id int64) (repository.Remote, error) {
	var data github.Repository
	if err := a.get(ctx, id, "repositories/"+strconv.FormatInt(id, 10), &data); err != nil {
		return repository.Remote{}, err
	}
	r := repository.Remote{ID: data.GetID(), FullName: data.GetFullName()}
	if r.ID != id || !r.Valid() || r.CheckURL(data.GetCloneURL()) != nil {
		return repository.Remote{}, repository.ErrMismatch
	}
	return r, nil
}
