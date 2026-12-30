package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

type agentDraft struct {
	Project uuid.UUID                `json:"project_id"`
	Version int64                    `json:"version"`
	Items   map[string]draftDecision `json:"items"`
	Locked  []string                 `json:"locked"`
	Request *uuid.UUID               `json:"request,omitempty"`
}
type draftPatch struct {
	Confirmed bool                     `json:"confirmed"`
	Items     map[string]draftDecision `json:"items"`
}

func (p *draftPatch) parse(in remote.Request) bool {
	if in.Ticket != uuid.Nil || in.Object != uuid.Nil || in.Summary != "" || in.Version < 0 {
		return false
	}
	if in.Kind == "foundation_draft" {
		return in.Key == uuid.Nil && len(in.Task) == 0 && in.Version == 0
	}
	dec := json.NewDecoder(bytes.NewReader(in.Task))
	dec.DisallowUnknownFields()
	if in.Kind != "foundation_patch" || in.Key == uuid.Nil || !json.Valid(in.Task) || dec.Decode(p) != nil || !p.Confirmed || len(p.Items) == 0 {
		return false
	}
	for k, v := range p.Items {
		if !slices.Contains(draftParts, k) || !(v.Source == "manual" || v.Source == "suggestion" && v.State == "pending") {
			return false
		}
	}
	return true
}

// Serialize patches with owner saves. Recheck the live grant inside the same
// transaction and expose only fields explicitly saved through this channel.
func (s *ownerServer) remoteDraft(w http.ResponseWriter, r *http.Request, in remote.Request, out remote.Response, check func(*db.Queries) error) {
	w.Header().Set("Cache-Control", "private, no-store")
	var patch draftPatch
	if !patch.parse(in) {
		w.WriteHeader(400)
		return
	}
	ctx, ws := r.Context(), s.store.Workspace
	var deny, conflict, bad = errors.New("access"), errors.New("changed"), errors.New("invalid draft")
	err := pgx.BeginFunc(ctx, s.store.Pool, func(tx pgx.Tx) error {
		if err := check(db.New(tx)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return deny
			}
			return err
		}
		var project uuid.UUID
		if err := tx.QueryRow(ctx, "SELECT id FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived FOR NO KEY UPDATE", ws, in.Project).Scan(&project); err != nil {
			return err
		}
		d := foundationDraft{Items: map[string]draftDecision{}}
		var keys []string
		err := tx.QueryRow(ctx, "SELECT revision,request_id,draft,agent_keys FROM foundation_drafts WHERE workspace_id=$1 AND project_id=$2 FOR UPDATE", ws, project).Scan(&d.Version, &d.Request, &d.Items, &keys)
		if errors.Is(err, pgx.ErrNoRows) {
			for _, k := range draftParts {
				d.Items[k] = draftDecision{"", "unknown", "pending"}
			}
		} else if err != nil {
			return err
		}
		view := agentDraft{Project: project, Items: map[string]draftDecision{}, Locked: []string{}}
		for _, k := range draftParts {
			item := d.Items[k]
			if slices.Contains(keys, k) {
				view.Items[k] = item
				continue
			}
			if item != (draftDecision{"", "unknown", "pending"}) {
				view.Locked = append(view.Locked, k)
			}
		}
		var previous []byte
		if d.Version > 0 {
			err = tx.QueryRow(ctx, "SELECT fingerprint FROM foundation_patch_receipts WHERE workspace_id=$1 AND project_id=$2 AND request_id=$3 AND revision=$4", ws, project, d.Request, d.Version).Scan(&previous)
			if err == nil {
				req := d.Request
				view.Request = &req
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		if patch.Confirmed {
			data, _ := json.Marshal(patch.Items)
			sum := sha256.Sum256(data)
			if d.Request == in.Key {
				if d.Version != in.Version+1 || !bytes.Equal(previous, sum[:]) {
					return conflict
				}
			} else {
				if d.Version != in.Version {
					return conflict
				}
				changed := []string{}
				for k, item := range patch.Items {
					if slices.Contains(view.Locked, k) {
						return conflict
					}
					changed = append(changed, k)
					view.Items[k], d.Items[k] = item, item
					if !slices.Contains(keys, k) {
						keys = append(keys, k)
					}
				}
				d.Request = in.Key
				if !d.valid() {
					return bad
				}
				tag, err := tx.Exec(ctx, `INSERT INTO foundation_drafts AS old(workspace_id,project_id,revision,request_id,draft,agent_keys)
     VALUES($1,$2,$3::bigint+1,$4,$5,$6) ON CONFLICT(workspace_id,project_id) DO UPDATE
     SET revision=excluded.revision,request_id=excluded.request_id,draft=excluded.draft,agent_keys=excluded.agent_keys
     WHERE old.revision=$3`, ws, project, d.Version, in.Key, d.Items, keys)
				if err != nil {
					return err
				}
				if tag.RowsAffected() != 1 {
					return conflict
				}
				d.Version++
				tag, err = tx.Exec(ctx, `INSERT INTO foundation_patch_receipts(workspace_id,project_id,request_id,session_id,revision,fingerprint,changed_keys)
     VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, ws, project, in.Key, out.Session, d.Version, sum[:], changed)
				if err != nil {
					return err
				}
				if tag.RowsAffected() != 1 {
					return conflict
				}
				view.Request = &in.Key
			}
		}
		view.Version = d.Version
		out.Context, err = json.Marshal(view)
		return err
	})
	switch err {
	case nil:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	case pgx.ErrNoRows:
		w.WriteHeader(404)
	case deny:
		w.WriteHeader(403)
	case conflict:
		w.WriteHeader(409)
	case bad:
		w.WriteHeader(400)
	default:
		w.WriteHeader(503)
	}
}
