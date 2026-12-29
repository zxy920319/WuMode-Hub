package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/zxy920319/WuMode-Hub/internal/compat"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
)

// Only opaque invalidations cross the socket. Each read of actual content
// still requires a new authenticated owner request.
func (s *ownerServer) noticeStream(w http.ResponseWriter, r *http.Request, token string) {
	if compat.Getenv("WUMODE_MESSENGER_ENABLED") == "false" {
		w.Header().Set("X-WuMode-Messenger", "disabled")
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	client := http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	streamNotices(w, r, s.origin, func(ctx context.Context, cursor string) (string, error) {
		key, err := os.ReadFile("/run/messenger/owner")
		if err != nil || len(key) < 32 {
			return "", io.ErrUnexpectedEOF
		}
		next, err := noticeCursor(ctx, &client, string(key), cursor)
		if err != nil || len(next) != 64 {
			return "", io.ErrUnexpectedEOF
		}
		event, err := authority.CheckEvent(ctx, s.store, ownerAudit{}, token, authority.Operation{WorkspaceID: s.store.Workspace.String(), Scope: authority.OwnerOnly}, time.Now())
		if err != nil || event.Decision != authority.Allowed {
			return "", io.ErrUnexpectedEOF
		}
		return next, nil
	})
}

func streamNotices(w http.ResponseWriter, r *http.Request, origin string, read func(context.Context, string) (string, error)) {
	up := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return single(r, "Origin", origin) }}
	conn, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	conn.SetReadLimit(64)
	go func() { defer cancel(); _, _, _ = conn.ReadMessage() }()
	var cursor string
	for ctx.Err() == nil {
		next, err := read(ctx, cursor)
		if err != nil || len(next) != 64 {
			return
		}
		conn.SetWriteDeadline(time.Now().Add(4 * time.Second))
		if cursor == "" || cursor[32:] != next[32:] {
			if conn.WriteMessage(websocket.TextMessage, []byte("refresh")) != nil {
				return
			}
		} else if conn.WriteMessage(websocket.PingMessage, nil) != nil {
			return
		}
		cursor = next
	}
}

func noticeCursor(ctx context.Context, client *http.Client, key, cursor string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:8787/v1/changes", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(key))
	req.Header.Set("X-Messenger-Cursor", cursor)
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", io.ErrUnexpectedEOF
	}
	var v struct{ Board, Notices string }
	if err = json.NewDecoder(io.LimitReader(res.Body, 512)).Decode(&v); err != nil {
		return "", err
	}
	if len(v.Board) != 32 || len(v.Notices) != 32 || strings.Trim(v.Board+v.Notices, "0123456789abcdef") != "" {
		return "", io.ErrUnexpectedEOF
	}
	return v.Board + v.Notices, nil
}
