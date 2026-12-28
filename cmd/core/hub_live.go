package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
)

// Dedicated LISTEN connections must never exhaust the HTTP pool. Excess
// tabs keep using HTTP until a slot becomes available.
func (s *ownerServer) hubStream(w http.ResponseWriter, r *http.Request, token string) {
	defer s.liveTabs.Add(-1)
	if s.liveTabs.Add(1) > 16 {
		http.Error(w, "busy", 503)
		return
	}
	up := websocket.Upgrader{Subprotocols: []string{"wumode.due.v1"}, CheckOrigin: func(r *http.Request) bool { return single(r, "Origin", s.origin) }}
	ws, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	ws.SetReadLimit(64)
	ws.SetReadDeadline(time.Now().Add(45 * time.Second))
	ws.SetPongHandler(func(string) error { return ws.SetReadDeadline(time.Now().Add(45 * time.Second)) })
	go func() { defer cancel(); _, _, _ = ws.ReadMessage() }()
	db, err := pgx.ConnectConfig(ctx, s.store.Pool.Config().ConnConfig.Copy())
	if err != nil {
		return
	}
	defer db.Close(context.Background())
	if _, err = db.Exec(ctx, "LISTEN wumode_live"); err != nil {
		return
	}
	if _, err = db.Exec(ctx, "LISTEN witchup_live"); err != nil {
		return
	}
	workspace := s.store.Workspace.String()
	send := func(domain string) bool {
		event, err := authority.CheckEvent(ctx, s.store, ownerAudit{}, token, authority.Operation{WorkspaceID: workspace, Scope: authority.OwnerOnly}, time.Now())
		if err != nil || event.Decision != authority.Allowed {
			return false
		}
		ws.SetWriteDeadline(time.Now().Add(4 * time.Second))
		if domain == "ping" {
			return ws.WriteMessage(websocket.PingMessage, nil) == nil
		}
		return ws.WriteMessage(websocket.TextMessage, []byte(domain)) == nil
	}
	// Reconcile after LISTEN is active to close the subscribe/read race.
	if !send("sync") {
		return
	}
	deadline := time.Now().Add(15 * time.Second)
	for ctx.Err() == nil {
		if !time.Now().Before(deadline) {
			if !send("ping") {
				return
			}
			deadline = time.Now().Add(15 * time.Second)
		}
		wait, stop := context.WithDeadline(ctx, deadline)
		n, err := db.WaitForNotification(wait)
		stop()
		if errors.Is(err, context.DeadlineExceeded) {
			continue
		}
		if err != nil {
			return
		}
		id, domain, ok := strings.Cut(n.Payload, ":")
		if !ok || id != workspace {
			continue
		}
		// Old clients still receive the generic invalidation. The canonical
		// channel includes every board event, including calendar-only edits.
		if ws.Subprotocol() != "" {
			if n.Channel == "witchup_live" && domain == "board" {
				continue
			}
			if strings.HasPrefix(domain, "due:") {
				if !send(domain) {
					return
				}
				continue
			}
		}
		switch domain {
		case "board", "calendar", "projects", "vault", "assistant", "activity":
			if !send(domain) {
				return
			}
		}
	}
}
