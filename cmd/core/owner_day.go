package main

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

type agendaEntry struct {
	calendarRow
	ProjectID   *uuid.UUID
	ProjectName string
}

// This route is reachable only from the authenticated owner PWA. Keep
// personal items independent of project count and skip ticket projections.
func (v calendarView) ownerDay(w http.ResponseWriter, r *http.Request, day string) {
	from, err := time.Parse(time.DateOnly, day)
	if err != nil || from.Year() < 1 || from.Year() > 9998 {
		w.WriteHeader(400)
		return
	}
	ctx := r.Context()
	type source struct {
		db.CalendarItem
		ProjectName string
	}
	items, err := db.QueryRows(ctx, v.pool, pgx.RowToStructByName[source], `SELECT i.*,coalesce(p.name,'') AS project_name
 FROM calendar_items i
 JOIN actors a ON a.workspace_id=i.workspace_id AND a.id=i.owner_id AND a.role='owner' AND NOT a.disabled
 LEFT JOIN projects p ON p.workspace_id=i.workspace_id AND p.id=i.project_id AND NOT p.archived
 WHERE i.workspace_id=$1 AND i.owner_id=$2 AND NOT i.archived AND (i.project_id IS NULL OR p.id IS NOT NULL)
 AND ((i.kind<>'recurring_task' AND i.completed_at IS NULL AND i.local_start<$4 AND (i.local_start>=$3 OR i.local_end>$3))
 OR (i.kind='recurring_task' AND (i.local_start<$4 OR EXISTS(
 SELECT FROM calendar_occurrences o WHERE o.workspace_id=i.workspace_id AND o.owner_id=i.owner_id
 AND o.series_id=i.id AND o.moved AND NOT o.withdrawn AND o.scheduled_local>=$3 AND o.scheduled_local<$4))))
 ORDER BY i.local_start,i.id`, v.workspace, v.owner, from, from.AddDate(0, 0, 1))
	if err != nil {
		w.WriteHeader(503)
		return
	}
	result := make([]agendaEntry, 0, len(items))
	for _, item := range items {
		entries := []calendarRow{rowFor(item.CalendarItem)}
		if item.Kind == "recurring_task" {
			entries, err = v.seriesRows(ctx, item.CalendarItem, from, 1)
			if err != nil {
				w.WriteHeader(503)
				return
			}
		}
		var project *uuid.UUID
		if item.ProjectID.Valid {
			id := uuid.UUID(item.ProjectID.Bytes)
			project = &id
		}
		for _, entry := range entries {
			if entry.Status == "pending" {
				result = append(result, agendaEntry{entry, project, item.ProjectName})
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(result)
}
