package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const reminderTopic = "calendar.reminder"

// ProjectID is the authorized queue partition, including for personal entries.
type Reminder struct {
	WorkspaceID, ProjectID, OwnerID, ItemID, OccurrenceID uuid.UUID
	Rule, Channel                                         string
	Due                                                   time.Time
}
type ReminderPolicy struct {
	ExpectedVersion    int64
	Grace              time.Duration
	MaxAttempts        int32
	ProviderIdempotent bool
}
type scheduledReminder struct {
	Reminder
	ReminderID    uuid.UUID
	TargetVersion int64
}

// ScheduleReminder commits the reminder and its job together. The key does
// not depend on the caller's retry time or delivery attempt number.
func ScheduleReminder(ctx context.Context, pool *pgxpool.Pool, r Reminder, policy ReminderPolicy) (OutboxJob, error) {
	r, key, apply, err := prepareReminder(r, policy)
	if err != nil {
		return OutboxJob{}, err
	}
	body, err := json.Marshal(r)
	if err != nil {
		return OutboxJob{}, err
	}
	cmd := Command{WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, ActorID: r.OwnerID, Key: key, Operation: reminderTopic, Payload: body}
	_, _, err = ExecuteOnce(ctx, pool, cmd, apply)
	if err != nil {
		return OutboxJob{}, err
	}
	return New(pool).GetJob(ctx, GetJobParams{WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, Topic: reminderTopic, DeliveryKey: key.String()})
}

