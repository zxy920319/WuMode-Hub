-- name: SetTicketDue :one
UPDATE ticket_work SET due_date=$4, row_version=row_version+1
WHERE workspace_id=$1 AND project_id=$2 AND id=$3 AND row_version=$5 AND state<>'cancelled'
 AND set_config('wumode.calendar_due',id::text||':'||row_version::text,true) IS NOT NULL
RETURNING id, due_date, row_version;

-- name: ListTicketDue :many
SELECT id, due_date, row_version FROM ticket_work
WHERE workspace_id=$1 AND project_id=$2 AND state<>'cancelled'
  AND due_date >= sqlc.arg(from_date) AND due_date < sqlc.arg(until_date)
ORDER BY due_date, id;

-- name: CreateCalendarItem :one
INSERT INTO calendar_items (workspace_id,owner_id,id,project_id,kind,title,time_zone,local_start,local_end,all_day,recurrence)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING *;

-- name: GetCalendarItem :one
SELECT * FROM calendar_items WHERE workspace_id=$1 AND owner_id=$2 AND id=$3;

-- name: EditCalendarItem :one
UPDATE calendar_items SET title=$4,time_zone=$5,local_start=$6,local_end=$7,all_day=$8,
    recurrence=$9,project_id=$10,row_version=row_version+1
WHERE workspace_id=$1 AND owner_id=$2 AND id=$3 AND row_version=$11 AND kind=$12 AND NOT archived
AND (kind <> 'recurring_task' OR
     (time_zone=$5 AND local_start=$6 AND all_day=$8 AND recurrence=$9))
RETURNING *;

-- name: SetPersonalTaskCompletion :one
UPDATE calendar_items SET completed_at=$4,row_version=row_version+1
WHERE workspace_id=$1 AND owner_id=$2 AND id=$3 AND row_version=$5 AND kind='personal_task' AND NOT archived
RETURNING *;

-- name: CreateCalendarOccurrence :one
INSERT INTO calendar_occurrences (workspace_id,owner_id,series_id,id,recurrence_key,scheduled_local,scheduled_at)
VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING *;

-- name: SetOccurrenceStatus :one
UPDATE calendar_occurrences SET status=$5,completed_at=$6,row_version=row_version+1
WHERE workspace_id=$1 AND owner_id=$2 AND series_id=$3 AND id=$4 AND row_version=$7
AND NOT withdrawn AND status='pending' AND $5 IN ('completed','skipped')
RETURNING *;

-- name: CreateCalendarReminder :one
INSERT INTO calendar_reminders (workspace_id,owner_id,id,item_id,occurrence_id,rule,channel,scheduled_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING *;

-- name: EditCalendarReminder :one
UPDATE calendar_reminders SET rule=$4,channel=$5,scheduled_at=$6,row_version=row_version+1
WHERE workspace_id=$1 AND owner_id=$2 AND id=$3 AND row_version=$7
RETURNING *;

-- name: LockSeries :one
SELECT * FROM calendar_items WHERE workspace_id=$1 AND owner_id=$2 AND id=$3
AND kind='recurring_task' AND NOT archived FOR UPDATE;

-- name: SeriesSegments :many
SELECT s.* FROM calendar_segments s
WHERE s.workspace_id=$1 AND s.owner_id=$2 AND s.series_id=$3 AND s.effective_date < sqlc.arg(stop_date)
AND effective_date >= COALESCE((
    SELECT max(p.effective_date) FROM calendar_segments p
    WHERE p.workspace_id=$1 AND p.owner_id=$2 AND p.series_id=$3 AND p.effective_date <= sqlc.arg(start_date)
), '-infinity'::date)
ORDER BY effective_date;

-- name: EnsureSlot :exec
INSERT INTO calendar_occurrences (workspace_id,owner_id,series_id,id,recurrence_key,scheduled_local,scheduled_at)
VALUES ($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT (workspace_id,owner_id,series_id,recurrence_key) DO UPDATE
SET scheduled_local=excluded.scheduled_local, scheduled_at=excluded.scheduled_at,
    withdrawn=false,row_version=calendar_occurrences.row_version+1
WHERE calendar_occurrences.withdrawn;

-- name: OccurrencesInWindow :many
SELECT * FROM calendar_occurrences
WHERE workspace_id=$1 AND owner_id=$2 AND series_id=$3 AND NOT withdrawn
AND scheduled_local>=sqlc.arg(window_start) AND scheduled_local<sqlc.arg(window_end)
ORDER BY scheduled_local,id;

-- name: PendingOccurrence :one
SELECT * FROM calendar_occurrences
WHERE workspace_id=$1 AND owner_id=$2 AND series_id=$3 AND id=$4 AND row_version=$5
AND status='pending' AND NOT withdrawn FOR UPDATE;

-- name: MoveOccurrence :one
UPDATE calendar_occurrences SET scheduled_local=$5,scheduled_at=$6,moved=$7,row_version=row_version+1
WHERE workspace_id=$1 AND owner_id=$2 AND series_id=$3 AND id=$4 AND row_version=$8
AND status='pending' AND NOT withdrawn RETURNING *;

-- name: DeleteFutureSegments :exec
DELETE FROM calendar_segments WHERE workspace_id=$1 AND owner_id=$2 AND series_id=$3
AND effective_date >= $4;

-- name: AddSeriesSegment :exec
INSERT INTO calendar_segments(workspace_id,owner_id,series_id,effective_date,local_start,recurrence)
VALUES ($1,$2,$3,$4,$5,$6);

-- name: WithdrawFuture :exec
UPDATE calendar_occurrences SET withdrawn=true,row_version=row_version+1
WHERE workspace_id=$1 AND owner_id=$2 AND series_id=$3 AND recurrence_key>$4
AND status='pending' AND NOT moved AND NOT withdrawn;

-- name: AdvanceSeries :execrows
UPDATE calendar_items SET row_version=row_version+1
WHERE workspace_id=$1 AND owner_id=$2 AND id=$3 AND row_version=$4;

-- name: CalendarSeries :many
SELECT i.* FROM calendar_items i WHERE i.workspace_id=$1 AND i.owner_id=$2 AND NOT i.archived
AND (i.project_id IS NULL OR i.project_id=$3) AND i.kind='recurring_task'
AND (i.local_start<sqlc.arg(window_end) OR EXISTS (
    SELECT 1 FROM calendar_occurrences o WHERE o.workspace_id=i.workspace_id AND o.owner_id=i.owner_id
    AND o.series_id=i.id AND o.moved AND NOT o.withdrawn AND o.scheduled_local<sqlc.arg(window_end)
    AND o.scheduled_local>=sqlc.arg(window_start)
))
ORDER BY i.id;

-- name: CalendarSingles :many
SELECT * FROM calendar_items WHERE workspace_id=$1 AND owner_id=$2 AND NOT archived
AND (project_id IS NULL OR project_id=$3) AND kind<>'recurring_task'
AND local_start<sqlc.arg(window_end)
AND (local_start>=sqlc.arg(window_start) OR local_end>sqlc.arg(window_start))
ORDER BY local_start,id;

-- name: ArchiveCalendarItem :one
UPDATE calendar_items SET archived=true,row_version=row_version+1
WHERE workspace_id=$1 AND owner_id=$2 AND id=$3 AND row_version=$4 AND NOT archived
RETURNING id;
