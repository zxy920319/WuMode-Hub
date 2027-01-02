package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"github.com/zxy920319/WuMode-Hub/internal/compat"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/calendar"
)

// The opt-in local calendar preview has its own owner credential. The
// memory fixture's agent credential never grants access to this database.
type calendarView struct {
	tx                        pgx.Tx
	stage                     func(db.Reminder, db.ReminderPolicy) error
	messengerRunning          bool
	pool                      *pgxpool.Pool
	workspace, owner, project uuid.UUID
	token                     string
}

func (v calendarView) store() db.CalendarStore {
	if v.tx != nil {
		return v.tx
	}
	return v.pool
}

func calendarPreview(ctx context.Context, base http.Handler) (http.Handler, func(), error) {
	dsn := os.Getenv("WUMODE_CALENDAR_DATABASE")
	if dsn == "" {
		return base, func() {}, nil
	}
	project, err := uuid.Parse(os.Getenv("WUMODE_CALENDAR_PROJECT"))
	token := os.Getenv("WUMODE_CALENDAR_TOKEN")
	if err != nil || len(token) < 32 || token == os.Getenv("WUMODE_CORE_FIXTURE_TOKEN") {
		return nil, nil, errors.New("invalid calendar configuration")
	}
	pool, err := openDatabase(ctx, dsn)
	if err != nil {
		return nil, nil, errors.New("invalid calendar database")
	}
	view := calendarView{pool: pool, project: project, token: token}
	err = pool.QueryRow(ctx, `SELECT p.workspace_id,a.id FROM projects p JOIN actors a ON a.workspace_id=p.workspace_id
 WHERE p.id=$1 AND NOT p.archived AND a.role='owner' AND NOT a.disabled`, project).Scan(&view.workspace, &view.owner)
	if err != nil {
		pool.Close()
		return nil, nil, errors.New("calendar project unavailable")
	}
	return view.routes(base, "apps/web/calendar-dist"), pool.Close, nil
}

func (v calendarView) routes(base http.Handler, root string) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", base)
	for route, file := range map[string]string{"/calendar": "calendar.html", "/runtime.js": "assets/runtime.js", "/g6.js": "assets/g6.js", "/calendar.js": "assets/calendar.js", "/calendar.css": "calendar.css"} {
		mux.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'")
			http.ServeFile(w, r, root+"/"+file)
		})
	}
	mux.HandleFunc("/calendar/data", v.handle)
	return mux
}

type calendarRow struct {
	TicketKey                                             string          `json:",omitempty"`
	DeliveryDetail                                        json.RawMessage `json:",omitempty"`
	Delivery                                              string
	ID                                                    uuid.UUID
	Occurrence                                            *uuid.UUID
	Version, SlotVersion                                  int64
	Kind, Title, Start, End, Zone, Rule, Status, Original string
	AllDay, Project                                       bool
}

const civilLayout = "2006-01-02T15:04:05.999999"

func rowFor(i db.CalendarItem) calendarRow {
	row := calendarRow{ID: i.ID, Version: i.RowVersion, Kind: i.Kind, Title: i.Title, Start: i.LocalStart.Time.Format(civilLayout), Zone: i.TimeZone, Rule: i.Recurrence.String, AllDay: i.AllDay, Project: i.ProjectID.Valid, Status: "pending"}
	if i.LocalEnd.Valid {
		row.End = i.LocalEnd.Time.Format(civilLayout)
	}
	if i.CompletedAt.Valid {
		row.Status = "completed"
	}
	return row
}

