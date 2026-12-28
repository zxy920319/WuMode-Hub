package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zxy920319/WuMode-Hub/internal/core/calendar"
)

// CalendarStore supports a pool for browser requests or a transaction for
// Agent commands. pgx.BeginFunc uses a savepoint inside an existing transaction.
type CalendarStore interface {
	DBTX
	Begin(context.Context) (pgx.Tx, error)
}

// SeriesScope uses the authorized calendar resource owner. All generation and edits
// lock the same series before accessing segments or individual slots.
type SeriesScope struct {
	WorkspaceID, OwnerID, SeriesID uuid.UUID
}

func (s SeriesScope) locked(ctx context.Context, pool CalendarStore, f func(*Queries, CalendarItem) error) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := New(tx)
		item, err := q.LockSeries(ctx, LockSeriesParams{WorkspaceID: s.WorkspaceID, OwnerID: s.OwnerID, ID: s.SeriesID})
		if err != nil {
			return err
		}
		return f(q, item)
	})
}

func civilTimestamp(t time.Time) pgtype.Timestamp { return pgtype.Timestamp{Time: t, Valid: true} }
func civilDate(t time.Time) pgtype.Date           { return pgtype.Date{Time: t, Valid: true} }
func instant(slot calendar.Slot) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: slot.UTC, Valid: !slot.AllDay}
}

// Agenda materializes a half-open date range and reads it back by effective
// schedule, including exceptions moved into the window from another date.
func (s SeriesScope) Agenda(ctx context.Context, pool CalendarStore, from time.Time, days int) ([]CalendarOccurrence, error) {
	rows, _, err := s.AgendaWithSegments(ctx, pool, from, days)
	return rows, err
}

