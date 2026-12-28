package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
)

func (s *ownerServer) automation(w http.ResponseWriter, r *http.Request, owner uuid.UUID) {
	w.Header().Set("Cache-Control", "no-store")
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	var in struct {
		db.DefinitionRequest
		Manager *db.Manager          `json:"manager,omitempty"`
		Project uuid.UUID            `json:"project_id"`
		Grant   *db.AutomationGrant  `json:"grant,omitempty"`
		Caller  *db.CallerPermission `json:"caller,omitempty"`
		Request *a.Request           `json:"request,omitempty"`
		Offset  int                  `json:"offset,omitempty"`
	}
	if err != nil || a.Strict(raw, &in) != nil {
		w.WriteHeader(400)
		return
	}
	ctx, pool, ws := r.Context(), s.store.Pool, s.store.Workspace
	var result []byte
	switch in.Kind {
	case "catalog", "preview", "history", "pending", "capabilities", "options":
		s.ownerPanel(w, r, owner, in.Project, in.DefinitionRequest, in.Offset)
		return
	case "get", "simulate", "impact":
		var view db.DefinitionView
		view, err = db.New(pool).Definition(ctx, ws, owner, in.DefinitionRequest)
		if err == nil {
			result, err = json.Marshal(view)
		}
	case "runs", "run", "matches":
		if in.Request == nil || in.Project == uuid.Nil || in.Offset < 0 {
			w.WriteHeader(400)
			return
		}
		s.ownerAutomationRun(w, r, owner, in.Project, in.Key, in.Kind, *in.Request, in.Offset)
		return
	case "draft", "publish", "select", "disable", "caller", "grant", "manager":
		defaultID, found := s.requestProject(w, r, true)
		if !found {
			return
		}
		cmd := db.Command{WorkspaceID: ws, ProjectID: defaultID, ActorID: owner, Key: in.Key, Operation: "POST /app/board/automation", Payload: raw}
		if in.Kind == "manager" {
			if in.Project == uuid.Nil || in.Manager == nil {
				w.WriteHeader(400)
				return
			}
			cmd.ProjectID = in.Project
		}
		if in.Kind == "caller" || in.Kind == "grant" {
			if (in.Kind == "caller" && in.Caller == nil) || (in.Kind == "grant" && in.Grant == nil) || in.Project == uuid.Nil {
				w.WriteHeader(400)
				return
			}
			cmd.ProjectID = in.Project
		}
		var reply db.Reply
		reply, _, err = db.ExecuteOnce(ctx, pool, cmd, func(ctx context.Context, q *db.Queries) (db.Reply, []db.Message, error) {
			if in.Kind == "manager" {
				return q.SetManager(ctx, cmd, in.DefinitionRequest, *in.Manager)
			}
			if in.Kind == "grant" {
				return q.SetGrant(ctx, cmd, in.DefinitionRequest, *in.Grant)
			}
			if in.Kind == "caller" {
				return q.SetCaller(ctx, cmd, in.DefinitionRequest, *in.Caller)
			}
			view, err := q.Definition(ctx, ws, owner, in.DefinitionRequest)
			if err != nil {
				return db.Reply{}, nil, err
			}
			data, err := json.Marshal(view)
			return db.Reply{Status: 200, Body: data}, nil, err
		})
		result = reply.Body
	default:
		w.WriteHeader(400)
		return
	}
	if err != nil {
		code := db.DefinitionStatus(err)
		w.WriteHeader(code)
		if code == 422 {
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		}
		return
	}
	w.Write(result)
}