func (v calendarView) list(ctx context.Context, from time.Time, days int) ([]calendarRow, error) {
	return v.scopedList(ctx, from, days, nil)
}
func (v calendarView) scopedList(ctx context.Context, from time.Time, days int, allow func(uuid.UUID, bool) bool) ([]calendarRow, error) {
	q := db.New(v.store())
	end := from.AddDate(0, 0, days)
	start, stop := pgtype.Timestamp{Time: from, Valid: true}, pgtype.Timestamp{Time: end, Valid: true}
	project := pgtype.UUID{Bytes: v.project, Valid: true}
	singles, err := q.CalendarSingles(ctx, db.CalendarSinglesParams{WorkspaceID: v.workspace, OwnerID: v.owner, ProjectID: project, WindowStart: start, WindowEnd: stop})
	if err != nil {
		return nil, err
	}
	rows := make([]calendarRow, 0, len(singles))
	for _, item := range singles {
		if allow != nil && !allow(item.ID, item.ProjectID.Valid) {
			continue
		}
		rows = append(rows, rowFor(item))
	}
	series, err := q.CalendarSeries(ctx, db.CalendarSeriesParams{WorkspaceID: v.workspace, OwnerID: v.owner, ProjectID: project, WindowEnd: stop, WindowStart: start})
	if err != nil {
		return nil, err
	}
	for _, item := range series {
		if allow != nil && !allow(item.ID, item.ProjectID.Valid) {
			continue
		}
		expanded, err := v.seriesRows(ctx, item, from, days)
		if err != nil {
			return nil, err
		}
		rows = append(rows, expanded...)
	}
	if allow != nil {
		return rows, nil
	}
	tickets, err := v.store().Query(ctx, db.BoardView+`SELECT w.id,w.row_version,w.due_date,w.state,n.ticket_key,concat_ws(' · ',n.ticket_key,coalesce(e.ticket->>'title',c.title,r.record->>'title')) FROM ticket_work w
 JOIN ticket_numbers n ON (n.workspace_id,n.project_id,n.ticket_id)=(w.workspace_id,w.project_id,w.id)
 LEFT JOIN edits e ON e.ticket_id=w.id
 LEFT JOIN owner_captures c ON (c.workspace_id,c.project_id,c.id)=(w.workspace_id,w.project_id,w.id)
 LEFT JOIN workspace_evidence r ON r.workspace_id=w.workspace_id AND r.collection='tickets' AND r.source_id=w.id::text AND r.record->>'project_id'=w.project_id::text
 WHERE w.workspace_id=$1 AND w.project_id=$2 AND NOT coalesce((r.record->>'archived')::boolean,false) AND coalesce(e.ticket->>'board_archive','false')<>'true' AND w.state<>'cancelled' AND (due_date IS NULL OR (due_date >= $3 AND due_date < $4)) ORDER BY w.id`, v.workspace, v.project, from, end)
	if err != nil {
		return nil, err
	}
	defer tickets.Close()
	for tickets.Next() {
		row := calendarRow{Project: true, Kind: "ticket", AllDay: true}
		var date pgtype.Date
		var state string
		if err = tickets.Scan(&row.ID, &row.Version, &date, &state, &row.TicketKey, &row.Title); err != nil {
			return nil, err
		}
		row.Status = "pending"
		if state == "done" {
			row.Status = "completed"
		}

		if date.Valid {
			row.Start = date.Time.Format(time.DateOnly)
		}
		rows = append(rows, row)
	}
	if err = tickets.Err(); err != nil {
		return nil, err
	}
	jobs, err := v.store().Query(ctx, `SELECT r.item_id,r.occurrence_id,r.rule,j.state,`+db.ReminderDeliverySQL+`
 FROM calendar_reminders r JOIN outbox_jobs j ON j.workspace_id=r.workspace_id AND j.delivery_key=r.id::text
 WHERE r.workspace_id=$1 AND r.owner_id=$2 AND j.project_id=$3 AND j.topic='calendar.reminder' AND r.channel IN ('local-preview','messenger') ORDER BY r.channel`, v.workspace, v.owner, v.project, v.messengerRunning)
	if err != nil {
		return nil, err
	}
	defer jobs.Close()
	type key struct {
		item, slot uuid.UUID
		rule       string
	}
	statuses := map[key]string{}
	details := map[key]json.RawMessage{}
	for jobs.Next() {
		var k key
		var slot pgtype.UUID
		var status string
		var detail json.RawMessage
		if err = jobs.Scan(&k.item, &slot, &k.rule, &status, &detail); err != nil {
			return nil, err
		}
		k.slot = slot.Bytes
		if k.rule == wasteRule {
			k.rule = reminderRule(1)
		}
		statuses[k] = status
		details[k] = detail
	}
	for n, row := range rows {
		k := key{item: row.ID, rule: reminderRule(row.Version)}
		if row.Occurrence != nil {
			k.slot = *row.Occurrence
			k.rule = reminderRule(row.SlotVersion)
		}
		rows[n].Delivery = statuses[k]
		rows[n].DeliveryDetail = details[k]
	}
	return rows, jobs.Err()
}

