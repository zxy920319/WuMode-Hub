package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

type syncRequest struct {
	Workspace uuid.UUID            `json:"workspace_id"`
	Snapshot  string               `json:"snapshot,omitempty"`
	After     *uuid.UUID           `json:"after,omitempty"`
	Known     map[uuid.UUID]string `json:"known,omitempty"`
}

var errSyncWorkspace = errors.New("wrong Waza workspace")

func (s syncRequest) valid() bool {
	if s.Workspace == uuid.Nil || len(s.Known) > 1024 || s.After != nil && s.Snapshot == "" {
		return false
	}
	if s.Snapshot != "" {
		if _, err := hex.DecodeString(s.Snapshot); err != nil || len(s.Snapshot) != 64 {
			return false
		}
	}
	return true
}

// Read the cursor and the page in one MVCC snapshot. Only metadata is scanned
// for the revision. The bounded join fetches bodies for changed entries only.
// updated_at distinguishes a delete/recreate that starts again at version 1.
func (s syncRequest) page(ctx context.Context, pool db.DBTX, ws uuid.UUID) ([]byte, error) {
	if s.Workspace != ws {
		return nil, errSyncWorkspace
	}
	known, err := json.Marshal(s.Known)
	if err != nil {
		return nil, err
	}
	var page []byte
	var snapshot string
	err = pool.QueryRow(ctx, `
 WITH inventory AS MATERIALIZED (
  SELECT id, version, effect_id, effect_version, version::text || '/' || extract(epoch from updated_at)::text AS revision
  FROM waza_prompts WHERE workspace_id=$1
 ), stamp AS (
  SELECT encode(sha256(convert_to($1::uuid::text || coalesce(string_agg(id::text || ':' || revision, ',' ORDER BY id),''),'UTF8')),'hex') AS value
  FROM inventory
 ), batch AS MATERIALIZED (
  SELECT * FROM inventory WHERE $2::uuid IS NULL OR id>$2 ORDER BY id LIMIT 26
 ), entries AS (
  SELECT b.id, b.version, b.revision, p.title, p.body,
    CASE WHEN f.id IS NOT NULL THEN json_build_object('id',f.id,'version',f.version,'sha256',f.sha256) END AS effect
  FROM (SELECT * FROM batch ORDER BY id LIMIT 25) b
  LEFT JOIN waza_prompts p ON p.workspace_id=$1 AND p.id=b.id
     AND ($3::jsonb ->> b.id::text) IS DISTINCT FROM b.revision
  LEFT JOIN waza_effects f ON f.workspace_id=$1 AND f.id=b.effect_id AND f.version=b.effect_version AND f.archive IS NOT NULL
 )
 SELECT value,json_build_object('schema',1,'workspace_id',$1,'snapshot',value,
    'items',coalesce((SELECT json_agg(e ORDER BY e.id) FROM entries e),'[]'::json),
    'next',CASE WHEN (SELECT count(*) FROM batch)>25 THEN
      (SELECT id FROM entries ORDER BY id DESC LIMIT 1) END)
 FROM stamp`, ws, s.After, known).Scan(&snapshot, &page)
	if err != nil {
		return nil, err
	}
	if s.Snapshot != "" && s.Snapshot != snapshot {
		return nil, db.ErrPromptChanged
	}
	return page, nil
}
