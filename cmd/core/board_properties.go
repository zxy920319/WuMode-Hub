package main

import (
	"encoding/json"
	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"net/http"
)

type propertyField struct {
	Name, Kind string
	Options    []string
}
type boardProperties struct {
	Labels []struct{ Name, Color, Description string }
	Fields []propertyField
	Values map[uuid.UUID]map[string]string
}

func (s *ownerServer) boardProperties(w http.ResponseWriter, r *http.Request) {
	var c propertyCommand
	if !readLimited(w, r, &c, 1<<20) || c.Project == uuid.Nil || c.Version < 0 {
		w.WriteHeader(400)
		return
	}
	s.properties(w, r, s.store.Pool, c)
}

type propertyCommand struct {
	Project uuid.UUID
	Version int64
	Data    *boardProperties
}

func (s *ownerServer) properties(w http.ResponseWriter, r *http.Request, pool db.DBTX, c propertyCommand) {
	ws, p := s.store.Workspace, c.Project
	ctx := r.Context()
	var result []byte
	if c.Data == nil {
		err := pool.QueryRow(ctx, `SELECT json_build_object('Version',coalesce(b.version,0),'Data',b.data)
 FROM projects p LEFT JOIN board_properties b ON b.workspace_id=p.workspace_id AND b.project_id=p.id
 WHERE p.workspace_id=$1 AND p.id=$2 AND NOT p.archived`, ws, p).Scan(&result)
		if err != nil {
			w.WriteHeader(404)
			return
		}
		w.Write(result)
		return
	}
	if c.Data.Labels == nil || c.Data.Fields == nil || c.Data.Values == nil || !c.Data.valid() {
		w.WriteHeader(400)
		return
	}
	data, err := json.Marshal(c.Data)
	if err != nil {
		w.WriteHeader(400)
		return
	}
	tag, err := pool.Exec(ctx, `INSERT INTO board_properties AS b(workspace_id,project_id,version,data)
 SELECT workspace_id,id,1,$3 FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived
 AND NOT EXISTS(SELECT FROM jsonb_object_keys($3::jsonb->'Values') AS item(id)
 WHERE NOT EXISTS(SELECT FROM ticket_work t WHERE t.workspace_id=$1 AND t.project_id=$2 AND t.id=item.id::uuid))
 AND ($4::bigint=0 OR EXISTS(SELECT FROM board_properties WHERE workspace_id=$1 AND project_id=$2 AND version=$4))
 ON CONFLICT(workspace_id,project_id) DO UPDATE SET data=excluded.data,version=b.version+1 WHERE b.version=$4`, ws, p, data, c.Version)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	if tag.RowsAffected() != 1 {
		w.WriteHeader(409)
		return
	}
	w.WriteHeader(204)
}