// StageReminder leaves the receipt and outbox to the enclosing Agent
// command, which retains the real actor and session. A second request for
// the same slot and version must not enqueue a second notification.
func (q *Queries) StageReminder(ctx context.Context, r Reminder, policy ReminderPolicy) (uuid.UUID, []Message, error) {
	r, key, apply, err := prepareReminder(r, policy)
	if err != nil {
		return uuid.Nil, nil, err
	}
	var exists bool
	err = q.db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM calendar_reminders WHERE workspace_id=$1 AND owner_id=$2 AND id=$3)`, r.WorkspaceID, r.OwnerID, key).Scan(&exists)
	if err != nil {
		return uuid.Nil, nil, err
	}
	if exists {
		return uuid.Nil, nil, pgx.ErrNoRows
	}
	_, messages, err := apply(ctx, q)
	return key, messages, err
}

func prepareReminder(r Reminder, policy ReminderPolicy) (Reminder, uuid.UUID, Mutation, error) {
	if r.Channel == persistentService || mobileService.MatchString(r.Channel) {
		policy.ProviderIdempotent = false
	}
	if policy.Grace == 0 {
		policy.Grace = 24 * time.Hour
	}
	if policy.MaxAttempts == 0 {
		policy.MaxAttempts = 3
	}
	if policy.Grace < time.Millisecond || policy.MaxAttempts < 1 || policy.MaxAttempts > 100 || r.Due.IsZero() || strings.TrimSpace(r.Rule) == "" || strings.TrimSpace(r.Channel) == "" {
		return Reminder{}, uuid.Nil, nil, ErrInvalidCommand
	}
	r.Due = r.Due.UTC().Truncate(time.Microsecond)
	identity, err := json.Marshal([]string{r.OwnerID.String(), r.ItemID.String(), r.OccurrenceID.String(), r.Rule, r.Channel})
	if err != nil {
		return Reminder{}, uuid.Nil, nil, err
	}
	key := uuid.NewSHA1(r.WorkspaceID, identity)
	return r, key, func(ctx context.Context, q *Queries) (Reply, []Message, error) {
		version, err := r.target(ctx, q.db)
		if err != nil {
			return Reply{}, nil, err
		}
		if policy.ExpectedVersion != 0 && policy.ExpectedVersion != version {
			return Reply{}, nil, pgx.ErrNoRows
		}
		_, err = q.CreateCalendarReminder(ctx, CreateCalendarReminderParams{WorkspaceID: r.WorkspaceID, OwnerID: r.OwnerID, ItemID: r.ItemID, ID: key, OccurrenceID: pgtype.UUID{Bytes: r.OccurrenceID, Valid: r.OccurrenceID != uuid.Nil}, Rule: r.Rule, Channel: r.Channel, ScheduledAt: optionalTime(r.Due)})
		if err != nil {
			return Reply{}, nil, err
		}
		payload, err := json.Marshal(scheduledReminder{r, key, version})
		if err != nil {
			return Reply{}, nil, err
		}
		return Reply{Status: 201}, []Message{{Topic: reminderTopic, DeliveryKey: key.String(), Due: r.Due, Deadline: r.Due.Add(policy.Grace), Payload: payload, ProviderIdempotent: policy.ProviderIdempotent, MaxAttempts: policy.MaxAttempts}}, nil
	}, nil
}

func (r Reminder) target(ctx context.Context, db DBTX) (int64, error) {
	var version int64
	err := db.QueryRow(ctx, `SELECT COALESCE(o.row_version,i.row_version)
 FROM calendar_items i LEFT JOIN calendar_occurrences o
 ON (o.workspace_id,o.owner_id,o.series_id)=(i.workspace_id,i.owner_id,i.id) AND o.id=$5
 WHERE i.workspace_id=$1 AND i.owner_id=$2 AND i.id=$3 AND (i.project_id IS NULL OR i.project_id=$4)
 AND NOT i.archived AND i.completed_at IS NULL AND
 ((i.kind<>'recurring_task' AND $5='00000000-0000-0000-0000-000000000000'::uuid)
 OR (i.kind='recurring_task' AND o.status='pending' AND NOT o.withdrawn))`, r.WorkspaceID, r.OwnerID, r.ItemID, r.ProjectID, r.OccurrenceID).Scan(&version)
	return version, err
}

// A sender reports RetryableFailure only for confirmed non-delivery. Use the
// delivery key unchanged on every call. Receipt must be a non-secret reference.
type ReminderSender func(context.Context, string, Reminder) (Outcome, string)

func leaseReminder(ctx context.Context, pool *pgxpool.Pool, w, p uuid.UUID, d time.Duration) (OutboxJob, error) {
	q := New(pool)
	if _, err := q.RecoverJobs(ctx, RecoverJobsParams{WorkspaceID: w, ProjectID: p}); err != nil {
		return OutboxJob{}, err
	}
	return q.leaseJob(ctx, leaseJobParams{WorkspaceID: w, ProjectID: p, CalendarOnly: true, LeaseMs: d.Milliseconds()})
}

// DeliverReminder processes at most one due job. No network call holds a
// database transaction. A lost worker leaves a durable attempt for recovery.
func DeliverReminder(ctx context.Context, pool *pgxpool.Pool, w, p uuid.UUID, lease, retry time.Duration, send ReminderSender) (OutboxJob, error) {
	if lease < time.Millisecond || retry < 0 || send == nil {
		return OutboxJob{}, ErrInvalidCommand
	}
	job, err := leaseReminder(ctx, pool, w, p, lease)
	if err != nil {
		return OutboxJob{}, err
	}
	return deliverLeased(ctx, pool, job, retry, send)
}

// A crash before this conditional update is safe to retry. Once dispatch
// starts, only an explicit result or an idempotent provider permits replay.
func startDispatch(ctx context.Context, pool *pgxpool.Pool, job OutboxJob) (time.Time, error) {
	start := time.Now()
	var micros int64
	err := pool.QueryRow(ctx, `UPDATE outbox_jobs SET dispatch_started=true
 WHERE id=$1 AND workspace_id=$2 AND project_id=$3 AND state='leased'
 AND version=$4 AND lease_token=$5 AND NOT dispatch_started
 AND least(lease_until,deadline)>clock_timestamp()
 RETURNING (extract(epoch FROM least(lease_until,deadline)-clock_timestamp())*1000000)::bigint`,
		job.ID, job.WorkspaceID, job.ProjectID, job.Version, job.LeaseToken).Scan(&micros)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, ErrLostLease
	}
	if err != nil {
		return time.Time{}, err
	}
	// Measure remaining time on PostgreSQL's clock. Anchor before the round
	// trip on Go's monotonic clock and reserve time to persist the outcome.
	remaining := time.Duration(micros) * time.Microsecond
	return start.Add(remaining - min(remaining/10, time.Second)), nil
}

func deliverLeased(ctx context.Context, pool *pgxpool.Pool, job OutboxJob, retry time.Duration, send ReminderSender) (OutboxJob, error) {
	unsent := func(cause error) (OutboxJob, error) {
		saved, err := finishReminder(ctx, pool, job, retry, RetryableFailure, string(RetryableFailure), "")
		return saved, errors.Join(cause, err)
	}
	var msg scheduledReminder
	if err := json.Unmarshal(job.Payload, &msg); err != nil {
		return unsent(err)
	}
	if msg.WorkspaceID != job.WorkspaceID || msg.ProjectID != job.ProjectID || msg.ReminderID.String() != job.DeliveryKey {
		return unsent(ErrInvalidCommand)
	}
	version, err := msg.target(ctx, pool)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return unsent(err)
	}
	var valid bool
	err = pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM calendar_reminders
 WHERE workspace_id=$1 AND owner_id=$2 AND id=$3 AND row_version=1)`, job.WorkspaceID, msg.OwnerID, msg.ReminderID).Scan(&valid)
	if err != nil {
		return unsent(err)
	}
	if !valid || version != msg.TargetVersion {
		return finishReminder(ctx, pool, job, retry, PermanentFailure, "obsolete", "")
	}
	deadline, err := startDispatch(ctx, pool, job)
	if err != nil {
		return unsent(err)
	}
	call, cancel := context.WithDeadline(ctx, deadline)
	if err = call.Err(); err != nil {
		cancel()
		return unsent(err)
	}
	outcome, receipt := send(call, job.DeliveryKey, msg.Reminder)
	cancel()
	switch outcome {
	case Delivered, RetryableFailure, PermanentFailure, Unknown:
	default:
		outcome = Unknown
	}
	return finishReminder(ctx, pool, job, retry, outcome, string(outcome), receipt)
}

func finishReminder(parent context.Context, pool *pgxpool.Pool, job OutboxJob, retry time.Duration, outcome Outcome, result, receipt string) (OutboxJob, error) {
	// Graceful shutdown can cancel the caller before a known result is saved.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer cancel()
	w, p := job.WorkspaceID, job.ProjectID
	var saved OutboxJob
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var err error
		saved, err = New(tx).finishJob(ctx, finishJobParams{ID: job.ID, WorkspaceID: w, ProjectID: p, Version: job.Version, LeaseToken: job.LeaseToken, Outcome: string(outcome), DelayMs: retry.Milliseconds()})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrLostLease
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE calendar_delivery_attempts SET outcome=$3,receipt=$4 WHERE job_id=$1 AND attempt=$2`, job.ID, job.Attempts, result, receipt)
		return err
	})
	if err != nil {
		return OutboxJob{}, err
	}
	return saved, nil
}