var invalidCalendar = errors.New("invalid calendar request")

func (v calendarView) handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if v.token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+v.token)) != 1 {
		w.WriteHeader(401)
		return
	}
	v.authorized(w, r, r.URL.Query().Get("from"))
}
func (v calendarView) authorized(w http.ResponseWriter, r *http.Request, day string) {
	ctx := r.Context()
	var active bool
	err := v.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM projects p JOIN actors a ON a.workspace_id=p.workspace_id WHERE p.workspace_id=$1 AND p.id=$2 AND a.id=$3 AND a.role='owner' AND NOT p.archived AND NOT a.disabled)`, v.workspace, v.project, v.owner).Scan(&active)
	if err != nil || !active {
		w.WriteHeader(403)
		return
	}
	var result []calendarRow
	switch r.Method {
	case "GET":
		from, e := time.Parse(time.DateOnly, day)
		if e != nil || from.Year() < 1 || from.Year() > 9998 {
			w.WriteHeader(400)
			return
		}
		result, err = v.list(ctx, from, 42)
	case "POST":
		var input struct {
			Action    string
			RequestID uuid.UUID
			Row       calendarRow
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil {
			w.WriteHeader(400)
			return
		}
		if v.token == "" && input.Action == "remind" {
			w.WriteHeader(403)
			return
		}
		if v.token == "" && input.Action == "notify" {
			// Only explicit configuration proves that notifications are disabled.
			if os.Getenv("WUMODE_MESSENGER_ENABLED") == "false" {
				w.Header().Set("X-WuMode-Reminder", "disabled")
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			if _, e := os.Stat(producerFile); e != nil || !v.messengerRunning {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
		}
		var saved db.CalendarItem
		var receipt string
		if input.Action == "create" {
			if project := r.Header.Get(compat.ProjectHeader); project != "" && project != v.project.String() {
				w.WriteHeader(http.StatusConflict)
				return
			}
			if input.RequestID == uuid.Nil {
				w.WriteHeader(400)
				return
			}
			payload, _ := json.Marshal(input.Row)
			cmd := db.Command{WorkspaceID: v.workspace, ProjectID: v.project, ActorID: v.owner, Key: input.RequestID, Operation: "POST /app/data/create", Payload: payload}
			var reply db.Reply
			reply, _, err = db.ExecuteOnce(ctx, v.pool, cmd, func(ctx context.Context, q *db.Queries) (db.Reply, []db.Message, error) {
				if e := v.applyChange(ctx, q, input.Action, input.Row, &saved); e != nil {
					return db.Reply{}, nil, e
				}
				return db.Reply{Status: 204, ETag: calendarRevision(saved)}, nil, nil
			})
			receipt = reply.ETag
		} else {
			err = v.applyChange(ctx, db.New(v.pool), input.Action, input.Row, &saved)
			receipt = calendarRevision(saved)
		}
		if err == nil && receipt != "" {
			w.Header().Set(compat.EntryHeader, receipt)
		}
	default:
		w.WriteHeader(405)
		return
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, db.ErrKeyReused):
		w.WriteHeader(409)
	case errors.Is(err, invalidCalendar):
		w.WriteHeader(422)
	case err != nil:
		w.WriteHeader(500)
	case r.Method == "POST":
		w.WriteHeader(204)
	default:
		w.Header().Set(compat.ProjectHeader, v.project.String())
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(result)
	}
}

func parseCivil(s string) (time.Time, error) {
	if len(s) == 10 {
		s += "T00:00"
	}
	if len(s) == 16 {
		s += ":00"
	}
	return time.Parse(civilLayout, s)
}

func (v calendarView) change(ctx context.Context, action string, r calendarRow) error {
	return v.applyChange(ctx, db.New(v.pool), action, r, &db.CalendarItem{})
}

func calendarRevision(item db.CalendarItem) string {
	if item.ID == uuid.Nil {
		return ""
	}
	return item.ID.String() + ":" + strconv.FormatInt(item.RowVersion, 10)
}

func (v calendarView) applyChange(ctx context.Context, q *db.Queries, action string, r calendarRow, saved *db.CalendarItem) error {
	if action == "due" {
		var due pgtype.Date
		if r.Start != "" {
			d, err := time.Parse(time.DateOnly, r.Start)
			if err != nil {
				return invalidCalendar
			}
			due = pgtype.Date{Time: d, Valid: true}
		}
		_, err := q.SetTicketDue(ctx, db.SetTicketDueParams{WorkspaceID: v.workspace, ProjectID: v.project, ID: r.ID, RowVersion: r.Version, DueDate: due})
		return err
	}
	if action != "create" {
		old, err := q.GetCalendarItem(ctx, db.GetCalendarItemParams{WorkspaceID: v.workspace, OwnerID: v.owner, ID: r.ID})
		if err != nil {
			return err
		}
		if old.Archived || old.RowVersion != r.Version || old.ProjectID.Valid && old.ProjectID.Bytes != v.project {
			return pgx.ErrNoRows
		}
		if action == "rename" && old.Kind == "recurring_task" {
			entry := calendar.Entry{Title: strings.TrimSpace(r.Title), Kind: calendar.RecurringTask, Start: old.LocalStart.Time, Zone: old.TimeZone, AllDay: old.AllDay, Recurrence: old.Recurrence.String}
			if entry.Validate() != nil {
				return invalidCalendar
			}
			_, err = q.ChangeEntry(ctx, db.CalendarWrite{WorkspaceID: v.workspace, OwnerID: v.owner, ID: old.ID, ProjectID: old.ProjectID, Entry: entry}, old.RowVersion)
			return err
		}
		if action == "notify" {
			if v.token != "" {
				return invalidCalendar
			}
			if _, err := os.Stat(producerFile); err != nil {
				return invalidCalendar
			}
			return v.remind(ctx, old, r, true)
		}
		if action == "remind" {
			return v.remind(ctx, old, r, false)
		}
		if old.Kind != r.Kind {
			return invalidCalendar
		}
	}
	switch action {
	case "delete":
		_, err := q.ArchiveCalendarItem(ctx, db.ArchiveCalendarItemParams{WorkspaceID: v.workspace, OwnerID: v.owner, ID: r.ID, RowVersion: r.Version})
		return err
	case "complete", "skip", "reopen":
		stamp := pgtype.Timestamptz{Time: time.Now(), Valid: action == "complete"}
		if r.Occurrence != nil {
			if action == "reopen" {
				return invalidCalendar
			}
			status := "completed"
			if action == "skip" {
				status = "skipped"
			}
			_, err := q.SetOccurrenceStatus(ctx, db.SetOccurrenceStatusParams{WorkspaceID: v.workspace, OwnerID: v.owner, SeriesID: r.ID, ID: *r.Occurrence, RowVersion: r.SlotVersion, Status: status, CompletedAt: stamp})
			return err
		}
		if action == "skip" {
			return invalidCalendar
		}
		_, err := q.SetPersonalTaskCompletion(ctx, db.SetPersonalTaskCompletionParams{WorkspaceID: v.workspace, OwnerID: v.owner, ID: r.ID, RowVersion: r.Version, CompletedAt: stamp})
		return err
	case "move", "future":
		local, err := parseCivil(r.Start)
		if err != nil || r.Occurrence == nil {
			return invalidCalendar
		}
		change := db.ScheduleChange{OccurrenceID: *r.Occurrence, OccurrenceVersion: r.SlotVersion, SeriesVersion: r.Version, Local: local}
		if action == "future" {
			if r.Rule == "" {
				return invalidCalendar
			}
			change.FutureRule = r.Rule
		}
		scope := db.SeriesScope{WorkspaceID: v.workspace, OwnerID: v.owner, SeriesID: r.ID}
		_, err = scope.Reschedule(ctx, v.store(), change)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return invalidCalendar
		}
		return err
	case "create", "edit":
		start, err := parseCivil(r.Start)
		if err != nil {
			return invalidCalendar
		}
		e := calendar.Entry{Title: strings.TrimSpace(r.Title), Zone: r.Zone, Kind: calendar.Kind(r.Kind), Start: start, AllDay: r.AllDay, Recurrence: r.Rule}
		if r.End != "" {
			e.End, err = parseCivil(r.End)
			if err != nil {
				return invalidCalendar
			}
		}
		if e.Validate() != nil {
			return invalidCalendar
		}
		write := db.CalendarWrite{WorkspaceID: v.workspace, OwnerID: v.owner, ID: r.ID, ProjectID: pgtype.UUID{Bytes: v.project, Valid: r.Project}, Entry: e}
		if action == "create" {
			write.ID = uuid.New()
			*saved, err = q.AddEntry(ctx, write)
		} else {
			*saved, err = q.ChangeEntry(ctx, write, r.Version)
		}
		return err
	default:
		return invalidCalendar
	}
}

func reminderRule(version int64) string { return "at-start-v" + strconv.FormatInt(version, 10) }

func (v calendarView) remind(ctx context.Context, item db.CalendarItem, r calendarRow, live bool) error {
	if item.AllDay {
		return invalidCalendar
	}
	msg := db.Reminder{WorkspaceID: v.workspace, OwnerID: v.owner, ProjectID: v.project, ItemID: item.ID, Channel: "local-preview"}
	version := item.RowVersion
	if item.Kind == "recurring_task" {
		if r.Occurrence == nil {
			return invalidCalendar
		}
		msg.OccurrenceID = *r.Occurrence
		version = r.SlotVersion
		err := v.store().QueryRow(ctx, `SELECT scheduled_at FROM calendar_occurrences
 WHERE workspace_id=$1 AND owner_id=$2 AND series_id=$3 AND id=$4 AND row_version=$5 AND NOT withdrawn AND status='pending'`,
			v.workspace, v.owner, item.ID, msg.OccurrenceID, version).Scan(&msg.Due)
		if err != nil {
			return err
		}
	} else {
		e := calendar.Entry{Title: item.Title, Zone: item.TimeZone, Kind: calendar.RecurringTask, Start: item.LocalStart.Time, Recurrence: "FREQ=DAILY;COUNT=1"}
		slots, err := e.Expand(e.Start.Truncate(24*time.Hour), 1)
		if err != nil || len(slots) != 1 {
			return invalidCalendar
		}
		msg.Due = slots[0].UTC
	}
	msg.Rule = reminderRule(version)
	policy := db.ReminderPolicy{ExpectedVersion: version}
	if live {
		if !msg.Due.After(time.Now()) {
			return invalidCalendar
		}
		msg.Channel = "messenger"
		policy.ProviderIdempotent = true
		policy.MaxAttempts = 100
	}
	if v.stage != nil {
		return v.stage(msg, policy)
	}
	_, err := db.ScheduleReminder(ctx, v.pool, msg, policy)
	return err
}

func (v calendarView) seriesRows(ctx context.Context, item db.CalendarItem, from time.Time, days int) ([]calendarRow, error) {

	var rows []calendarRow
	scope := db.SeriesScope{WorkspaceID: v.workspace, OwnerID: v.owner, SeriesID: item.ID}
	slots, segments, err := scope.AgendaWithSegments(ctx, v.store(), from, days)
	if err != nil {
		return nil, err
	}
	if len(slots) == 0 {
		return nil, nil
	}
	for _, slot := range slots {
		row := rowFor(item)
		row.Occurrence = &slot.ID
		row.SlotVersion = slot.RowVersion
		row.Original = slot.RecurrenceKey
		for _, segment := range segments {
			if segment.EffectiveDate.Time.Format(time.DateOnly) > row.Original {
				break
			}
			row.Rule = segment.Recurrence
		}
		row.Start = slot.ScheduledLocal.Time.Format(civilLayout)
		row.Status = slot.Status
		rows = append(rows, row)
	}
	return rows, nil
}
