package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// input projects only the fields needed to append a tag. Imported cards
// may carry tags and priority outside the canonical ticket definition.
func (x *runner) input(refresh bool) (BoardEdit, error) {
	w, p, t := x.Workspace, x.Project, x.run.Ticket
	var e BoardEdit
	e.ID, e.Project = t, p
	var captureOnly bool
	err := x.q.db.QueryRow(x.ctx, TicketView+`SELECT tw.row_version, c.id IS NOT NULL AND ed.ticket IS NULL,
 coalesce(ed.ticket->>'title',c.title,l.record->>'title',''),
 coalesce(ed.ticket->'definition'->>'description',l.record->'definition'->>'description',''),
 coalesce(ed.ticket->>'priority',l.record->>'priority',''),
 coalesce(nullif((ed.ticket->'tags')::text,'null')::jsonb,nullif((l.record->'tags')::text,'null')::jsonb,'[]'::jsonb)
 FROM ticket_work tw LEFT JOIN edits ed ON ed.ticket_id=tw.id
 LEFT JOIN owner_captures c ON (c.workspace_id,c.project_id,c.id)=(tw.workspace_id,tw.project_id,tw.id)
 LEFT JOIN workspace_evidence l ON l.workspace_id=tw.workspace_id AND l.collection='tickets' AND l.source_id=tw.id::text AND l.record->>'project_id'=tw.project_id::text
 WHERE tw.workspace_id=$1 AND tw.project_id=$2 AND tw.id=$3 AND tw.state IN ('todo','backlog','in_progress','blocked')
 AND NOT coalesce((ed.ticket->>'board_archive')::boolean,false)
 AND NOT coalesce((l.record->>'archived')::boolean,false) AND (c.id IS NOT NULL OR l.source_id IS NOT NULL)
 FOR UPDATE OF tw`, w, p, t).Scan(&e.Version, &captureOnly, &e.Title, &e.Description, &e.Priority, &e.Tags)
	if err != nil {
		return e, err
	}
	current, err := x.q.LiveContext(x.ctx, RemoteContextParams{WorkspaceID: w, ProjectID: p, ID: t})
	// A quick capture has a row version but no requirements snapshot yet.
	if err != nil && !(captureOnly && errors.Is(err, pgx.ErrNoRows)) {
		return e, err
	}
	progress := &x.run.Progress
	if !refresh && (progress.Input != e.Version || progress.Snapshot != current.SnapshotID) {
		if progress.Planning != nil {
			changes, _, err := x.differences()
			if err != nil {
				return e, err
			}
			if len(changes) == 0 {
				return e, nil
			}
		}
		return e, a.Changed
	}
	progress.Input, progress.Snapshot = e.Version, current.SnapshotID
	return e, nil
}

func (x *runner) label(step string) error {
	e, err := x.input(false)
	if err != nil {
		return err
	}
	label := x.run.Progress.Parameters.Label
	if err = x.q.AutomationLabel(x.ctx, x.Workspace, x.Project, label); err != nil {
		return err
	}
	if slices.Contains(e.Tags, label) {
		if x.run.Progress.Batch != nil {
			x.run.Progress.Batch.Label = "unchanged"
		}
		return x.event(step, "unchanged", nil, label)
	}
	e.Tags = append(e.Tags, label)
	e.Request = uuid.New()
	if !e.Valid() {
		return ErrInvalidCommand
	}
	effect, err := x.q.commitRunEdit(x.ctx, x.RunAccess, e, x.run.ID)
	if err != nil {
		return err
	}
	if _, err = x.input(true); err != nil {
		return err
	}
	if x.run.Progress.Batch != nil {
		x.run.Progress.Batch.Label = "added"
	}
	return x.event(step, "label_added", &effect, map[string]any{"label": label, "before": e.Version, "after": e.Version + 1, "ticket_id": e.ID})
}

// Commit the ordinary board command receipt so existing board, edit history
// and context readers see exactly the same edit. The automation event links
// the receipt to the real initiator and run. Never give an agent Owner mode.
func (q *Queries) commitRunEdit(ctx context.Context, access RunAccess, e BoardEdit, parent uuid.UUID) (uuid.UUID, error) {
	id := uuid.New()
	cmd := Command{WorkspaceID: access.Workspace, ProjectID: e.Project, ActorID: access.Actor, SessionID: access.Session, Key: e.Request}
	var reply Reply
	var err error
	var session pgtype.UUID
	if access.Session != nil {
		session = pgtype.UUID{Bytes: *access.Session, Valid: true}
		cmd.Operation = "POST /remote/v1/manage/task/" + e.ID.String()
		raw, _ := json.Marshal(e)
		version := e.Version
		if e.Create {
			version = 0
		}
		req := remote.Request{Kind: "task", Project: e.Project, Key: e.Request, Object: e.ID, Version: version, Task: raw}
		cmd.Payload, _ = json.Marshal(req)
		reply, _, err = q.ManageProject(ctx, cmd, req)
	} else {
		var owner bool
		err = q.db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM actors a WHERE a.workspace_id=$1 AND a.id=$2 AND NOT a.disabled AND (a.role='owner' OR EXISTS(SELECT FROM automation_grants g WHERE g.workspace_id=$1 AND g.project_id=$3 AND g.writer=a.id AND g.enabled AND g.until_at>clock_timestamp())))", access.Workspace, access.Actor, e.Project).Scan(&owner)
		if err != nil {
			return id, err
		}
		if !owner {
			return id, a.Denied
		}
		cmd.Operation = "POST /app/board/edit/" + e.ID.String()
		cmd.Payload, _ = json.Marshal(e)
		if e.Create {
			if err = q.CaptureBoardTask(ctx, access.Workspace, access.Actor, e); err != nil {
				return id, err
			}
		}
		e.automationWriter = access.Actor
		reply, _, err = q.applyBoardEdit(ctx, access.Workspace, e, false, false)
	}
	if err != nil {
		return id, err
	}
	if reply.ETag == "" {
		return id, fmt.Errorf("missing automation board receipt")
	}
	digest, err := requestDigest(cmd.Payload)
	if err != nil {
		return id, err
	}
	if reply.Body == nil {
		reply.Body = []byte{}
	}
	err = q.saveCommand(ctx, saveCommandParams{ID: id, WorkspaceID: access.Workspace, ProjectID: e.Project, ActorID: access.Actor, SessionID: session, Operation: cmd.Operation, RequestKey: e.Request, RequestHash: digest[:], StatusCode: reply.Status, Response: reply.Body, Etag: reply.ETag})
	if err == nil && reply.delta != nil {
		err = q.matchLabels(ctx, cmd, id, *reply.delta, parent)
	}
	return id, err
}
