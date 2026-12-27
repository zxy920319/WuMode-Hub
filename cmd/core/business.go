package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Business requests use the same project, actor and session as the grant.
// A task cannot supply a different project, a role, a handler or a URL.
func strictBusiness(raw []byte, target any) bool {
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(target) == nil && dec.Decode(new(any)) == io.EOF
}

type businessHTTPError int

func (e businessHTTPError) Error() string { return http.StatusText(int(e)) }

type serviceReply struct {
	bytes.Buffer
	header http.Header
	status int
}

func (b *serviceReply) Header() http.Header {
	if b.header == nil {
		b.header = make(http.Header)
	}
	return b.header
}
func (b *serviceReply) WriteHeader(code int) { b.status = code }
func (b *serviceReply) result() (any, error) {
	if b.status >= 400 {
		return nil, businessHTTPError(b.status)
	}
	if b.Len() == 0 {
		return map[string]bool{"ok": true}, nil
	}
	if !json.Valid(b.Bytes()) {
		return nil, businessHTTPError(503)
	}
	return json.RawMessage(b.Bytes()), nil
}

func (s *ownerServer) business(w http.ResponseWriter, r *http.Request, in remote.Request, out remote.Response, actor uuid.UUID, guard func(context.Context, *db.Queries) error) {
	w.Header().Set("Cache-Control", "private, no-store")
	var task businessTask
	if !uniqueBusinessJSON(in.Task) || !strictBusiness(in.Task, &task) || in.Object != uuid.Nil || in.Version != 0 {
		w.WriteHeader(400)
		return
	}
	rule, ok := businessRules[task.Operation]
	if !ok || rule.write != (in.Key != uuid.Nil) {
		w.WriteHeader(400)
		return
	}
	if task.Operation == "workspace.record" {
		var c panelCommand
		if !strictBusiness(task.Input, &c) {
			w.WriteHeader(400)
			return
		}
		switch c.Kind {
		case "approved", "rejected", "deferred":
			rule.confirm = true
		}
	}
	if !rule.confirm && task.Decision != uuid.Nil {
		w.WriteHeader(400)
		return
	}
	var lookup uuid.UUID
	if task.CheckDecision != nil && (!rule.confirm || task.Decision != uuid.Nil ||
		json.Unmarshal(task.CheckDecision, &lookup) != nil || lookup == uuid.Nil) {
		w.WriteHeader(400)
		return
	}
	ctx, ws, p := r.Context(), s.store.Workspace, in.Project
	check := func(ctx context.Context, q *db.Queries) error {
		err := guard(ctx, q)
		if errors.Is(err, pgx.ErrNoRows) {
			return businessHTTPError(403)
		}
		return err
	}
	cmd := db.Command{WorkspaceID: ws, ProjectID: p, ActorID: actor, SessionID: &out.Session, Key: in.Key, Operation: "POST /remote/v1/manage/business", Payload: in.Task}
	execute := func(ctx context.Context, tx pgx.Tx) (db.Reply, []db.Message, error) {
		if rule.confirm {
			if err := approveBusinessOperation(ctx, tx, cmd, task); err != nil {
				return db.Reply{}, nil, err
			}
		}
		var result any
		var messages []db.Message
		var err error
		if action, isCalendar := strings.CutPrefix(task.Operation, "calendar.personal."); isCalendar {
			result, messages, err = s.businessCalendar(ctx, tx, actor, p, in.Key, action, task.Input)
		} else {
			result, err = s.projectBusiness(r, tx, cmd, out.Device, task)
		}
		if err != nil {
			return db.Reply{}, nil, err
		}
		raw, err := json.Marshal(result)
		return db.Reply{Status: 200, Body: raw}, messages, err
	}
	var reply db.Reply
	var err error
	switch {
	case rule.confirm && task.Decision == uuid.Nil:
		err = pgx.BeginFunc(ctx, s.store.Pool, func(tx pgx.Tx) error {
			if e := check(ctx, db.New(tx)); e != nil {
				return e
			}
			if lookup != uuid.Nil {
				var err error
				reply.Body, err = checkBusinessDecision(ctx, tx, cmd, out.Device, task, lookup)
				return err
			}
			data, e := requestBusinessDecision(ctx, tx, cmd, out.Device, task)
			reply.Body = data
			return e
		})
	case rule.write:
		reply, _, err = db.ExecuteCheckedTx(ctx, s.store.Pool, cmd, check, execute)
	default:
		err = pgx.BeginFunc(ctx, s.store.Pool, func(tx pgx.Tx) error {
			if e := check(ctx, db.New(tx)); e != nil {
				return e
			}
			var e error
			reply, _, e = execute(ctx, tx)
			return e
		})
	}
	var status businessHTTPError
	switch {
	case errors.As(err, &status):
		w.WriteHeader(int(status))
	case errors.Is(err, db.ErrInvalidCommand):
		w.WriteHeader(400)
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, db.ErrKeyReused):
		w.WriteHeader(409)
	case err != nil:
		w.WriteHeader(503)
	default:
		out.Context = reply.Body
		_ = json.NewEncoder(w).Encode(out)
	}
}

