package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/calendar"
)

func testFeed(t *testing.T, ctx context.Context, v calendarView) {
	server, err := ownerHandler(db.Owners{Workspace: v.workspace, Pool: v.pool}, "https://core.test", "")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 40)
	entry := db.CalendarWrite{WorkspaceID: v.workspace, OwnerID: v.owner, ID: uuid.New(), Entry: calendar.Entry{Title: "private", Start: day, Zone: "Europe/Dublin", Kind: calendar.PersonalTask, AllDay: true}}
	q := db.New(v.pool)
	if _, err = q.AddEntry(ctx, entry); err != nil {
		t.Fatal(err)
	}
	personal := entry.ID
	entry.ID = uuid.New()
	entry.ProjectID = pgtype.UUID{Bytes: v.project, Valid: true}
	entry.Entry = calendar.Entry{Title: "daily", Start: day.Add(10 * time.Hour), Zone: "Europe/Dublin", Kind: calendar.RecurringTask, Recurrence: "FREQ=DAILY;COUNT=2"}
	if _, err = q.AddEntry(ctx, entry); err != nil {
		t.Fatal(err)
	}
	manage := func(body string, code int) string {
		req := httptest.NewRequest("POST", "/owner/feeds", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		server.manageFeed(w, req, v.owner)
		if w.Code != code {
			t.Fatal(w.Code)
		}
		return w.Body.String()
	}
	read := func(token, path string, code int) string {
		req := httptest.NewRequest("GET", "https://core.test/feeds/"+path, nil)
		req.URL.Scheme, req.URL.Host = "", ""
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatal(path, w.Code)
		}
		return w.Body.String()
	}
	var grant struct{ ID, Token string }
	if err = json.Unmarshal([]byte(manage(`{"Project":"`+v.project.String()+`"}`, 200)), &grant); err != nil {
		t.Fatal(err)
	}
	read("invalid", "calendar.ics", 401)
	for _, code := range []int{401, 200, 403} {
		req := httptest.NewRequest("GET", "https://core.test/feeds/calendar.ics", nil)
		req.URL.Scheme, req.URL.Host = "", ""
		if code != 401 {
			req.SetBasicAuth("wumode", grant.Token)
		}
		if code == 403 {
			req.Method = "POST"
		}
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		if w.Code != code || code == 401 && !strings.Contains(w.Header().Get("WWW-Authenticate"), "Basic") {
			t.Fatal(w.Code)
		}
	}
	before := read(grant.Token, "calendar.ics", 200)
	if strings.Contains(before, "private") || strings.Count(before, "BEGIN:VEVENT") != 2 {
		t.Fatal("scope")
	}
	scope := db.SeriesScope{WorkspaceID: v.workspace, OwnerID: v.owner, SeriesID: entry.ID}
	slots, err := scope.Agenda(ctx, v.pool, day, 3)
	if err != nil || len(slots) != 2 {
		t.Fatal(err)
	}
	_, err = scope.Reschedule(ctx, v.pool, db.ScheduleChange{OccurrenceID: slots[0].ID, OccurrenceVersion: 1, SeriesVersion: 1, Local: day.Add(13 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	after := read(grant.Token, "calendar.ics", 200)
	uid := "UID:" + entry.ID.String() + "-" + day.Format(time.DateOnly) + "@wumode"
	if !strings.Contains(before, uid) || !strings.Contains(after, uid) || !strings.Contains(after, "SEQUENCE:3") || before == after {
		t.Fatal("reschedule")
	}
	if body := read(grant.Token, "agenda", 200); strings.Contains(body, "private") || !strings.Contains(body, "daily") {
		t.Fatal("agenda")
	}
	manage(`{"Revoke":"`+grant.ID+`"}`, 204)
	read(grant.Token, "agenda", 401)
	if err = json.Unmarshal([]byte(manage(`{"Item":"`+personal.String()+`"}`, 200)), &grant); err != nil {
		t.Fatal(err)
	}
	text := read(grant.Token, "calendar.ics", 200)
	if !strings.Contains(text, "DTSTART;VALUE=DATE:") || strings.Contains(text, "daily") {
		t.Fatal("personal scope")
	}
}

// These measurements use one serial reader in an otherwise idle schema.
type feedTrace struct {
	queries, added int
	lockTime       time.Duration
}
type feedQuery struct {
	sql   string
	start time.Time
}
type feedKey struct{}

func (f *feedTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	f.queries++
	return context.WithValue(ctx, feedKey{}, feedQuery{d.SQL, time.Now()})
}
func (f *feedTrace) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	q := ctx.Value(feedKey{}).(feedQuery)
	if strings.Contains(q.sql, "LockSeries") {
		f.lockTime += time.Since(q.start)
	}
	if strings.Contains(q.sql, "INSERT INTO calendar_occurrences") {
		f.added += int(d.CommandTag.RowsAffected())
	}
}
func testFeedScale(t *testing.T, ctx context.Context, v calendarView) {
	observer := v.pool
	cfg := v.pool.Config()
	f := &feedTrace{}
	cfg.ConnConfig.Tracer = f
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	v.pool = pool
	q := db.New(pool)
	from := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	total := 0
	for _, n := range []int{1, 10, 100} {
		for total < n {
			_, err = q.AddEntry(ctx, db.CalendarWrite{WorkspaceID: v.workspace, OwnerID: v.owner, ID: uuid.New(), ProjectID: pgtype.UUID{Bytes: v.project, Valid: true}, Entry: calendar.Entry{Title: "daily", Start: from.Add(10 * time.Hour), Zone: "Europe/Dublin", Kind: calendar.RecurringTask, Recurrence: "FREQ=DAILY;COUNT=98"}})
			if err != nil {
				t.Fatal(err)
			}
			total++
		}
		var prev []calendarRow
		for pass := 0; pass < 2; pass++ {
			*f = feedTrace{}
			start := time.Now()
			rows, err := v.scopedList(ctx, from, 98, func(_ uuid.UUID, linked bool) bool { return linked })
			if err != nil || len(rows) != 98*n {
				t.Fatal(err, len(rows))
			}
			t.Logf("SCALE n=%d pass=%d queries=%d rowsAdded=%d lockRoundTrip=%s elapsed=%s", n, pass, f.queries, f.added, f.lockTime, time.Since(start))
			if pass == 1 {
				if f.queries > 6*n+2 {
					t.Fatal("per-slot queries regressed")
				}
				if f.added != 0 {
					t.Fatal("repeat changed slots")
				}
				ids := map[uuid.UUID]int64{}
				for _, r := range prev {
					ids[*r.Occurrence] = r.SlotVersion
				}
				for _, r := range rows {
					if ids[*r.Occurrence] != r.SlotVersion {
						t.Fatal("changed identity/version")
					}
				}
			}
			prev = rows
		}
		// Simulate an in-flight series edit, then verify the reader actually waits.
		tx, err := observer.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, "SELECT id FROM calendar_items WHERE workspace_id=$1 FOR UPDATE", v.workspace)
		if err != nil {
			tx.Rollback(ctx)
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			_, e := v.scopedList(ctx, from, 98, func(_ uuid.UUID, linked bool) bool { return linked })
			done <- e
		}()
		var wait float64
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			err = tx.QueryRow(ctx, `SELECT coalesce(max(extract(epoch from clock_timestamp()-waitstart)*1000),0)::float8 FROM pg_locks WHERE NOT granted AND pg_backend_pid()=ANY(pg_blocking_pids(pid))`).Scan(&wait)
			if err != nil || wait >= 25 {
				break
			}
			time.Sleep(time.Millisecond)
		}
		release := tx.Rollback(ctx)
		reader := <-done
		if err != nil || release != nil || reader != nil || wait < 25 {
			t.Fatal(err, release, reader, wait)
		}
		t.Logf("SCALE n=%d observed blocked ms=%.2f", n, wait)

	}
}
