package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

// businessCalendar runs inside the grant-checked command transaction. The
// caller supplies the real actor and session to the receipt. The owner here
// identifies the calendar resource only. Live notifications also require
// the caller's separate owner-confirmation check.
func (s *ownerServer) businessCalendar(ctx context.Context, tx pgx.Tx, actor, project, key uuid.UUID, action string, input json.RawMessage) (any, []db.Message, error) {
	if len(input) > 16384 || actor == uuid.Nil || project == uuid.Nil || (key == uuid.Nil) != (action == "agenda") {
		return nil, nil, db.ErrInvalidCommand
	}
	v := calendarView{tx: tx, workspace: s.store.Workspace, project: project, messengerRunning: s.messengerRunning.Load()}
	err := tx.QueryRow(ctx, `SELECT o.id FROM projects p
 JOIN actors o ON o.workspace_id=p.workspace_id AND o.role='owner' AND NOT o.disabled
 JOIN actors a ON a.workspace_id=p.workspace_id AND a.id=$3 AND a.role='agent' AND NOT a.disabled
 WHERE p.workspace_id=$1 AND p.id=$2 AND NOT p.archived FOR SHARE OF p,o,a`, v.workspace, project, actor).Scan(&v.owner)
	if err != nil {
		return nil, nil, err
	}
	decode := func(target any) bool {
		d := json.NewDecoder(bytes.NewReader(input))
		d.DisallowUnknownFields()
		return d.Decode(target) == nil && d.Decode(new(any)) == io.EOF
	}
	if action == "agenda" {
		window := struct {
			From string
			Days int
		}{Days: 42}
		if !decode(&window) || window.Days < 1 || window.Days > 42 {
			return nil, nil, db.ErrInvalidCommand
		}
		from, e := time.Parse(time.DateOnly, window.From)
		if e != nil || from.Year() < 1 || from.Year() > 9998 {
			return nil, nil, db.ErrInvalidCommand
		}
		rows, e := v.list(ctx, from, window.Days)
		if e != nil {
			return nil, nil, e
		}
		return map[string]any{"rows": rows}, nil, nil
	}
	// An omitted Project field on edit must not move an existing entry
	// from its project into the personal calendar.
	var request struct {
		calendarRow
		Project *bool
	}
	if !decode(&request) {
		return nil, nil, db.ErrInvalidCommand
	}
	row := request.calendarRow
	if request.Project != nil {
		row.Project = *request.Project
	}
	switch action {
	case "create":
		if row.ID != uuid.Nil || row.Version != 0 || row.Occurrence != nil {
			return nil, nil, db.ErrInvalidCommand
		}
	case "due":
		if row.ID == uuid.Nil || row.Version < 1 || row.Occurrence != nil || row.Kind != "" && row.Kind != "ticket" {
			return nil, nil, db.ErrInvalidCommand
		}
	case "edit", "delete", "move", "complete", "skip", "reopen", "future", "rename", "notify", "remind":
		if row.ID == uuid.Nil || row.Version < 1 {
			return nil, nil, db.ErrInvalidCommand
		}
		var kind string
		var linked bool
		// Serialize item/slot changes and reminder deduplication through one lock.
		err = tx.QueryRow(ctx, `SELECT kind,project_id IS NOT NULL FROM calendar_items
 WHERE workspace_id=$1 AND owner_id=$2 AND id=$3 AND row_version=$4
 AND (project_id IS NULL OR project_id=$5) AND NOT archived FOR UPDATE`,
			v.workspace, v.owner, row.ID, row.Version, v.project).Scan(&kind, &linked)
		if err != nil {
			return nil, nil, err
		}
		if row.Kind != "" && row.Kind != kind || row.Occurrence != nil && (row.SlotVersion < 1 || kind != "recurring_task") {
			return nil, nil, db.ErrInvalidCommand
		}
		row.Kind = kind
		if request.Project == nil {
			row.Project = linked
		}
		if action == "notify" && !v.messengerRunning {
			return nil, nil, db.ErrInvalidCommand
		}
	default:
		return nil, nil, db.ErrInvalidCommand
	}
	q := db.New(tx)
	var saved db.CalendarItem
	result := map[string]any{}
	var messages []db.Message
	v.stage = func(r db.Reminder, policy db.ReminderPolicy) error {
		id, staged, e := q.StageReminder(ctx, r, policy)
		if e != nil {
			return e
		}
		messages = staged
		result["reminder_id"], result["channel"], result["scheduled_at"] = id, r.Channel, r.Due
		return nil
	}
	if err = v.applyChange(ctx, q, action, row, &saved); err != nil {
		if errors.Is(err, invalidCalendar) {
			return nil, nil, db.ErrInvalidCommand
		}
		return nil, nil, err
	}
	if saved.ID != uuid.Nil {
		row.ID = saved.ID
	}
	result["id"] = row.ID
	var version int64
	if action == "due" {
		err = tx.QueryRow(ctx, "SELECT row_version FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id=$3", v.workspace, v.project, row.ID).Scan(&version)
	} else {
		err = tx.QueryRow(ctx, "SELECT row_version FROM calendar_items WHERE workspace_id=$1 AND owner_id=$2 AND id=$3", v.workspace, v.owner, row.ID).Scan(&version)
	}
	if err != nil {
		return nil, nil, err
	}
	result["version"] = version
	if row.Occurrence != nil && action != "delete" {
		var slot int64
		err = tx.QueryRow(ctx, "SELECT row_version FROM calendar_occurrences WHERE workspace_id=$1 AND owner_id=$2 AND series_id=$3 AND id=$4 AND NOT withdrawn", v.workspace, v.owner, row.ID, *row.Occurrence).Scan(&slot)
		if err != nil {
			return nil, nil, err
		}
		result["occurrence"], result["slot_version"] = *row.Occurrence, slot
	}
	return result, messages, nil
}
