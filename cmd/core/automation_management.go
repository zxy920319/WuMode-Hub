package main

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
)

func (s *ownerServer) manageAutomation(ctx context.Context, cmd db.Command, m db.Management, auth func(context.Context, *db.Queries) error) (any, error) {
	pool := s.store.Pool
	guard := func(ctx context.Context, q *db.Queries) error {
		if auth != nil {
			if err := auth(ctx, q); err != nil {
				return err
			}
		}
		return q.CheckManagement(ctx, cmd, m)
	}
	switch m.Kind {
	case "run":
		in := m.Request
		if in == nil || in.Ticket == uuid.Nil || cmd.ProjectID == uuid.Nil {
			return nil, db.ErrInvalidCommand
		}
		// A monitor never inherits the original caller or device identity.
		access := db.RunAccess{Workspace: cmd.WorkspaceID, Project: cmd.ProjectID, Actor: cmd.ActorID, Lease: time.Minute}
		access.Check = func(ctx context.Context, q *db.Queries, run a.Run, action string) error {
			if run.Ticket != in.Ticket {
				return a.Denied
			}
			return guard(ctx, q)
		}
		switch in.Action {
		case "get":
			v, err := db.ReadAutomation(ctx, pool, access, in.Run, in.Cursor, false)
			if err != nil {
				return nil, err
			}
			rights, err := db.New(pool).ManagementRights(ctx, cmd.WorkspaceID, cmd.ProjectID, cmd.ActorID, cmd.SessionID, m.Access)
			v.Describe(slices.Contains(rights, "control"), false)
			return v, err
		case "pause", "resume", "retry", "supplement", "cancel":
			return db.RunAutomation(ctx, pool, access, cmd.Key, *in)
		default:
			return nil, a.Denied
		}
	case "draft", "publish", "select", "disable":
		cmd.Operation = "POST /remote/v1/manage/automation"
		reply, _, err := db.ExecuteChecked(ctx, pool, cmd, guard, func(ctx context.Context, q *db.Queries) (db.Reply, []db.Message, error) {
			value, err := q.Management(ctx, cmd, m)
			if err != nil {
				return db.Reply{}, nil, err
			}
			data, err := json.Marshal(value)
			return db.Reply{Status: 200, Body: data}, nil, err
		})
		return json.RawMessage(reply.Body), err
	default:
		var result any
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			q := db.New(tx)
			if err := guard(ctx, q); err != nil {
				return err
			}
			var err error
			result, err = q.Management(ctx, cmd, m)
			return err
		})
		return result, err
	}
}
func (s *ownerServer) ownerPanel(w http.ResponseWriter, r *http.Request, owner, project uuid.UUID, in db.DefinitionRequest, offset int) {
	result, err := s.manageAutomation(r.Context(), db.Command{WorkspaceID: s.store.Workspace, ProjectID: project, ActorID: owner}, db.Management{DefinitionRequest: in, Offset: offset}, nil)
	if err != nil {
		automationFailure(w, err)
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}
