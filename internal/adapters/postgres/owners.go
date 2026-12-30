package postgres

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
)

// Owners binds a single server configuration to one workspace. Public
// session IDs are revocation handles, never credentials.
type Owners struct {
	Pool      *pgxpool.Pool
	Workspace uuid.UUID
}

func derivePassword(password string, salt []byte) ([]byte, error) {
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < 15 || len(password) > 1024 || strings.TrimSpace(password) == "" {
		return nil, authority.ErrUnknownCredential
	}
	return pbkdf2.Key(sha256.New, password, salt, 600000, 32)
}

// Bootstrap is an offline operation. Never replace an enrolled password or
// promote an agent. The workspace and first owner are created atomically.
func (s Owners) Bootstrap(ctx context.Context, password string) error {
	if s.Workspace == uuid.Nil {
		return errors.New("owner workspace required")
	}
	salt := make([]byte, 32)
	rand.Read(salt)
	hash, err := derivePassword(password, salt)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO workspaces(id) VALUES ($1) ON CONFLICT DO NOTHING", s.Workspace); err != nil {
			return err
		}
		q := New(tx)
		actor, err := q.ownerActor(ctx, s.Workspace)
		if errors.Is(err, pgx.ErrNoRows) {
			actor = uuid.New()
			_, err = q.CreateActor(ctx, CreateActorParams{WorkspaceID: s.Workspace, ID: actor, Role: "owner"})
		}
		if err != nil {
			return err
		}
		return q.createOwnerCredential(ctx, createOwnerCredentialParams{WorkspaceID: s.Workspace, ActorID: actor, Salt: salt, PasswordHash: hash})
	})
}

func sessionDigest(raw string) []byte {
	d := sha256.Sum256([]byte("wumode/owner/session/v1\x00" + raw))
	return d[:]
}

func (s Owners) Login(ctx context.Context, password string) (string, error) {
	q := New(s.Pool)
	c, err := q.ownerCredential(ctx, s.Workspace)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", authority.ErrUnknownCredential
	}
	if err != nil {
		return "", err
	}
	derived, err := derivePassword(password, c.Salt)
	if err != nil || !hmac.Equal(derived, c.PasswordHash) {
		return "", authority.ErrUnknownCredential
	}
	return s.OpenBrowserSession(ctx)
}

// OpenBrowserSession requires the caller to have verified the owner identity.
func (s Owners) OpenBrowserSession(ctx context.Context) (string, error) {
	q := New(s.Pool)
	b := make([]byte, 32)
	rand.Read(b)
	token := base64.RawURLEncoding.EncodeToString(b)
	_, err := q.openOwnerSession(ctx, openOwnerSessionParams{WorkspaceID: s.Workspace, ID: uuid.New(), Verifier: sessionDigest(token)})
	if err != nil {
		return "", err
	}
	return token, nil
}

// Resolve implements authority.Verifier and checks current database state
// on every request, including requests made after a server restart.
func (s Owners) Resolve(ctx context.Context, token string) (authority.Identity, error) {
	if len(token) != 43 {
		return authority.Identity{}, authority.ErrUnknownCredential
	}
	row, err := New(s.Pool).currentOwnerSession(ctx, currentOwnerSessionParams{WorkspaceID: s.Workspace, Verifier: sessionDigest(token)})
	if errors.Is(err, pgx.ErrNoRows) {
		return authority.Identity{}, authority.ErrUnknownCredential
	}
	if err != nil {
		return authority.Identity{}, err
	}
	return authority.Identity{Role: authority.Owner, WorkspaceID: s.Workspace.String(), ActorID: row.ActorID.String(), SessionID: row.ID.String(), ExpiresAt: row.ExpiresAt.Time}, nil
}

type BrowserSession struct {
	ID      uuid.UUID `json:"id"`
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
}

func (s Owners) Sessions(ctx context.Context) ([]BrowserSession, error) {
	rows, err := New(s.Pool).activeOwnerSessions(ctx, s.Workspace)
	if err != nil {
		return nil, err
	}
	sessions := make([]BrowserSession, 0, len(rows))
	for _, r := range rows {
		sessions = append(sessions, BrowserSession{r.ID, r.CreatedAt.Time.UTC(), r.ExpiresAt.Time.UTC()})
	}
	return sessions, nil
}

func (s Owners) Revoke(ctx context.Context, caller, target uuid.UUID) error {
	_, err := New(s.Pool).revokeOwnerSession(ctx, revokeOwnerSessionParams{WorkspaceID: s.Workspace, ID: target, CallerID: caller})
	return err
}