// AgendaWithSegments resolves the rules for the original dates under the
// same series lock, including occurrences moved in from outside the window.
func (s SeriesScope) AgendaWithSegments(ctx context.Context, pool CalendarStore, from time.Time, days int) ([]CalendarOccurrence, []CalendarSegment, error) {
	var rows []CalendarOccurrence
	var segments []CalendarSegment
	err := s.locked(ctx, pool, func(q *Queries, item CalendarItem) error {
		var err error
		rows, err = s.agendaRules(ctx, q, item, from, days, &segments)
		if err != nil {
			return err
		}
		lo, hi := from, from.AddDate(0, 0, days)
		first, stop := lo.Format(time.DateOnly), hi.Format(time.DateOnly)
		for _, r := range rows {
			if r.RecurrenceKey >= first && r.RecurrenceKey < stop {
				continue
			}
			d, e := time.Parse(time.DateOnly, r.RecurrenceKey)
			if e != nil {
				return e
			}
			if d.Before(lo) {
				lo = d
			}
			if !d.Before(hi) {
				hi = d.AddDate(0, 0, 1)
			}
		}
		if !lo.Equal(from) || !hi.Equal(from.AddDate(0, 0, days)) {
			segments, err = q.SeriesSegments(ctx, SeriesSegmentsParams{WorkspaceID: s.WorkspaceID, OwnerID: s.OwnerID, SeriesID: s.SeriesID, StartDate: civilDate(lo), StopDate: civilDate(hi)})
		}
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return rows, segments, nil
}

func (s SeriesScope) agenda(ctx context.Context, q *Queries, item CalendarItem, from time.Time, days int) ([]CalendarOccurrence, error) {
	return s.agendaRules(ctx, q, item, from, days, nil)
}
func (s SeriesScope) agendaRules(ctx context.Context, q *Queries, item CalendarItem, from time.Time, days int, rules *[]CalendarSegment) ([]CalendarOccurrence, error) {
	if days < 1 || days > calendar.MaxHorizonDays || from.Location() != time.UTC || from.Truncate(24*time.Hour) != from || from.Year() < 1 || from.Year() > 9999 || from.AddDate(0, 0, days-1).Year() > 9999 {
		return nil, errors.New("invalid agenda window")
	}
	end := from.AddDate(0, 0, days)
	segments, err := q.SeriesSegments(ctx, SeriesSegmentsParams{WorkspaceID: s.WorkspaceID, OwnerID: s.OwnerID, SeriesID: s.SeriesID, StartDate: civilDate(from), StopDate: civilDate(end)})
	if err != nil {
		return nil, err
	}
	if rules != nil {
		*rules = segments
	}
	cursor := from
	for _, seg := range segments {
		boundary := seg.EffectiveDate.Time
		if boundary.After(cursor) {
			if err := s.fill(ctx, q, item, cursor, boundary); err != nil {
				return nil, err
			}
			cursor = boundary
		}
		item.LocalStart = seg.LocalStart
		item.Recurrence.String = seg.Recurrence
	}
	if err := s.fill(ctx, q, item, cursor, end); err != nil {
		return nil, err
	}
	return q.OccurrencesInWindow(ctx, OccurrencesInWindowParams{WorkspaceID: s.WorkspaceID, OwnerID: s.OwnerID, SeriesID: s.SeriesID, WindowStart: civilTimestamp(from), WindowEnd: civilTimestamp(end)})
}

func (s SeriesScope) fill(ctx context.Context, q *Queries, item CalendarItem, from, end time.Time) error {
	slots, err := item.Expand(from, int(end.Sub(from)/(24*time.Hour)))
	if err != nil {
		return err
	}
	if len(slots) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(slots))
	keys := make([]string, len(slots))
	local := make([]pgtype.Timestamp, len(slots))
	at := make([]pgtype.Timestamptz, len(slots))
	for i, slot := range slots {
		keys[i] = slot.Local.Format(time.DateOnly)
		ids[i] = uuid.NewSHA1(s.SeriesID, []byte(keys[i]))
		local[i], at[i] = civilTimestamp(slot.Local), instant(slot)
	}
	// The series lock serializes generation with schedule changes. Exclude live
	// rows before INSERT so repeated feeds do not lock every occurrence.
	_, err = q.db.Exec(ctx, `INSERT INTO calendar_occurrences (workspace_id,owner_id,series_id,id,recurrence_key,scheduled_local,scheduled_at)
 SELECT $1,$2,$3,x.id,x.k,x.local_time,x.at_time FROM unnest($4::uuid[],$5::text[],$6::timestamp[],$7::timestamptz[]) x(id,k,local_time,at_time)
 WHERE NOT EXISTS (SELECT FROM calendar_occurrences c WHERE c.workspace_id=$1 AND c.owner_id=$2 AND c.series_id=$3 AND c.recurrence_key=x.k AND NOT c.withdrawn)
 ON CONFLICT (workspace_id,owner_id,series_id,recurrence_key) DO UPDATE
 SET scheduled_local=excluded.scheduled_local,scheduled_at=excluded.scheduled_at,
 withdrawn=false,row_version=calendar_occurrences.row_version+1 WHERE calendar_occurrences.withdrawn`,
		s.WorkspaceID, s.OwnerID, s.SeriesID, ids, keys, local, at)
	return err
}

// ScheduleChange moves a single pending occurrence. A non-empty FutureRule
// replaces the schedule starting on the selected original civil date.
type ScheduleChange struct {
	OccurrenceID                     uuid.UUID
	OccurrenceVersion, SeriesVersion int64
	Local                            time.Time
	FutureRule                       string
}

func (s SeriesScope) Reschedule(ctx context.Context, pool CalendarStore, change ScheduleChange) (CalendarOccurrence, error) {
	var result CalendarOccurrence
	err := s.locked(ctx, pool, func(q *Queries, item CalendarItem) error {
		var err error
		result, err = s.reschedule(ctx, q, item, change)
		return err
	})
	return result, err
}

func (s SeriesScope) reschedule(ctx context.Context, q *Queries, item CalendarItem, change ScheduleChange) (CalendarOccurrence, error) {
	if item.RowVersion != change.SeriesVersion {
		return CalendarOccurrence{}, pgx.ErrNoRows
	}
	current, err := q.PendingOccurrence(ctx, PendingOccurrenceParams{WorkspaceID: s.WorkspaceID, OwnerID: s.OwnerID, SeriesID: s.SeriesID, ID: change.OccurrenceID, RowVersion: change.OccurrenceVersion})
	if err != nil {
		return CalendarOccurrence{}, err
	}
	day := change.Local.Truncate(24 * time.Hour)
	future := change.FutureRule != ""
	item.LocalStart = civilTimestamp(change.Local)
	item.Recurrence.String = "FREQ=DAILY;COUNT=1"
	if future {
		if day.Format(time.DateOnly) != current.RecurrenceKey {
			return CalendarOccurrence{}, errors.New("future rule must start on the selected original date")
		}
		item.Recurrence.String = change.FutureRule
	}
	slots, err := item.Expand(day, 1)
	if err != nil {
		return CalendarOccurrence{}, err
	}
	if len(slots) != 1 {
		return CalendarOccurrence{}, errors.New("replacement rule excludes its first occurrence")
	}
	if future {
		if err = q.DeleteFutureSegments(ctx, DeleteFutureSegmentsParams{WorkspaceID: s.WorkspaceID, OwnerID: s.OwnerID, SeriesID: s.SeriesID, EffectiveDate: civilDate(day)}); err != nil {
			return CalendarOccurrence{}, err
		}
		if err = q.AddSeriesSegment(ctx, AddSeriesSegmentParams{WorkspaceID: s.WorkspaceID, OwnerID: s.OwnerID, SeriesID: s.SeriesID, EffectiveDate: civilDate(day), LocalStart: item.LocalStart, Recurrence: change.FutureRule}); err != nil {
			return CalendarOccurrence{}, err
		}
		if err = q.WithdrawFuture(ctx, WithdrawFutureParams{WorkspaceID: s.WorkspaceID, OwnerID: s.OwnerID, SeriesID: s.SeriesID, RecurrenceKey: current.RecurrenceKey}); err != nil {
			return CalendarOccurrence{}, err
		}
		n, err := q.AdvanceSeries(ctx, AdvanceSeriesParams{WorkspaceID: s.WorkspaceID, OwnerID: s.OwnerID, ID: s.SeriesID, RowVersion: change.SeriesVersion})
		if err != nil {
			return CalendarOccurrence{}, err
		}
		if n != 1 {
			return CalendarOccurrence{}, pgx.ErrNoRows
		}
	}
	return q.MoveOccurrence(ctx, MoveOccurrenceParams{WorkspaceID: s.WorkspaceID, OwnerID: s.OwnerID, SeriesID: s.SeriesID, ID: current.ID, RowVersion: current.RowVersion, ScheduledLocal: item.LocalStart, ScheduledAt: instant(slots[0]), Moved: !future})
}
