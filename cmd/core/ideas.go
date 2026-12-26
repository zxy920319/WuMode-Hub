package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"net/http"
)

// The authenticated browser uses the same queries and mutation as remote agents.
func (s *ownerServer) ownerIdeas(w http.ResponseWriter, r *http.Request, owner uuid.UUID) {
	var in remote.Request
	if !readLimited(w, r, &in, remote.RequestLimit("manage")) {
		w.WriteHeader(400)
		return
	}
	ctx, pool, ws := r.Context(), s.store.Pool, s.store.Workspace
	if in.Project == uuid.Nil {
		id, ok := s.requestProject(w, r, in.Kind == "idea_write")
		if !ok {
			return
		}
		in.Project = id
	}
	q := db.New(pool)
	var err error
	var body json.RawMessage
	switch in.Kind {
	case "idea_search":
		body, err = q.SearchIdeas(ctx, ws, in.Task, in.Offset)
	case "idea_get", "idea_version", "idea_history", "idea_brief", "idea_links", "idea_export":
		body, _, err = q.IdeaDetails(ctx, ws, in)
	case "idea_write":
		raw, _ := json.Marshal(in)
		cmd := db.Command{WorkspaceID: ws, ProjectID: in.Project, ActorID: owner, Key: in.Key, Operation: "POST /app/board/ideas", Payload: raw}
		var reply db.Reply
		reply, _, err = db.ExecuteOnce(ctx, pool, cmd, func(ctx context.Context, tx *db.Queries) (db.Reply, []db.Message, error) {
			if e := tx.ActiveIdeaProject(ctx, ws, in.Project); e != nil {
				return db.Reply{}, nil, e
			}
			return tx.Content(cmd.WorkspaceID).Save(ctx, cmd, in)
		})
		if err == nil {
			var result remote.Response
			err = json.Unmarshal(reply.Body, &result)
			body = result.Context
		}
	default:
		err = db.ErrInvalidCommand
	}
	var conflict db.IdeaConflict
	switch {
	case errors.As(err, &conflict), errors.Is(err, db.ErrKeyReused):
		w.WriteHeader(409)
		_ = json.NewEncoder(w).Encode(conflict)
	case errors.Is(err, db.ErrInvalidCommand):
		w.WriteHeader(400)
	case errors.Is(err, pgx.ErrNoRows):
		w.WriteHeader(404)
	case err != nil:
		w.WriteHeader(503)
	default:
		_, _ = w.Write(body)
	}
}
