package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/skip2/go-qrcode"
)

type recoveryLinks struct {
	mu    sync.Mutex
	items map[string]mobileLink
}
type mobileLink struct {
	project uuid.UUID
	expires time.Time
}

// Invalidate all outstanding codes on process restart. Neither links nor
// exported files can restore a session, grant or credential.
func (l *recoveryLinks) issue(p uuid.UUID, now time.Time) (string, time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.items == nil {
		l.items = make(map[string]mobileLink)
	}
	for key, row := range l.items {
		if !row.expires.After(now) || row.project == p {
			delete(l.items, key)
		}
	}
	if len(l.items) >= 128 {
		return "", time.Time{}
	}
	var raw [32]byte
	rand.Read(raw[:])
	code := base64.RawURLEncoding.EncodeToString(raw[:])
	until := now.Add(5 * time.Minute)
	l.items[code] = mobileLink{p, until}
	return code, until
}
func (l *recoveryLinks) lookup(code string, now time.Time, consume bool) (uuid.UUID, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	row, ok := l.items[code]
	if !ok || !row.expires.After(now) {
		delete(l.items, code)
		return uuid.Nil, false
	}
	if consume {
		delete(l.items, code)
	}
	return row.project, true
}
func (s *ownerServer) mobileRecovery(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action, Code string
		Project      uuid.UUID
	}
	if !readBody(w, r, &in) {
		w.WriteHeader(400)
		return
	}
	p := in.Project
	switch in.Action {
	case "issue":
		if p == uuid.Nil || in.Code != "" {
			w.WriteHeader(400)
			return
		}
	case "inspect", "consume":
		var ok bool
		if p != uuid.Nil || len(in.Code) != 43 {
			w.WriteHeader(400)
			return
		}
		p, ok = s.mobileLinks.lookup(in.Code, time.Now(), false)
		if !ok {
			w.WriteHeader(410)
			return
		}
	default:
		w.WriteHeader(400)
		return
	}
	var name string
	var devices []string
	err := s.store.Pool.QueryRow(r.Context(), `SELECT name,ARRAY(
 SELECT d.label FROM execution_devices d WHERE d.workspace_id=$1 AND d.revoked_at IS NULL
 AND EXISTS(SELECT FROM collaboration_sessions s JOIN agent_grants g ON (g.workspace_id,g.project_id,g.session_id)=(s.workspace_id,s.project_id,s.id)
 JOIN actors a ON a.workspace_id=s.workspace_id AND a.id=s.actor_id
 WHERE s.workspace_id=d.workspace_id AND s.device_id=d.id AND s.project_id=$2 AND NOT a.disabled
 AND g.revoked_at IS NULL AND g.expires_at>now() AND (g.codex_device OR s.ended_at IS NULL))
 ORDER BY d.label,d.id)
 FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived`, s.store.Workspace, p).Scan(&name, &devices)
	if err == pgx.ErrNoRows {
		w.WriteHeader(404)
		return
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	result := map[string]any{"project": p, "name": name, "origin": s.origin, "devices": devices, "workspace": s.store.Workspace}
	if signer, ok := s.keys.(originSigner); ok {
		if key, err := signer.InstancePublic(s.store.Workspace); err == nil {
			sum := sha256.Sum256(key)
			result["fingerprint"] = hex.EncodeToString(sum[:])
		}
	}
	if in.Action == "issue" {
		code, until := s.mobileLinks.issue(p, time.Now())
		if code == "" {
			w.WriteHeader(429)
			return
		}
		link := s.origin + "/owner/#move=" + code
		image, err := qrcode.Encode(link, qrcode.Medium, 384)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		result["link"], result["expires"], result["qr"] = link, until, image
	}
	if in.Action == "consume" {
		if id, ok := s.mobileLinks.lookup(in.Code, time.Now(), true); !ok || id != p {
			w.WriteHeader(410)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}
