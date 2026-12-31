package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/calendar"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"
)

var producerFile = "/run/messenger/producer"

const wasteRule = "waste-evening-v1"

var errCollectionZone = errors.New("check WUMODE_COLLECTION_TIMEZONE and existing household calendar entries")

type collectionInput struct{ Day, Label string }

func collectionZone() (*time.Location, error) {
	name := os.Getenv("WUMODE_COLLECTION_TIMEZONE")
	if name == "" || name == "Local" {
		return nil, errors.New("collection feed requires an explicit time zone")
	}
	return time.LoadLocation(name)
}

func wasteTimes(day string, zone *time.Location) (time.Time, time.Time, error) {
	date, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	y, m, d := date.Date()
	evening := time.Date(y, m, d-1, 19, 0, 0, 0, zone)
	midnight := time.Date(y, m, d, 0, 0, 0, 0, zone)
	if evening.Format(time.DateTime) != date.AddDate(0, 0, -1).Format(time.DateOnly)+" 19:00:00" ||
		midnight.Format(time.DateTime) != day+" 00:00:00" {
		return time.Time{}, time.Time{}, errors.New("nonexistent collection time")
	}
	return evening.UTC(), midnight.UTC(), nil
}

// Only the protected Home feed may opt a collection into household displays.
// Imported dates are owner entries. Do not copy edits or private calendar text to displays.
func (s *ownerServer) importCollections(ctx context.Context) error {
	data, err := os.ReadFile("/run/messenger/collections.json")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	zone, err := collectionZone()
	if err != nil {
		return errCollectionZone
	}
	var dates []collectionInput
	if json.Unmarshal(data, &dates) != nil || len(dates) > 366 {
		return errors.New("invalid calendar feed")
	}
	p, err := s.defaultProject(ctx)
	if err != nil {
		return err
	}
	if p == uuid.Nil {
		return nil
	}
	w := s.store.Workspace
	owner, err := s.store.MessengerOwner(ctx, p)
	if err != nil {
		return err
	}
	q := db.New(s.store.Pool)
	for _, date := range dates {
		due, expiry, err := wasteTimes(date.Day, zone)
		if err != nil || date.Label == "" || len(date.Label) > 150 {
			return errors.New("invalid collection")
		}
		if !expiry.After(time.Now()) {
			continue
		}
		// The UUID namespace is persistent: changing it creates a second reminder.
		id := uuid.NewSHA1(owner, []byte("witchup/waste-watch/"+date.Day))
		title := "垃圾收集 · " + date.Label
		item, err := q.GetCalendarItem(ctx, db.GetCalendarItemParams{WorkspaceID: w, OwnerID: owner, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			start, _ := time.Parse(time.DateOnly, date.Day)
			item, err = q.AddEntry(ctx, db.CalendarWrite{WorkspaceID: w, OwnerID: owner, ID: id, Entry: calendar.Entry{Title: title, Zone: zone.String(), Kind: calendar.Event, Start: start, AllDay: true}})
		}
		if err != nil {
			return err
		}
		if item.RowVersion != 1 || item.Archived || item.Title != title {
			continue
		}
		if item.TimeZone != zone.String() {
			return errCollectionZone
		}
		_, err = db.ScheduleReminder(ctx, s.store.Pool, db.Reminder{WorkspaceID: w, ProjectID: p, OwnerID: owner, ItemID: id, Rule: wasteRule, Channel: "messenger", Due: due}, db.ReminderPolicy{ExpectedVersion: 1, Grace: expiry.Sub(due), ProviderIdempotent: true, MaxAttempts: 100})
		if err != nil {
			return err
		}
	}
	return nil
}

func postNotice(ctx context.Context, key, rule string, content map[string]any) (string, error) {
	// This is the producer id configured in Messenger and the notice de-dupe
	// key. It is an identity, not a display name; change it only with Messenger.
	body := map[string]any{"version": 1, "key": "calendar/" + key, "revision": 1, "source": "wumode-hub", "audience": "private"}
	if rule == wasteRule {
		body["audience"] = "household"
	}
	if content == nil {
		body["operation"] = "cancel"
		body["revision"] = 2
	}
	for k, v := range content {
		body[k] = v
	}
	data, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	tok, err := os.ReadFile(producerFile)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://127.0.0.1:8787/v1/notices", bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(tok)))
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var receipt struct{ ID string }
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&receipt) != nil || receipt.ID == "" {
		return "", fmt.Errorf("messenger response %d", res.StatusCode)
	}
	return receipt.ID, nil
}
func (s *ownerServer) sendCalendar(ctx context.Context, key string, r db.Reminder) (db.Outcome, string) {
	if r.Channel != "messenger" {
		return db.PermanentFailure, ""
	}
	item, err := db.New(s.store.Pool).GetCalendarItem(ctx, db.GetCalendarItemParams{WorkspaceID: r.WorkspaceID, OwnerID: r.OwnerID, ID: r.ItemID})
	if err != nil {
		return db.RetryableFailure, ""
	}
	if item.Archived || item.CompletedAt.Valid {
		return db.PermanentFailure, ""
	}
	title, body, kind, end := "Calendar reminder", item.Title, "calendar.reminder", r.Due.Add(24*time.Hour)
	if r.Rule == wasteRule {
		if item.RowVersion != 1 || !strings.HasPrefix(item.Title, "垃圾收集 · ") {
			return db.PermanentFailure, ""
		}
		title = "明天收哪种垃圾"
		body = item.Title + "。请记得推出对应垃圾桶。"
		kind = "waste-watch.collection.reminder"
		zone, err := time.LoadLocation(item.TimeZone)
		if err != nil || item.TimeZone == "" || item.TimeZone == "Local" {
			return db.PermanentFailure, ""
		}
		_, end, err = wasteTimes(item.LocalStart.Time.Format(time.DateOnly), zone)
		if err != nil {
			return db.PermanentFailure, ""
		}
	}
	if !end.After(time.Now()) {
		return db.PermanentFailure, ""
	}
	receipt, err := postNotice(ctx, key, r.Rule, map[string]any{"title": title, "message": body, "type": kind, "actions": []string{}, "expires_at": end.UTC().Format("2006-01-02T15:04:05.000000Z"), "priority": "normal"})
	if err != nil {
		return db.Unknown, ""
	}
	return db.Delivered, receipt
}
func (s *ownerServer) runMessenger(ctx context.Context) {
	s.messengerRunning.Store(true)
	defer s.messengerRunning.Store(false)
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	var next time.Time
	for {
		if time.Now().After(next) {
			if err := s.importCollections(ctx); err != nil {
				if errors.Is(err, errCollectionZone) {
					slog.Warn(errCollectionZone.Error())
				} else {
					slog.Warn("Messenger collection import failed")
				}
				next = time.Now().Add(time.Minute)
			} else {
				next = time.Now().Add(time.Hour)
			}
		}
		rows, err := s.store.Pool.Query(ctx, `SELECT DISTINCT j.project_id FROM outbox_jobs j JOIN calendar_reminders r ON r.workspace_id=j.workspace_id AND r.id::text=j.delivery_key JOIN projects p ON p.workspace_id=j.workspace_id AND p.id=j.project_id AND NOT p.archived WHERE j.workspace_id=$1 AND j.topic='calendar.reminder' AND r.channel='messenger' AND (j.state IN ('pending','leased') OR j.deadline>now())`, s.store.Workspace)
		if err == nil {
			projects, e := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
			if e == nil {
				for _, p := range projects {
					err := s.store.RetractMessenger(ctx, p, func(k, rule string) error { _, err := postNotice(ctx, k, rule, nil); return err })
					if err != nil && !errors.Is(err, pgx.ErrNoRows) {
						slog.Warn("Messenger cancellation pending")
					}
					for n := 0; n < 10; n++ {
						err = s.store.DispatchMessenger(ctx, p, s.sendCalendar)
						if errors.Is(err, pgx.ErrNoRows) {
							break
						}
						if err != nil {
							slog.Warn("Messenger calendar dispatch failed")
							break
						}
					}
				}
			}
		} else {
			slog.Warn("Messenger calendar partitions unavailable")
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
