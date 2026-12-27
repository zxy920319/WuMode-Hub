package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

func timelineQuery(r *http.Request) bool {
	if !strings.HasPrefix(r.URL.Path, boardPath+"/workspace/changes/") {
		return false
	}
	if _, err := uuid.Parse(strings.TrimPrefix(r.URL.Path, boardPath+"/workspace/changes/")); err != nil {
		return false
	}
	v, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || v.Get("view") == "" {
		return false
	}
	for k, values := range v {
		if len(values) != 1 || len(values[0]) > 256 {
			return false
		}
		switch k {
		case "view", "offset", "query", "ticket", "pr", "id":
		default:
			return false
		}
	}
	return true
}

type timelineRecord struct {
	At                                                              time.Time
	Revision                                                        int64
	Action, Product, Environment, Version, Stage, Evidence, Release string
	Tickets                                                         []string
}

func (s *ownerServer) readTimeline(w http.ResponseWriter, r *http.Request, p uuid.UUID) {
	w.Header().Set("Cache-Control", "private, no-store")
	if !timelineQuery(r) {
		w.WriteHeader(400)
		return
	}
	ctx := r.Context()
	v := r.URL.Query()
	offset, err := strconv.Atoi("0" + v.Get("offset"))
	pr, e := strconv.ParseInt("0"+v.Get("pr"), 10, 64)
	if err != nil || e != nil || offset > 1000000 {
		w.WriteHeader(400)
		return
	}
	ticket := strings.ToUpper(strings.TrimSpace(v.Get("ticket")))
	encode := func(data any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(data)
	}
	switch v.Get("view") {
	case "merges", "requirements":
		f := changeFilter{Ticket: ticket, PR: pr, Query: strings.TrimSpace(v.Get("query")), Limit: 20}
		if !utf8.ValidString(f.Query) {
			f.Query = string([]rune(f.Query)) // Match JSON's per-byte replacement before the length check.
		}
		page, err := s.filteredChanges(ctx, p, offset, f)
		if errors.Is(err, db.ErrInvalidCommand) {
			w.WriteHeader(400)
			return
		}
		if err != nil {
			w.WriteHeader(503)
			return
		}
		if v.Get("view") == "merges" {
			encode(page)
			return
		}
		// Only an actual project link may expand a requirement. Mentions are not links.
		for _, item := range page.Items {
			if item.ID.String() != v.Get("id") || !slices.Contains(item.Linked, ticket) {
				continue
			}
			var id uuid.UUID
			if s.store.Pool.QueryRow(ctx, "SELECT ticket_id FROM ticket_numbers WHERE workspace_id=$1 AND project_id=$2 AND ticket_key=$3", s.store.Workspace, p, ticket).Scan(&id) != nil {
				break
			}
			body, _, err := db.New(s.store.Pool).RequirementView(ctx, s.store.Workspace, p, id)
			if err != nil {
				w.WriteHeader(503)
				return
			}
			var view struct {
				History           []struct{ Original, Successor, Reason, Relation, Action, Coverage, Scope, At string }
				Tickets           map[string]struct{ Key, Title string }
				Effective, Review []string
			}
			if json.Unmarshal(body, &view) != nil {
				w.WriteHeader(503)
				return
			}
			// Do not include inferred candidates or unrelated titles.
			keep := map[string]bool{id.String(): true}
			for _, h := range view.History {
				keep[h.Original] = true
				keep[h.Successor] = true
			}
			for k := range view.Tickets {
				if !keep[k] {
					delete(view.Tickets, k)
				}
			}
			encode(view)
			return
		}
		w.WriteHeader(404)
	case "evidence":
		// Only recorded outcomes. Plans, approvals and proposals are not changes.
		records, err := db.QueryRows(ctx, s.store.Pool, func(row pgx.CollectableRow) (timelineRecord, error) {
			var x timelineRecord
			var at time.Time
			var rev int64
			err := row.Scan(&at, &rev, &x)
			// The event columns take precedence over fields in the JSON change.
			x.At, x.Revision = at, rev
			return x, err
		}, `SELECT recorded_at,revision,change FROM fulfillment_events
   WHERE workspace_id=$1 AND project_id=$2 AND change->>'Action' in ('result','rollback','reverted','restore','unknown')
   AND coalesce(change->>'Evidence','')<>'' ORDER BY recorded_at DESC,revision DESC LIMIT 21 OFFSET $3`, s.store.Workspace, p, offset)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		more := len(records) > 20
		if more {
			records = records[:20]
		}
		encode(map[string]any{"records": records, "more": more})
	case "sources":
		type ref struct {
			ID     uuid.UUID
			URL    string
			Merged *time.Time
		}
		refs, err := db.QueryRows(ctx, s.store.Pool, pgx.RowToStructByPos[ref], "SELECT id,source_url,merged_at FROM project_deliveries WHERE workspace_id=$1 AND project_id=$2 AND status='merged' ORDER BY merged_at DESC", s.store.Workspace, p)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		encode(refs)
	case "manage":
		id := uuid.Nil
		if v.Has("id") {
			id, err = uuid.Parse(v.Get("id"))
			if err != nil || id == uuid.Nil {
				w.WriteHeader(400)
				return
			}
		}
		list, err := s.changeBatch(ctx, p, 21, offset, false, id, 0)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		encode(list)
	default:
		w.WriteHeader(400)
	}
}
