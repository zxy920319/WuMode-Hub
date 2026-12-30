package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

type promptRequest struct {
	Effect  *db.EffectRequest `json:"effect,omitempty"`
	Sync    *syncRequest      `json:"sync,omitempty"`
	Combo   bool              `json:"combo,omitempty"`
	Steps   []uuid.UUID       `json:"steps,omitempty"`
	Kind    string            `json:"kind"`
	ID      uuid.UUID         `json:"id"`
	Key     uuid.UUID         `json:"request_id"`
	Version int64             `json:"version"`
	Title   string            `json:"title"`
	Body    string            `json:"body"`
	Query   string            `json:"query"`
	Offset  int               `json:"offset"`
}

func (s *ownerServer) waza(w http.ResponseWriter, r *http.Request, owner uuid.UUID) {
	var in promptRequest
	if !readLimited(w, r, &in, 512<<10) || !in.valid() {
		w.WriteHeader(400)
		return
	}
	ctx, pool, ws := r.Context(), s.store.Pool, s.store.Workspace
	w.Header().Set("Cache-Control", "no-store")
	if in.readOnly() {
		data, err := in.read(ctx, pool, ws, false)
		if err != nil {
			in.promptError(w, err)
			return
		}
		w.Header().Set("X-WuMode-Workspace", ws.String())
		w.Write(data)
		return
	}
	raw, _ := json.Marshal(in)
	defaultID, found := s.requestProject(w, r, true)
	if !found {
		return
	}
	cmd := db.Command{WorkspaceID: ws, ProjectID: defaultID, ActorID: owner, Key: in.Key, Operation: "POST /app/board/waza", Payload: raw}
	reply, _, err := db.ExecuteOnce(ctx, pool, cmd, func(ctx context.Context, q *db.Queries) (db.Reply, []db.Message, error) {
		return in.change(ctx, q, ws)
	})
	if err != nil {
		in.promptError(w, err)
		return
	}
	w.Write(reply.Body)
}

func (in promptRequest) readOnly() bool {
	return in.Kind == "effect_list" || in.Kind == "effect_get" || in.Kind == "sync" || in.Kind == "choices" || in.Kind == "list" || in.Kind == "get"
}

func (in *promptRequest) valid() bool {
	if strings.HasPrefix(in.Kind, "effect_") {
		return !in.Combo && in.Sync == nil && in.Effect != nil && in.Effect.Valid(in.Kind) && (in.readOnly() == (in.Key == uuid.Nil)) &&
			(in.Kind != "effect_bind" || (in.ID != uuid.Nil && in.Version > 0))
	}
	if in.Effect != nil {
		return false
	}
	if in.Kind == "sync" {
		return !in.Combo && in.Sync != nil && in.Sync.valid() && in.Key == uuid.Nil &&
			in.ID == uuid.Nil && in.Version == 0 && in.Offset == 0 && in.Title == "" && in.Body == "" && in.Query == "" && len(in.Steps) == 0
	}
	if in.Sync != nil || in.Offset < 0 || strings.ContainsRune(in.Title+in.Body+in.Query, 0) {
		return false
	}
	if in.readOnly() {
		return in.Kind != "choices" || !in.Combo
	}
	in.Title = strings.TrimSpace(in.Title)
	validContent := strings.TrimSpace(in.Body) != "" && utf8.RuneCountInString(in.Body) <= 32000
	if in.Combo {
		validContent = len(in.Steps) > 0
	}
	if in.ID == uuid.Nil || in.Key == uuid.Nil || in.Version < 0 ||
		!(in.Kind == "delete" && in.Version > 0 || in.Kind == "save" && in.Title != "" && utf8.RuneCountInString(in.Title) <= 160 && validContent) {
		return false
	}
	return true
}

