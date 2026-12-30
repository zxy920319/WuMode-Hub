package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const foundationPath = boardPath + "/workspace/foundation-draft/"

type draftDecision struct {
	Text   string `json:"text"`
	Source string `json:"source"`
	State  string `json:"state"`
}
type foundationDraft struct {
	Version int64                    `json:"version"`
	Request uuid.UUID                `json:"request"`
	Items   map[string]draftDecision `json:"items"`
}

var draftParts = []string{"mission", "audience", "outcome", "tradeoff", "boundary", "verification", "review"}

func (d foundationDraft) valid() bool {
	if d.Request == uuid.Nil || d.Version < 0 || len(d.Items) != 7 {
		return false
	}
	for _, k := range draftParts {
		v := d.Items[k]
		switch v.State {
		case "accept":
			if strings.TrimSpace(v.Text) == "" {
				return false
			}
		case "pending", "ignore", "defer":
		default:
			return false
		}
		switch v.Source {
		case "description", "suggestion", "manual", "unknown":
		default:
			return false
		}
		if len([]rune(v.Text)) > 800 || strings.ContainsRune(v.Text, 0) {
			return false
		}
	}
	return true
}

// Only the authenticated workspace owner route reaches this handler. No
// agent publication, retrieval, model calls or project creation happen here.
func (s *ownerServer) foundationDraft(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	project, err := uuid.Parse(strings.TrimPrefix(r.URL.Path, foundationPath))
	if err != nil || r.URL.RawQuery != "" {
		w.WriteHeader(400)
		return
	}
	var v int64
	var items json.RawMessage
	var request uuid.UUID
	ctx, pool, ws := r.Context(), s.store.Pool, s.store.Workspace
	switch r.Method {
	case "GET":
		err = pool.QueryRow(ctx, `SELECT coalesce(d.revision,0),coalesce(d.draft,'{}'),coalesce(d.request_id,$3) FROM projects p
   LEFT JOIN foundation_drafts d ON (d.workspace_id,d.project_id)=(p.workspace_id,p.id)
   WHERE p.workspace_id=$1 AND p.id=$2 AND NOT p.archived`, ws, project, uuid.Nil).Scan(&v, &items, &request)
		if errors.Is(err, pgx.ErrNoRows) {
			w.WriteHeader(404)
			return
		}
	case "POST":
		var d foundationDraft
		if !readLimited(w, r, &d, 65536) || !d.valid() {
			w.WriteHeader(400)
			return
		}
		data, _ := json.Marshal(d.Items)
		// Same key and original version can replay only the identical draft.
		// A stale request after a different revision never overwrites it.
		err = pool.QueryRow(ctx, `WITH active AS (
   SELECT workspace_id,id FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived FOR SHARE
  ), written AS (
   INSERT INTO foundation_drafts AS old(workspace_id,project_id,revision,request_id,draft)
   SELECT workspace_id,id,$3::bigint+1,$4,$5 FROM active
   WHERE $3=0 OR EXISTS(SELECT FROM foundation_drafts WHERE workspace_id=$1 AND project_id=$2)
   ON CONFLICT(workspace_id,project_id) DO UPDATE SET revision=excluded.revision,request_id=excluded.request_id,draft=excluded.draft,
    agent_keys=ARRAY(SELECT k FROM unnest(old.agent_keys) k WHERE old.draft->k=excluded.draft->k)
   WHERE old.revision=$3 AND old.request_id<>excluded.request_id
   RETURNING revision,draft,request_id
  ) SELECT * FROM written UNION ALL SELECT revision,draft,request_id FROM foundation_drafts
  WHERE workspace_id=$1 AND project_id=$2 AND revision=$3+1 AND request_id=$4 AND draft=$5
    AND EXISTS(SELECT FROM active) AND NOT EXISTS(SELECT FROM written)`, ws, project, d.Version, d.Request, data).Scan(&v, &items, &request)
		if errors.Is(err, pgx.ErrNoRows) {
			w.WriteHeader(409)
			return
		}
	default:
		w.WriteHeader(405)
		return
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"version": v, "items": items, "request": request})
}
