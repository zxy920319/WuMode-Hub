package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const ChunkSize = 256 << 10
const MaxWaza = (32 << 20) + 65536 + 32768

var ErrInvalidEffect = errors.New("invalid effect")
var ErrBoundEffect = errors.New("effect in use")

type EffectRequest struct {
	ID      uuid.UUID `json:"id"`
	Version int64     `json:"version"`
	Upload  uuid.UUID `json:"upload"`
	Part    int       `json:"part"`
	Data    []byte    `json:"data,omitempty"`
	SHA     string    `json:"sha256,omitempty"`
}

func (e EffectRequest) Valid(kind string) bool {
	switch kind {
	case "effect_list":
		return true
	case "effect_get":
		return e.ID != uuid.Nil && e.Version > 0 && e.Part >= 0 && e.Part <= MaxWaza/ChunkSize
	case "effect_stage":
		return e.Upload != uuid.Nil && e.Part >= 0 && e.Part <= MaxWaza/ChunkSize && len(e.Data) > 0 && len(e.Data) <= ChunkSize && e.Part*ChunkSize+len(e.Data) <= MaxWaza
	case "effect_publish":
		return e.ID != uuid.Nil && e.Upload != uuid.Nil && e.Version >= 0 && len(e.SHA) == 64
	case "effect_delete":
		return e.ID != uuid.Nil && e.Version > 0
	case "effect_bind":
		return (e.ID == uuid.Nil && e.Version == 0) || (e.ID != uuid.Nil && e.Version > 0)
	}
	return false
}

func (e EffectRequest) Read(ctx context.Context, pool DBTX, ws uuid.UUID, kind string) ([]byte, error) {
	var raw []byte
	var err error
	if kind == "effect_list" {
		err = pool.QueryRow(ctx, `SELECT coalesce(json_agg(e ORDER BY e.name,e.id,e.version DESC),'[]') FROM (
 SELECT f.id,f.version,f.name,f.sha256,octet_length(f.archive) AS size,
 (SELECT max(version) FROM waza_effects WHERE workspace_id=$1 AND id=f.id) AS latest,
 coalesce((SELECT json_agg(json_build_object('id',p.id,'title',p.title) ORDER BY p.id)
 FROM waza_prompts p WHERE p.workspace_id=$1 AND p.effect_id=f.id AND p.effect_version=f.version),'[]') AS refs
 FROM waza_effects f WHERE f.workspace_id=$1 AND f.archive IS NOT NULL) e`, ws).Scan(&raw)
	} else {
		err = pool.QueryRow(ctx, `SELECT json_build_object('sha256',sha256,'size',octet_length(archive),
 'data',encode(substring(archive FROM $4::int+1 FOR $5::int),'base64')) FROM waza_effects
 WHERE workspace_id=$1 AND id=$2 AND version=$3 AND octet_length(archive)>$4`, ws, e.ID, e.Version, e.Part*ChunkSize, ChunkSize).Scan(&raw)
	}
	return raw, err
}

// ChangeEffect runs inside the existing idempotent command transaction.
// A deleted version retains its number so old references can never be reused.
func (q *Queries) ChangeEffect(ctx context.Context, ws uuid.UUID, kind string, prompt uuid.UUID, version int64, e EffectRequest) (Reply, []Message, error) {
	err := q.effectMutation(ctx, ws, kind, prompt, version, e)
	data, _ := json.Marshal(map[string]bool{"ok": err == nil})
	return Reply{Status: 200, Body: data}, nil, err
}

func (q *Queries) effectMutation(ctx context.Context, ws uuid.UUID, kind string, prompt uuid.UUID, version int64, e EffectRequest) error {
	// Serialize binding and publication decisions, including the first version.
	if _, err := q.db.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", "waza:"+ws.String()); err != nil {
		return err
	}
	switch kind {
	case "effect_stage":
		if _, err := q.db.Exec(ctx, "DELETE FROM waza_uploads WHERE workspace_id=$1 AND created_at<now()-interval '1 hour'", ws); err != nil {
			return err
		}
		tag, err := q.db.Exec(ctx, `INSERT INTO waza_uploads(workspace_id,upload_id,part,data) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, ws, e.Upload, e.Part, e.Data)
		if err == nil && tag.RowsAffected() != 1 {
			return ErrPromptChanged
		}
		return err
	case "effect_publish":
		var current int64
		if err := q.db.QueryRow(ctx, "SELECT coalesce(max(version),0) FROM waza_effects WHERE workspace_id=$1 AND id=$2", ws, e.ID).Scan(&current); err != nil {
			return err
		}
		if current != e.Version {
			return ErrPromptChanged
		}
		var data []byte
		err := q.db.QueryRow(ctx, `SELECT string_agg(data,''::bytea ORDER BY part) FROM waza_uploads
 WHERE workspace_id=$1 AND upload_id=$2 AND created_at>=now()-interval '1 hour'
 HAVING min(part)=0 AND max(part)+1=count(*)`, ws, e.Upload).Scan(&data)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidEffect
		}
		if err != nil {
			return err
		}
		name, ok := checkArchive(data, e.SHA)
		if !ok {
			return ErrInvalidEffect
		}
		if _, err = q.db.Exec(ctx, `INSERT INTO waza_effects(workspace_id,id,version,name,sha256,archive) VALUES($1,$2,$3,$4,$5,$6)`, ws, e.ID, current+1, name, e.SHA, data); err != nil {
			return err
		}
		_, err = q.db.Exec(ctx, "DELETE FROM waza_uploads WHERE workspace_id=$1 AND upload_id=$2", ws, e.Upload)
		return err
	case "effect_delete":
		tag, err := q.db.Exec(ctx, `UPDATE waza_effects SET archive=NULL WHERE workspace_id=$1 AND id=$2 AND version=$3 AND archive IS NOT NULL
 AND NOT EXISTS(SELECT 1 FROM waza_prompts WHERE workspace_id=$1 AND effect_id=$2 AND effect_version=$3)`, ws, e.ID, e.Version)
		if err == nil && tag.RowsAffected() != 1 {
			return ErrBoundEffect
		}
		return err
	case "effect_bind":
		var id, rev any
		if e.ID != uuid.Nil {
			id, rev = e.ID, e.Version
		}
		tag, err := q.db.Exec(ctx, `UPDATE waza_prompts SET effect_id=$4,effect_version=$5,version=version+1,updated_at=now()
 WHERE workspace_id=$1 AND id=$2 AND version=$3 AND ($4::uuid IS NULL OR EXISTS(
 SELECT 1 FROM waza_effects WHERE workspace_id=$1 AND id=$4 AND version=$5 AND archive IS NOT NULL))`, ws, prompt, version, id, rev)
		if err == nil && tag.RowsAffected() != 1 {
			return ErrPromptChanged
		}
		return err
	}
	return ErrInvalidEffect
}