func (in promptRequest) read(ctx context.Context, pool db.DBTX, ws uuid.UUID, details bool) ([]byte, error) {
	var data []byte
	var err error
	switch in.Kind {
	case "effect_list", "effect_get":
		return in.Effect.Read(ctx, pool, ws, in.Kind)
	case "sync":
		return in.Sync.page(ctx, pool, ws)
	case "choices":
		err = pool.QueryRow(ctx, `SELECT coalesce(json_agg(p),'[]') FROM (SELECT id,title FROM waza_prompts WHERE workspace_id=$1 ORDER BY title,id) p`, ws).Scan(&data)
	case "get":
		sql := `SELECT to_json(body) FROM waza_prompts WHERE workspace_id=$1 AND id=$2`
		if details {
			sql = `SELECT json_build_object('id',id,'title',title,'body',body,'version',version) FROM waza_prompts WHERE workspace_id=$1 AND id=$2`
		}
		if in.Combo {
			sql = `SELECT json_build_object('id',c.id,'title',c.title,'version',c.version,'steps',
    (SELECT coalesce(json_agg(json_build_object('id',p.id,'title',p.title,'version',p.version,'body',p.body) ORDER BY s.position),'[]')
     FROM waza_steps s JOIN waza_prompts p ON (p.workspace_id,p.id)=(s.workspace_id,s.prompt_id)
     WHERE s.workspace_id=c.workspace_id AND s.combo_id=c.id))
     FROM waza_combos c WHERE c.workspace_id=$1 AND c.id=$2`
		}
		err = pool.QueryRow(ctx, sql, ws, in.ID).Scan(&data)
	case "list":
		sql := `SELECT coalesce(json_agg(p),'[]') FROM (
 SELECT id,title,body,version FROM waza_prompts WHERE workspace_id=$1
 AND (strpos(lower(title),lower($2))>0 OR strpos(lower(body),lower($2))>0)
 ORDER BY updated_at DESC,id LIMIT 25 OFFSET $3) p`
		if in.Combo {
			sql = `SELECT coalesce(json_agg(p),'[]') FROM (
 SELECT c.id,c.title,c.version,
 ARRAY(SELECT s.prompt_id FROM waza_steps s WHERE s.workspace_id=c.workspace_id AND s.combo_id=c.id ORDER BY s.position) AS steps
 FROM waza_combos c WHERE c.workspace_id=$1 AND strpos(lower(c.title),lower($2))>0
 ORDER BY c.updated_at DESC,c.id LIMIT 25 OFFSET $3) p`
		}

		err = pool.QueryRow(ctx, sql, ws, in.Query, in.Offset).Scan(&data)
	}
	return data, err
}

func (in promptRequest) change(ctx context.Context, q *db.Queries, ws uuid.UUID) (db.Reply, []db.Message, error) {
	if in.Effect != nil {
		return q.ChangeEffect(ctx, ws, in.Kind, in.ID, in.Version, *in.Effect)
	}
	if in.Combo {
		return q.ChangeCombo(ctx, ws, in.ID, in.Version, in.Title, in.Steps, in.Kind == "delete")
	}
	return q.ChangePrompt(ctx, ws, in.ID, in.Version, in.Title, in.Body, in.Kind == "delete")
}

func (in promptRequest) promptError(w http.ResponseWriter, err error) {
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && (pgErr.Code == "23503" || pgErr.Code == "23001") && pgErr.ConstraintName == "waza_steps_workspace_id_prompt_id_fkey":
		if in.Combo {
			w.WriteHeader(409)
		} else {
			w.WriteHeader(422)
		}
	case errors.Is(err, db.ErrInvalidEffect), errors.Is(err, db.ErrBoundEffect):
		w.WriteHeader(422)
	case errors.Is(err, errSyncWorkspace):
		w.WriteHeader(http.StatusForbidden)
	case errors.Is(err, db.ErrKeyReused), errors.Is(err, db.ErrPromptChanged):
		w.WriteHeader(409)
	case errors.Is(err, pgx.ErrNoRows):
		w.WriteHeader(404)
	default:
		w.WriteHeader(503)
	}
}

// Agent access never borrows a browser identity. Reads and receipt replays
// take the same live registration lock as mutations.
func (s *ownerServer) agentPrompts(w http.ResponseWriter, r *http.Request, req remote.Request, out remote.Response, actor uuid.UUID, guard func(context.Context, *db.Queries) error) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in promptRequest
	dec := json.NewDecoder(bytes.NewReader(req.Task))
	dec.DisallowUnknownFields()
	if len(req.Task) > 512<<10 || dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || in.Combo || in.Key != uuid.Nil || req.Version != 0 || req.Object != uuid.Nil {
		w.WriteHeader(400)
		return
	}
	in.Combo = req.Kind == "combo"
	in.Key = req.Key
	if !in.valid() || in.readOnly() && in.Key != uuid.Nil || in.Kind == "get" && in.ID == uuid.Nil {
		w.WriteHeader(400)
		return
	}
	ws, pool, ctx := s.store.Workspace, s.store.Pool, r.Context()
	denied := errors.New("inactive business registration")
	check := func(ctx context.Context, q *db.Queries) error {
		err := guard(ctx, q)
		if errors.Is(err, pgx.ErrNoRows) {
			return denied
		}
		return err
	}
	var err error
	if in.readOnly() {
		err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if e := check(ctx, db.New(tx)); e != nil {
				return e
			}
			data, e := in.read(ctx, tx, ws, true)
			out.Context = data
			return e
		})
	} else {
		raw, _ := json.Marshal(in)
		cmd := db.Command{WorkspaceID: ws, ProjectID: req.Project, ActorID: actor, SessionID: &out.Session, Key: in.Key, Operation: "POST /remote/v1/manage/" + req.Kind, Payload: raw}
		var reply db.Reply
		reply, _, err = db.ExecuteChecked(ctx, pool, cmd, check, func(ctx context.Context, q *db.Queries) (db.Reply, []db.Message, error) {
			return in.change(ctx, q, ws)
		})
		out.Context = reply.Body
	}
	if errors.Is(err, denied) {
		w.WriteHeader(403)
		return
	}
	if err != nil {
		in.promptError(w, err)
		return
	}
	_ = json.NewEncoder(w).Encode(out)
}
