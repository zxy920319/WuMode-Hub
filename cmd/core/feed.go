package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zxy920319/WuMode-Hub/internal/core/calendar"
)

func feedHash(token string) []byte {
	v := sha256.Sum256([]byte("wumode/calendar/v1:" + token))
	return v[:]
}

// The caller has already checked the Owner cookie, origin and CSRF.
func (s *ownerServer) manageFeed(w http.ResponseWriter, r *http.Request, owner uuid.UUID) {
	var in struct{ Project, Item, Revoke *uuid.UUID }
	if !readBody(w, r, &in) {
		w.WriteHeader(400)
		return
	}
	ctx := r.Context()
	if in.Revoke != nil {
		if in.Project != nil || in.Item != nil {
			w.WriteHeader(400)
			return
		}
		tag, err := s.store.Pool.Exec(ctx, "UPDATE calendar_feeds SET revoked_at=coalesce(revoked_at,clock_timestamp()) WHERE workspace_id=$1 AND owner_id=$2 AND id=$3", s.store.Workspace, owner, *in.Revoke)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		if tag.RowsAffected() != 1 {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(204)
		return
	}
	if (in.Project == nil) == (in.Item == nil) {
		w.WriteHeader(400)
		return
	}
	id := uuid.New()
	var raw [32]byte
	rand.Read(raw[:])
	token := "cal_" + base64.RawURLEncoding.EncodeToString(raw[:])
	tag, err := s.store.Pool.Exec(ctx, `INSERT INTO calendar_feeds(workspace_id,owner_id,id,project_id,item_id,verifier)
 SELECT $1,$2,$3,$4,$5,$6 WHERE
 EXISTS(SELECT FROM projects WHERE workspace_id=$1 AND id=$4 AND NOT archived)
 OR EXISTS(SELECT FROM calendar_items WHERE workspace_id=$1 AND owner_id=$2 AND id=$5 AND project_id IS NULL AND NOT archived)`, s.store.Workspace, owner, id, in.Project, in.Item, feedHash(token))
	if err != nil {
		w.WriteHeader(503)
		return
	}
	if tag.RowsAffected() != 1 {
		w.WriteHeader(404)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "token": token})
}

func (s *ownerServer) feed(w http.ResponseWriter, r *http.Request) {
	const prefix = "Bearer cal_"
	header := r.Header.Get("Authorization")
	if r.URL.Path == "/feeds/calendar.ics" {
		// HA probes without credentials and requests Basic only on a challenge.
		if user, password, ok := r.BasicAuth(); ok && user == "wumode" {
			header = "Bearer " + password
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="WuMode calendar"`)
	}
	if r.Method != "GET" || len(r.Header.Values("Cookie")) != 0 || len(r.Header.Values("Authorization")) != 1 || !strings.HasPrefix(header, prefix) || len(header) != len(prefix)+43 {
		w.WriteHeader(401)
		return
	}
	v := calendarView{pool: s.store.Pool, workspace: s.store.Workspace}
	var project, item pgtype.UUID
	err := v.pool.QueryRow(r.Context(), `SELECT f.owner_id,f.project_id,f.item_id FROM calendar_feeds f
 JOIN actors a ON a.workspace_id=f.workspace_id AND a.id=f.owner_id AND NOT a.disabled AND a.role='owner'
 LEFT JOIN projects p ON p.workspace_id=f.workspace_id AND p.id=f.project_id
 WHERE f.workspace_id=$1 AND f.verifier=$2 AND f.revoked_at IS NULL AND (f.project_id IS NULL OR NOT p.archived)`, v.workspace, feedHash(strings.TrimPrefix(header, "Bearer "))).Scan(&v.owner, &project, &item)
	if err != nil {
		w.WriteHeader(401)
		return
	}
	v.project = project.Bytes
	w.Header().Del("WWW-Authenticate")
	now := time.Now().UTC()
	rows, err := v.scopedList(r.Context(), now.Truncate(24*time.Hour).AddDate(0, 0, -7), 98, func(id uuid.UUID, linked bool) bool {
		if project.Valid {
			return linked
		}
		return !linked && item.Valid && item.Bytes == id
	})
	if err != nil {
		w.WriteHeader(503)
		return
	}
	events := make([]calendar.AgendaEvent, 0, len(rows))
	for _, row := range rows {
		start, e1 := calendar.FeedTime(row.Start, row.Zone, row.AllDay)
		end, e2 := calendar.FeedTime(row.End, row.Zone, row.AllDay)
		if e1 != nil || e2 != nil || start == "" {
			w.WriteHeader(503)
			return
		}
		uid := row.ID.String()
		if row.Original != "" {
			uid += "-" + row.Original
		}
		events = append(events, calendar.AgendaEvent{UID: uid + "@wumode", Title: row.Title, Start: start, End: end, Zone: row.Zone, Status: row.Status, Sequence: row.Version + row.SlotVersion, AllDay: row.AllDay})
	}
	sort.Slice(events, func(i, j int) bool {
		if events[i].Start == events[j].Start {
			return events[i].UID < events[j].UID
		}
		return events[i].Start < events[j].Start
	})
	if r.URL.Path == "/feeds/calendar.ics" {
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		_, _ = w.Write([]byte(calendar.ICS(events, now)))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"generated_at": now, "events": events})
}
