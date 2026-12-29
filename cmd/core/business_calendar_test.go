package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

func TestBusinessCalendar(t *testing.T) {
	ctx := t.Context()
	pool := migratedTestPool(t)
	q := db.New(pool)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	w, actor, owner, p, other := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	s := ownerServer{store: db.Owners{Workspace: w, Pool: pool}}
	must(q.CreateWorkspace(ctx, w))
	for id, role := range map[uuid.UUID]string{actor: "agent", owner: "owner"} {
		_, err := q.CreateActor(ctx, db.CreateActorParams{WorkspaceID: w, ID: id, Role: role})
		must(err)
	}
	for id, name := range map[uuid.UUID]string{p: "A", other: "B"} {
		_, err := q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: id, Name: name, ProjectKey: "CAL" + name, DefaultTicketType: "general"})
		must(err)
	}
	call := func(who, project uuid.UUID, action string, in any, want error) map[string]any {
		t.Helper()
		var output any
		var messages []db.Message
		data, err := json.Marshal(in)
		must(err)
		key := uuid.New()
		if action == "agenda" {
			key = uuid.Nil
		}
		err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			var e error
			output, messages, e = s.businessCalendar(ctx, tx, who, project, key, action, data)
			return e
		})
		if !errors.Is(err, want) {
			t.Fatalf("%s got %v want %v", action, err, want)
		}
		if want != nil {
			return nil
		}
		if len(messages) != 0 {
			t.Fatal("unexpected external effect", action)
		}
		return output.(map[string]any)
	}
	work := func(action string, in any) map[string]any { t.Helper(); return call(actor, p, action, in, nil) }
	agenda := func(project uuid.UUID) []calendarRow {
		t.Helper()
		return call(actor, project, "agenda", map[string]any{"from": "2090-02-01", "days": 7}, nil)["rows"].([]calendarRow)
	}
	call(owner, p, "agenda", map[string]any{"from": "2090-02-01"}, pgx.ErrNoRows)
	call(actor, p, "agenda", map[string]any{"from": "2090-02-01", "days": 43}, db.ErrInvalidCommand)
	call(actor, p, "create", map[string]any{"OwnerID": owner}, db.ErrInvalidCommand)
	entry := calendarRow{Kind: "personal_task", Title: "Review", Zone: "UTC", Start: "2090-02-01T10:00"}
	receipt := work("create", entry)
	entry.ID = receipt["id"].(uuid.UUID)
	entry.Version = receipt["version"].(int64)
	if rows := agenda(other); len(rows) != 1 || rows[0].ID != entry.ID || rows[0].Project {
		t.Fatal("personal calendar visibility")
	}
	linked := calendarRow{Kind: "event", Title: "Private project", Zone: "UTC", Start: entry.Start, Project: true}
	receipt = work("create", linked)
	linked.ID = receipt["id"].(uuid.UUID)
	linked.Version = 1
	if len(agenda(other)) != 1 || len(agenda(p)) != 2 {
		t.Fatal("wrong project projection")
	}
	call(actor, other, "delete", linked, pgx.ErrNoRows)
	work("edit", map[string]any{"ID": linked.ID, "Version": linked.Version, "Start": linked.Start, "Zone": linked.Zone, "Title": "Still in project"})
	if len(agenda(other)) != 1 {
		t.Fatal("editing without project changed resource scope")
	}
	entry.Title = "Check the report"
	receipt = work("edit", entry)
	call(actor, p, "edit", entry, pgx.ErrNoRows)
	entry.Version = receipt["version"].(int64)
	entry.Version = work("complete", entry)["version"].(int64)
	entry.Version = work("reopen", entry)["version"].(int64)
	call(actor, p, "notify", entry, db.ErrInvalidCommand)
	// Exercise the real staging path in a rolled-back transaction. No sender runs.
	original := producerFile
	t.Cleanup(func() { producerFile = original })
	producerFile = filepath.Join(t.TempDir(), "producer")
	s.messengerRunning.Store(true)
	call(actor, p, "notify", entry, db.ErrInvalidCommand)
	must(os.WriteFile(producerFile, nil, 0600))
	live, err := pool.Begin(ctx)
	must(err)
	defer live.Rollback(ctx)
	payload, err := json.Marshal(entry)
	must(err)
	result, staged, err := s.businessCalendar(ctx, live, actor, p, uuid.New(), "notify", payload)
	must(err)
	if len(staged) != 1 || result.(map[string]any)["channel"] != "messenger" {
		t.Fatal("notification was not staged directly")
	}
	must(live.Rollback(ctx))
	s.messengerRunning.Store(false)
	// Local preview returns a single outbox message for the outer actor's command.
	// Rolling back the transaction must not leave a reminder or an Owner receipt.
	tx, err := pool.Begin(ctx)
	must(err)
	defer tx.Rollback(ctx)
	raw, err := json.Marshal(entry)
	must(err)
	data, messages, err := s.businessCalendar(ctx, tx, actor, p, uuid.New(), "remind", raw)
	must(err)
	id := data.(map[string]any)["reminder_id"].(uuid.UUID)
	if len(messages) != 1 || messages[0].Topic != "calendar.reminder" || messages[0].DeliveryKey != id.String() || data.(map[string]any)["channel"] != "local-preview" {
		t.Fatal("preview was not staged")
	}
	_, _, err = s.businessCalendar(ctx, tx, actor, p, uuid.New(), "remind", raw)
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("duplicate reminder")
	}
	must(tx.Rollback(ctx))
	var count int
	must(pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM calendar_reminders)+(SELECT count(*) FROM outbox_jobs)").Scan(&count))
	if count != 0 {
		t.Fatal("reminder escaped the command transaction")
	}
	work("delete", entry)
	if len(agenda(other)) != 0 {
		t.Fatal("deleted task remains visible")
	}
	series := calendarRow{Kind: "recurring_task", Title: "Daily", Zone: "UTC", Start: "2090-02-01T10:00", Rule: "FREQ=DAILY;COUNT=4"}
	id = work("create", series)["id"].(uuid.UUID)
	slots := func() []calendarRow {
		t.Helper()
		var rows []calendarRow
		for _, row := range agenda(p) {
			if row.ID == id {
				rows = append(rows, row)
			}
		}
		if len(rows) != 4 {
			t.Fatalf("expected four occurrences, got %d", len(rows))
		}
		return rows
	}
	rows := slots()
	work("complete", rows[0])
	call(actor, p, "skip", rows[0], pgx.ErrNoRows)
	work("skip", rows[1])
	rows[2].Start = "2090-02-03T11:00"
	// A savepoint must remain attached to the command transaction.
	rollback, err := pool.Begin(ctx)
	must(err)
	defer rollback.Rollback(ctx)
	move, err := json.Marshal(rows[2])
	must(err)
	_, _, err = s.businessCalendar(ctx, rollback, actor, p, uuid.New(), "move", move)
	must(err)
	must(rollback.Rollback(ctx))
	work("move", rows[2])
	rows[3].Start = "2090-02-04T13:00"
	rows[3].Rule = "FREQ=DAILY;COUNT=1"
	work("future", rows[3])
	rows = slots()
	if rows[0].Status != "completed" || rows[1].Status != "skipped" || rows[2].Start != "2090-02-03T11:00:00" || rows[3].Start != "2090-02-04T13:00:00" {
		t.Fatal("wrong recurrence state")
	}
	work("rename", calendarRow{ID: id, Version: rows[3].Version, Title: "Updated series"})
	if slots()[0].Title != "Updated series" {
		t.Fatal("series title was not updated")
	}
	ticket := uuid.New()
	must(q.RegisterTicket(ctx, db.RegisterTicketParams{WorkspaceID: w, ProjectID: p, ID: ticket}))
	due := calendarRow{ID: ticket, Kind: "ticket", Start: "2090-02-06", Version: 1}
	call(actor, other, "due", due, pgx.ErrNoRows)
	work("due", due)
	changed, err := q.GetWork(ctx, db.GetWorkParams{WorkspaceID: w, ProjectID: p, ID: ticket})
	must(err)
	if !changed.DueDate.Valid || changed.RowVersion != 2 {
		t.Fatal("ticket due date did not update")
	}
}
