package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/compat"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

func automationFailure(w http.ResponseWriter, err error) {
	status, code := 503, "unavailable"
	var fault a.Fault
	var invalid db.InvalidDefinition
	switch {
	case errors.Is(err, a.Denied):
		status, code = 403, string(a.Denied)
	case errors.Is(err, db.ErrKeyReused):
		status, code = 409, "request_conflict"
	case errors.Is(err, db.ErrInvalidCommand):
		status, code = 400, "invalid_request"
	case errors.As(err, &invalid):
		status, code = 422, "invalid_mapping"
	case errors.Is(err, pgx.ErrNoRows):
		status, code = 404, "unavailable"
	case errors.As(err, &fault):
		status, code = 409, string(fault)
		if strings.HasPrefix(code, "invalid_output.") {
			status = 422
		}
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}

func (s *ownerServer) callerAutomation(w http.ResponseWriter, r *http.Request, in remote.Request, out remote.Response, actor, grant uuid.UUID, recheck func(context.Context, *db.Queries) error) {
	w.Header().Set("Cache-Control", "no-store")
	var request a.Request
	if len(in.Task) > 64<<10 || a.Strict(in.Task, &request) != nil || in.TicketKey != "" || in.Ticket != uuid.Nil || in.Object != uuid.Nil {
		w.WriteHeader(400)
		return
	}
	ctx, ws, pool := r.Context(), s.store.Workspace, s.store.Pool
	lease := 30 * time.Minute
	if configured := compat.Getenv("WUMODE_CALLER_LEASE"); configured != "" {
		var err error
		lease, err = time.ParseDuration(configured)
		if err != nil || lease <= 0 {
			w.WriteHeader(503)
			return
		}
	}
	connection := db.AutomationAccess{Device: out.Device, Grant: grant}
	access := db.RunAccess{Workspace: ws, Project: in.Project, Actor: actor, Session: &out.Session, Lease: lease}
	access.Check = func(ctx context.Context, q *db.Queries, run a.Run, action string) error {
		if err := recheck(ctx, q); err != nil {
			return err
		}
		return q.PermitCaller(ctx, ws, in.Project, out.Session, actor, connection, run)
	}
	var value any
	var err error
	switch request.Action {
	case "admin":
		var m db.Management
		if a.Strict(request.Admin, &m) != nil || m.Key != uuid.Nil {
			w.WriteHeader(400)
			return
		}
		m.Access = connection
		value, err = s.manageAutomation(ctx, db.Command{WorkspaceID: ws, ProjectID: in.Project, ActorID: actor, SessionID: &out.Session, Key: in.Key, Payload: in.Task}, m, recheck)
	case "discover":
		var catalog json.RawMessage
		err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			q := db.New(tx)
			if err := recheck(ctx, q); err != nil {
				return err
			}
			business, e := q.HasBusinessAccess(ctx, ws, out.Device, actor, grant)
			if e != nil {
				return e
			}
			catalog, e = q.CallerCatalog(ctx, ws, in.Project, out.Session, business)
			return e
		})
		value = map[string]any{"protocol_version": a.Protocol, "definitions": catalog, "actions": []string{"invoke", "get", "next", "step", "submit", "pause", "resume", "retry", "supplement", "cancel", "reconcile", "delivery", "admin"}}
	case "get", "step":
		var v a.View
		v, err = db.ReadAutomation(ctx, pool, access, request.Run, request.Cursor, request.Action == "step")
		value = v
	case "delivery":
		value, err = db.DeliverNotice(ctx, pool, access, nil, request.Run, configuredNotice())
	case "reconcile":
		var id uuid.UUID
		err = pool.QueryRow(ctx, `SELECT run_id FROM automation_commands WHERE workspace_id=$1 AND project_id=$2 AND session_id=$3 AND actor_id=$4 AND request_id=$5 AND operation='invoke'`, ws, in.Project, out.Session, actor, in.Key).Scan(&id)
		if err == nil {
			value, err = db.ReadAutomation(ctx, pool, access, id, 0, false)
		}
	case "invoke", "next", "submit", "pause", "resume", "cancel", "retry", "supplement":
		var receipt a.Receipt
		receipt, err = db.RunAutomation(ctx, pool, access, in.Key, request)
		value = receipt
		if err == nil && receipt.Status == "queued" && request.Action == "submit" {
			// Return the stable command receipt even if the receiver is offline.
			_, _ = db.DeliverNotice(ctx, pool, access, nil, receipt.ID, configuredNotice())
		}
	default:
		err = db.ErrInvalidCommand
	}
	if err != nil {
		automationFailure(w, err)
		return
	}
	out.Context, err = json.Marshal(value)
	if err != nil {
		w.WriteHeader(500)
		return
	}
	_ = json.NewEncoder(w).Encode(out)
}

// The owner can inspect redacted history and stop remaining work even
// after revoking caller access. Never expose a caller prompt via this view.
func (s *ownerServer) ownerAutomationRun(w http.ResponseWriter, r *http.Request, owner, project, key uuid.UUID, kind string, in a.Request, offset int) {
	ctx, ws, pool := r.Context(), s.store.Workspace, s.store.Pool
	access := db.RunAccess{Workspace: ws, Project: project, Actor: owner, Lease: time.Minute}
	access.Check = func(_ context.Context, _ *db.Queries, run a.Run, action string) error {
		if action == "delivery" && run.Ticket == in.Ticket && run.Progress.Notice != nil && run.Progress.Notice.State != "queued" {
			return nil
		}
		deviceRetry := action == "supplement" || action == "retry" || action == "pause" || action == "resume"
		if (!deviceRetry && action != "confirm" && action != "get" && action != "cancel") || run.Ticket != in.Ticket {
			return a.Denied
		}
		return nil
	}
	var result any
	var err error
	switch {
	case in.Ticket == uuid.Nil:
		err = db.ErrInvalidCommand
	case kind == "matches":
		result, err = db.New(pool).TicketMatches(ctx, ws, project, in.Ticket, offset)
	case kind == "runs":
		result, err = db.New(pool).TicketRuns(ctx, ws, project, in.Ticket, offset)
	case in.Action == "delivery":
		result, err = db.DeliverNotice(ctx, pool, access, nil, in.Run, configuredNotice())
	case in.Action == "get":
		var v a.View
		v, err = db.ReadAutomation(ctx, pool, access, in.Run, in.Cursor, false)
		v.Describe(true, true)
		result = v
	case in.Action == "supplement" || in.Action == "pause" || in.Action == "resume" || in.Action == "cancel" || in.Action == "retry" || in.Action == "confirm":
		result, err = db.RunAutomation(ctx, pool, access, key, in)
	default:
		err = db.ErrInvalidCommand
	}
	if err != nil {
		automationFailure(w, err)
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}
