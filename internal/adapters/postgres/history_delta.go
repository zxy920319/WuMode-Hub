package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
)

type ticketStamp struct {
	sql  string
	wire [32]byte
}

type ticketSnapshot struct {
	scope               [32]byte
	rows                map[uuid.UUID]ticketStamp
	after               uuid.UUID
	fingerprint, digest string
	expires             time.Time
}

// TicketViews never caches content or authorization. Every request enters
// through the authenticated route and recomputes membership in one SQL snapshot.
// Keep in-flight cursors separate so pagination cannot evict its own baseline.
type TicketViews struct {
	pages, bases ticketPool
}

type ticketPool struct {
	mu      sync.Mutex
	entries map[string]ticketSnapshot
	size    int
}

const rowBudget = 200000

func (p *ticketPool) save(s ticketSnapshot) string {
	if len(s.rows) > rowBudget {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.entries == nil {
		p.entries = make(map[string]ticketSnapshot)
	}
	s.expires = time.Now().Add(15 * time.Minute)
	for len(p.entries) >= 128 || p.size+len(s.rows) > rowBudget {
		var key string
		for k, entry := range p.entries {
			if key == "" || entry.expires.Before(p.entries[key].expires) {
				key = k
			}
		}
		p.size -= len(p.entries[key].rows)
		delete(p.entries, key)
	}
	token := uuid.NewString()
	p.entries[token] = s
	p.size += len(s.rows)
	return token
}

func (p *ticketPool) load(key string, scope [32]byte) (ticketSnapshot, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.entries[key]
	if !ok || s.scope != scope || !time.Now().Before(s.expires) {
		return ticketSnapshot{}, false
	}
	return s, true
}

func ticketDigest(rows map[uuid.UUID]ticketStamp) string {
	keys := slices.SortedFunc(maps.Keys(rows), func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	h := sha256.New()
	for _, id := range keys {
		d := rows[id].wire
		h.Write(d[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (q *Queries) ticketDelta(ctx context.Context, w, sid, project uuid.UUID, f ticketFilter, views *TicketViews, auth []byte) (json.RawMessage, error) {
	cursor, baseline, digest := f.Cursor, f.Baseline, f.Digest
	f.Cursor, f.Baseline, f.Digest = "", "", ""
	identity, _ := json.Marshal([]any{"tickets/uuid-asc/1", w, sid, project, auth, f})
	scope := sha256.Sum256(identity)
	reset := func(reason string) (json.RawMessage, error) {
		return json.Marshal(map[string]any{"project": project, "view": "tickets", "reset": true, "reason": reason})
	}
	var old ticketSnapshot
	if baseline != "" || digest != "" {
		var ok bool
		old, ok = views.bases.load(baseline, scope)
		if !ok || digest != "" && digest != old.digest {
			return reset("invalid_baseline")
		}
	}
	pageScope := sha256.Sum256(append(identity, baseline...))
	cur := ticketSnapshot{scope: pageScope, rows: old.rows}
	if cursor != "" {
		var ok bool
		cur, ok = views.pages.load(cursor, pageScope)
		if !ok {
			return nil, ErrHistoryPage
		}
	}
	// Do not upload a board-sized comparison vector on a no-change poll.
	if baseline != "" && cursor == "" {
		var current string
		err := q.db.QueryRow(ctx, ticketMatches+" "+ticketFingerprint, w, project, nil, f.State, f.Query, f.Parent, f.Titles).Scan(&current)
		if err != nil {
			return nil, err
		}
		if current == old.fingerprint {
			return json.Marshal(map[string]any{"project": project, "items": []any{}, "removed": []any{}, "next_cursor": "", "baseline": baseline, "digest": old.digest})
		}
	}
	ids := make([]uuid.UUID, 0, len(old.rows))
	stamps := make([]string, 0, len(old.rows))
	for id, s := range old.rows {
		ids = append(ids, id)
		stamps = append(stamps, s.sql)
	}
	var raw json.RawMessage
	var fingerprint string
	err := q.db.QueryRow(ctx, listSQL, w, project, nil, f.State, f.Query, f.Parent, f.Titles, cur.after, f.Limit+1, ids, stamps).Scan(&raw, &fingerprint)
	if err != nil {
		return nil, err
	}
	if cursor != "" && cur.fingerprint != fingerprint {
		return reset("view_changed")
	}
	var page []struct {
		ID    uuid.UUID
		Stamp string
		Item  json.RawMessage
	}
	if err = json.Unmarshal(raw, &page); err != nil {
		return nil, err
	}
	items := make([]json.RawMessage, 0, len(page))
	removed := make([]uuid.UUID, 0)
	out := map[string]any{"project": project, "items": items, "removed": removed, "next_cursor": ""}
	if baseline != "" && cursor == "" && len(page) == 0 {
		out["baseline"], out["digest"] = baseline, old.digest
		return json.Marshal(out)
	}
	cur.fingerprint = fingerprint
	cur.rows = maps.Clone(cur.rows)
	if cur.rows == nil {
		cur.rows = make(map[uuid.UUID]ticketStamp)
	}
	for _, row := range page[:min(len(page), f.Limit)] {
		cur.after = row.ID
		if row.Stamp == "" {
			removed = append(removed, row.ID)
			delete(cur.rows, row.ID)
			continue
		}
		var item map[string]any
		if err = json.Unmarshal(row.Item, &item); err != nil {
			return nil, err
		}
		canonical, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		cur.rows[row.ID] = ticketStamp{row.Stamp, sha256.Sum256(canonical)}
		items = append(items, row.Item)
	}
	out["items"], out["removed"] = items, removed
	if len(cur.rows) > rowBudget {
		return reset("view_capacity")
	}
	if len(page) > f.Limit {
		out["next_cursor"] = views.pages.save(cur)
	} else {
		cur.scope = scope
		cur.digest = ticketDigest(cur.rows)
		out["baseline"], out["digest"] = views.bases.save(cur), cur.digest
	}
	return json.Marshal(out)
}
