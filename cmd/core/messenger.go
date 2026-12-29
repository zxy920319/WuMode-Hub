package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/zxy920319/WuMode-Hub/internal/compat"
)

const messengerPath = "/app/messenger/"

func messengerRoute(r *http.Request) bool {
	if !strings.HasPrefix(r.URL.Path, messengerPath) || r.URL.RawQuery != "" {
		return false
	}
	switch r.Method + " " + strings.TrimPrefix(r.URL.Path, messengerPath) {
	case "GET push", "POST push", "GET changes", "GET active", "GET history", "GET preferences", "GET desktop", "POST preferences", "POST state":
		return true
	}
	return false
}

// Only called after owner authorization and, for mutations, the session CSRF check.
func serveMessenger(w http.ResponseWriter, r *http.Request) {
	if !messengerRoute(r) {
		w.WriteHeader(404)
		return
	}
	if compat.Getenv("WUMODE_MESSENGER_ENABLED") == "false" {
		w.Header().Set("X-WuMode-Messenger", "disabled")
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	var b []byte
	var err error
	if r.Method == "POST" {
		if !single(r, "Content-Type", "application/json") {
			w.WriteHeader(415)
			return
		}
		b, err = io.ReadAll(http.MaxBytesReader(w, r.Body, 32768))
		if err != nil || !json.Valid(b) {
			w.WriteHeader(400)
			return
		}
	}
	key, err := os.ReadFile("/run/messenger/owner")
	if err != nil || len(key) < 32 {
		w.WriteHeader(503)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, "http://127.0.0.1:8787/v1/"+strings.TrimPrefix(r.URL.Path, messengerPath), bytes.NewReader(b))
	if err != nil {
		w.WriteHeader(503)
		return
	}
	if r.URL.Path == messengerPath+"changes" {
		cursor := r.Header.Get("X-Messenger-Cursor")
		if len(cursor) > 64 {
			w.WriteHeader(400)
			return
		}
		req.Header.Set("X-Messenger-Cursor", cursor)
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(key)))
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		switch res.StatusCode {
		case 400, 409, 429:
			w.WriteHeader(res.StatusCode)
		default:
			w.WriteHeader(503)
		}
		return
	}
	const limit = 16 << 20
	payload, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(payload) > limit || !json.Valid(payload) {
		w.WriteHeader(502)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(payload)
}

// Board transactions remain authoritative during Messenger downtime.
// Bound concurrent invalidations and coalesce bursts without holding a DB lock.
var boardWake = make(chan struct{}, 1)

func boardCommitted() {
	select {
	case boardWake <- struct{}{}:
	default:
	}
}
func forwardBoards(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-boardWake:
		}
		if !sendBoardWake(ctx) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
				boardCommitted()
			}
		}
	}
}
func sendBoardWake(ctx context.Context) bool {
	key, err := os.ReadFile(producerFile)
	if err != nil {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://127.0.0.1:8787/v1/board", strings.NewReader("{}"))
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(key)))
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode == 200
}
