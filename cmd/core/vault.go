package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"net/http"
	"strings"
	"time"
)

const vaultPath = "/api/vault/v1/"

func vaultNative(path string) bool { return path == vaultPath+"pair" || path == vaultPath+"sync" }
func secretVault() string {
	var bytes [32]byte
	rand.Read(bytes[:])
	return base64.RawURLEncoding.EncodeToString(bytes[:])
}
func vaultHash(s string) []byte { h := sha256.Sum256([]byte(s)); return h[:] }
func vaultJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(data)
}

type vaultDevice struct {
	Device                 uuid.UUID
	Project                *uuid.UUID
	Codex, Online, Revoked bool
	Business               bool
	Seen                   *time.Time
}

func (s *ownerServer) vaultOwner(w http.ResponseWriter, r *http.Request, owner uuid.UUID) {
	ctx, pool, ws := r.Context(), s.store.Pool, s.store.Workspace
	if r.Method == "GET" {
		rows, err := pool.Query(ctx, `SELECT device,project_id,codex,COALESCE(seen>now()-interval '15 seconds',false) AND NOT revoked,revoked,seen, EXISTS(SELECT FROM business_access b WHERE b.workspace_id=$1 AND b.device=d.device AND b.revoked_at IS NULL) FROM vault_pairs d WHERE workspace_id=$1 AND owner_id=$2 AND token_hash IS NOT NULL ORDER BY device`, ws, owner)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		defer rows.Close()
		devices := []vaultDevice{}
		for rows.Next() {
			var d vaultDevice
			if rows.Scan(&d.Device, &d.Project, &d.Codex, &d.Online, &d.Revoked, &d.Seen, &d.Business) != nil {
				w.WriteHeader(503)
				return
			}
			devices = append(devices, d)
		}
		if rows.Err() != nil {
			w.WriteHeader(503)
			return
		}
		vaultJSON(w, devices)
		return
	}
	var in struct {
		Action           string
		Device           uuid.UUID
		Request, Project uuid.UUID
	}
	if !readBody(w, r, &in) || in.Device == uuid.Nil {
		w.WriteHeader(400)
		return
	}
	switch in.Action {
	case "approve_request", "deny_request":
		tx, err := pool.Begin(ctx)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		defer tx.Rollback(ctx)
		state := "denied"
		if in.Action == "approve_request" {
			state = "approved"
		}
		tag, err := tx.Exec(ctx, `UPDATE vault_proposals SET state=$5 WHERE workspace_id=$1 AND id=$2 AND device=$3 AND project_id=$4 AND expires>now() AND state='pending' AND EXISTS(SELECT 1 FROM projects WHERE workspace_id=$1 AND id=$4 AND NOT archived)`, ws, in.Request, in.Device, in.Project, state)
		if err != nil || tag.RowsAffected() != 1 {
			w.WriteHeader(409)
			return
		}
		reply := map[string]string{"state": state}
		if state == "approved" {
			code := secretVault()
			tag, err = tx.Exec(ctx, `INSERT INTO vault_pairs(workspace_id,owner_id,device,code_hash,expires) VALUES($1,$2,$3,$4,now()+interval '5 minutes') ON CONFLICT DO NOTHING`, ws, owner, in.Device, vaultHash(code))
			if err != nil || tag.RowsAffected() != 1 {
				w.WriteHeader(409)
				return
			}
			reply["code"] = code
		}
		if tx.Commit(ctx) != nil {
			w.WriteHeader(503)
			return
		}
		vaultJSON(w, reply)
	case "pair":
		code := secretVault()
		tag, err := pool.Exec(ctx, `INSERT INTO vault_pairs(workspace_id,owner_id,device,code_hash,expires) VALUES($1,$2,$3,$4,now()+interval '5 minutes') ON CONFLICT(workspace_id,device) DO UPDATE SET code_hash=excluded.code_hash, expires=excluded.expires WHERE vault_pairs.owner_id=excluded.owner_id AND vault_pairs.token_hash IS NULL`, ws, owner, in.Device, vaultHash(code))
		if err != nil || tag.RowsAffected() != 1 {
			w.WriteHeader(409)
			return
		}
		vaultJSON(w, map[string]string{"code": code})
	case "revoke":
		tag, err := pool.Exec(ctx, `UPDATE vault_pairs SET revoked=true,code_hash=NULL WHERE workspace_id=$1 AND owner_id=$2 AND device=$3`, ws, owner, in.Device)
		if err != nil || tag.RowsAffected() != 1 {
			w.WriteHeader(409)
			return
		}
		vaultJSON(w, true)
	default:
		w.WriteHeader(400)
	}
}
func (s *ownerServer) vaultClient(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || len(r.Cookies()) != 0 || len(r.Header.Values("Origin")) != 0 {
		w.WriteHeader(400)
		return
	}
	ctx, pool, ws := r.Context(), s.store.Pool, s.store.Workspace
	if r.URL.Path == vaultPath+"pair" {
		var in struct {
			Device uuid.UUID
			Code   string
		}
		if !readBody(w, r, &in) || len(in.Code) != 43 || len(r.Header.Values("Authorization")) != 0 {
			w.WriteHeader(400)
			return
		}
		token := secretVault()
		tag, err := pool.Exec(ctx, `UPDATE vault_pairs SET token_hash=$4,code_hash=NULL WHERE workspace_id=$1 AND device=$2 AND code_hash=$3 AND expires>now() AND NOT revoked AND token_hash IS NULL`, ws, in.Device, vaultHash(in.Code), vaultHash(token))
		if err != nil {
			w.WriteHeader(503)
			return
		}
		if tag.RowsAffected() != 1 {
			w.WriteHeader(401)
			return
		}
		vaultJSON(w, map[string]any{"device": in.Device, "token": token})
		return
	}
	var in struct {
		Device  uuid.UUID
		Project *uuid.UUID
		Agents  []string
		Events  []vaultEvent
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(token) != 43 || len(r.Header.Values("Authorization")) != 1 {
		w.WriteHeader(401)
		return
	}
	if !readLimited(w, r, &in, 32768) || len(in.Events) > 50 || len(in.Agents) > 1 || len(in.Agents) == 1 && (in.Agents[0] != "codex" || in.Project == nil) {
		w.WriteHeader(400)
		return
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer tx.Rollback(ctx)
	var revoked bool
	err = tx.QueryRow(ctx, `SELECT revoked FROM vault_pairs WHERE workspace_id=$1 AND device=$2 AND token_hash=$3 FOR UPDATE`, ws, in.Device, vaultHash(token)).Scan(&revoked)
	if err != nil {
		if err == pgx.ErrNoRows {
			w.WriteHeader(401)
		} else {
			w.WriteHeader(503)
		}
		return
	}
	if revoked {
		w.WriteHeader(410)
		return
	}
	linked, err := db.New(tx).VaultConsent(ctx, ws, in.Device, in.Project)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, db.ErrGrant) {
			w.WriteHeader(403)
		} else {
			w.WriteHeader(503)
		}
		return
	}
	if linked {
		for _, event := range in.Events {
			if event.Project != *in.Project {
				w.WriteHeader(409)
				return
			}
		}
	}
	_, err = tx.Exec(ctx, `UPDATE vault_pairs SET project_id=$3,codex=$4,seen=now() WHERE workspace_id=$1 AND device=$2`, ws, in.Device, in.Project, len(in.Agents) == 1)
	if err != nil {
		w.WriteHeader(409)
		return
	}
	reply := map[string]any{"device": in.Device, "ack": []string{}}
	if vaultReceive(ctx, tx, ws, in.Device, in.Events, reply) != nil {
		w.WriteHeader(409)
		return
	}
	if vaultNext(ctx, tx, ws, in.Device, reply) != nil {
		w.WriteHeader(503)
		return
	}
	// Only the approved device's own Codex actor may reuse local consent.
	if linked {
		if proposal, ok := reply["request"].(map[string]any); ok && proposal["session"] != nil {
			var own bool
			if tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM collaboration_sessions s JOIN consent_projects c
 ON (c.workspace_id,c.device,c.project_id)=(s.workspace_id,s.device_id,s.project_id)
 JOIN vault_runs r ON r.workspace_id=s.workspace_id AND r.id=$6 AND r.source_grant=c.grant_id
 WHERE s.workspace_id=$1 AND s.device_id=$2 AND s.project_id=$3 AND s.id=$4 AND s.actor_id=$5 AND s.ended_at IS NULL)`, ws, in.Device, in.Project, proposal["session"], proposal["actor"], proposal["id"]).Scan(&own) != nil {
				w.WriteHeader(503)
				return
			}
			if own {
				reply["trusted_execution"] = proposal["id"]
			}
		}
	}
	if tx.Commit(ctx) != nil {
		w.WriteHeader(503)
		return
	}
	vaultJSON(w, reply)
}