func (s *ownerServer) projectBusiness(r *http.Request, tx pgx.Tx, cmd db.Command, device uuid.UUID, t businessTask) (any, error) {
	ctx, ws, p := r.Context(), cmd.WorkspaceID, cmd.ProjectID
	var raw json.RawMessage
	var b serviceReply
	scan := func(sql string, args ...any) (any, error) {
		if err := tx.QueryRow(ctx, sql, args...).Scan(&raw); err != nil {
			return nil, err
		}
		return raw, nil
	}
	switch t.Operation {
	case "home.health":
		return s.homeHealth(ctx), nil
	case "board.properties", "board.save_properties":
		var c propertyCommand
		if !strictBusiness(t.Input, &c) || c.Project != uuid.Nil || c.Version < 0 || (t.Operation == "board.properties") != (c.Data == nil) {
			return nil, db.ErrInvalidCommand
		}
		c.Project = p
		s.properties(&b, r, tx, c)
		return b.result()
	case "board.launch":
		var v struct{ Ticket, Session uuid.UUID }
		if !strictBusiness(t.Input, &v) || v.Session == uuid.Nil || v.Ticket == uuid.Nil {
			return nil, db.ErrInvalidCommand
		}
		var own bool
		if err := tx.QueryRow(ctx, "SELECT actor_id=$4 FROM collaboration_sessions WHERE workspace_id=$1 AND project_id=$2 AND id=$3", ws, p, v.Session, cmd.ActorID).Scan(&own); err != nil || !own {
			return nil, businessHTTPError(403)
		}
		s.issueLaunch(&b, r, p, v.Ticket, v.Session, device)
		return b.result()
	case "board.stream":
		// Versions are local to each ticket. Compare full snapshots by id.
		if !strictBusiness(t.Input, &struct{}{}) {
			return nil, db.ErrInvalidCommand
		}
		return scan(`SELECT coalesce(json_agg(e),'[]') FROM (SELECT n.ticket_key,w.id,w.state,w.row_version FROM ticket_work w JOIN ticket_numbers n USING(workspace_id,project_id) WHERE n.ticket_id=w.id AND w.workspace_id=$1 AND w.project_id=$2 ORDER BY w.id) e`, ws, p)
	case "pending.list":
		var v struct{ Today string }
		if !strictBusiness(t.Input, &v) {
			return nil, db.ErrInvalidCommand
		}
		if v.Today == "" {
			v.Today = time.Now().UTC().Format(time.DateOnly)
		}
		if _, e := time.Parse(time.DateOnly, v.Today); e != nil {
			return nil, db.ErrInvalidCommand
		}
		return scan(`SELECT coalesce(json_agg(i ORDER BY kind,due,ticket_key),'[]') FROM (
  SELECT w.project_id,n.ticket_key,w.id,w.state,w.due_date AS due,
  CASE WHEN EXISTS (SELECT FROM assistant_dispatches a JOIN executions e ON e.workspace_id=a.workspace_id AND e.project_id=a.project_id AND e.id=a.execution AND e.state='active' JOIN assistant_devices d ON (a.workspace_id,a.project_id,a.device_id)=(d.workspace_id,d.project_id,d.device_id) WHERE (a.workspace_id,a.project_id,a.ticket_id)=(w.workspace_id,w.project_id,w.id) AND a.state='claimed' AND a.phase IN ('needs_input','retryable','paused') AND d.revoked_at IS NULL) THEN 0
  WHEN w.state='blocked' THEN 1 WHEN w.due_date<=$2::date THEN 2 END AS kind
  FROM ticket_work w JOIN projects p ON (w.workspace_id,w.project_id)=(p.workspace_id,p.id) JOIN ticket_numbers n ON (w.workspace_id,w.project_id,w.id)=(n.workspace_id,n.project_id,n.ticket_id)
  WHERE w.workspace_id=$1 AND NOT p.archived AND w.state NOT IN ('cancelled','done')) i WHERE kind IS NOT NULL`, ws, v.Today)
	case "reviews.list":
		return scan(`SELECT coalesce(json_agg(r),'[]') FROM (SELECT ticket_id,kind,note,recorded_at,ticket_version,request_id FROM result_reviews WHERE workspace_id=$1 AND project_id=$2 ORDER BY recorded_at DESC)r`, ws, p)
	case "reviews.get":
		var v struct{ Ticket uuid.UUID }
		if !strictBusiness(t.Input, &v) || v.Ticket == uuid.Nil {
			return nil, db.ErrInvalidCommand
		}
		s.readReviews(&b, r, tx, p, v.Ticket)
		return b.result()
	case "workspace.timeline":
		return scan(projectTimeline, ws, p)
	case "workspace.pull_links":
		return pullLinks(ctx, tx, ws, p)
	case "workspace.changes":
		return s.changes(ctx, p, 0)
	case "workspace.records":
		return scan(db.BoardView+recordList, ws, p)
	case "workspace.archives":
		return scan(archiveSQL, ws, p)
	case "workspace.retro_get":
		var v struct {
			ID, TicketID uuid.UUID
			Revision     int64
		}
		if !strictBusiness(t.Input, &v) || (v.ID == uuid.Nil) == (v.TicketID == uuid.Nil) || v.Revision < 0 {
			return nil, db.ErrInvalidCommand
		}
		result, err := scan(retroDetail, ws, p, uuid.NullUUID{UUID: v.ID, Valid: v.ID != uuid.Nil}, uuid.NullUUID{UUID: v.TicketID, Valid: v.TicketID != uuid.Nil}, v.Revision)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, businessHTTPError(404)
		}
		return result, err
	case "workspace.retro_list":
		return scan(`SELECT coalesce(json_agg(r ORDER BY recorded_at DESC),'[]') FROM (SELECT id,revision,report,recorded_at FROM retrospectives WHERE workspace_id=$1 AND project_id=$2)r`, ws, p)
	case "workspace.project_get":
		return scan(`SELECT row_to_json(r) FROM (SELECT id,project_key AS key,name,description,default_ticket_type AS kind,category,background,dimming,row_version AS version FROM projects WHERE workspace_id=$1 AND id=$2)r`, ws, p)
	}
	if action, isPanel := strings.CutPrefix(t.Operation, "workspace."); isPanel {
		var c panelCommand
		if !strictBusiness(t.Input, &c) || c.Version < 0 || c.Project != uuid.Nil || c.Action != "" || utf8.RuneCountInString(c.Name) > 200 || utf8.RuneCountInString(c.Title) > 200 || len(c.Body) > 1<<20 || strings.ContainsRune(c.Title+c.Body+c.Name+c.Note+c.Description, 0) {
			return nil, db.ErrInvalidCommand
		}
		if action == "project" && (c.Version == 0 || c.Archived || c.Repository != nil) {
			return nil, db.ErrInvalidCommand
		}
		c.Project, c.Action = p, action
		_, err := s.panelMutation(ctx, tx, cmd.ActorID, c)
		return map[string]any{"ok": true, "id": c.ID}, err
	}
	if op, assistant := strings.CutPrefix(t.Operation, "assistant."); assistant {
		var a assistantInput
		if !strictBusiness(t.Input, &a) || a.ProjectID != uuid.Nil || a.Action != "" || a.ConfirmDevelopment {
			return nil, db.ErrInvalidCommand
		}
		if operation, specific := strings.CutPrefix(op, "projectHealth."); specific {
			op = "projectHealth"
			a.Operation = operation
		}
		if op == "cancelDevelopment" || op == "answerDevelopment" || op == "controlDevelopment" {
			if a.RequestID == uuid.Nil {
				return nil, db.ErrInvalidCommand
			}
		} else {
			if a.RequestID != uuid.Nil {
				return nil, db.ErrInvalidCommand
			}
			a.RequestID = cmd.Key
		}
		a.Action, a.ProjectID = op, p
		a.ConfirmDevelopment = op == "develop"
		nested, err := tx.Begin(ctx)
		if err != nil {
			return nil, err
		}
		defer nested.Rollback(ctx)
		s.assistantOperation(&b, r, nested, cmd.ActorID, a)
		return b.result()
	}
	return nil, db.ErrInvalidCommand
}

// Refuse ambiguous objects before Go's case-insensitive struct mapping or
// PostgreSQL JSONB can collapse duplicate fields. Numbers keep their precision.
func uniqueBusinessJSON(raw []byte) bool {
	if !utf8.Valid(raw) {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value func(int) bool
	value = func(depth int) bool {
		if depth > 64 {
			return false
		}
		tok, err := dec.Token()
		if err != nil {
			return false
		}
		delim, ok := tok.(json.Delim)
		if !ok {
			return true
		}
		seen := map[string]bool{}
		for dec.More() {
			if delim == '{' {
				field, err := dec.Token()
				key, ok := field.(string)
				if err != nil || !ok {
					return false
				}
				key = strings.Map(func(r rune) rune {
					for {
						next := unicode.SimpleFold(r)
						if next <= r {
							return next
						}
						r = next
					}
				}, key)
				if seen[key] {
					return false
				}
				seen[key] = true
			}
			if !value(depth + 1) {
				return false
			}
		}
		_, err = dec.Token()
		return err == nil
	}
	return value(0) && dec.Decode(new(any)) == io.EOF
}
