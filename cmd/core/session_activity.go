package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/activity"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// All identity and work references come from the authorization boundary.
// Do not forward lifecycle observations to the ticket/session command handlers.
func (s *ownerServer) remoteActivity(w http.ResponseWriter, r *http.Request, in remote.Request, out remote.Response, grant uuid.UUID, recheck func(*db.Queries) error) {
	w.Header().Set("Cache-Control", "private, no-store")
	if !reflect.DeepEqual(in, remote.Request{Kind: in.Kind, Key: in.Key, Project: in.Project, Native: in.Native, Task: in.Task}) || len(in.Task) > 4096 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	ctx, workspace := r.Context(), s.store.Workspace
	var event activity.Event
	var filter activityFilter
	var err error
	if in.Kind == "activity_observe" {
		event, err = activity.Decode(in.Task, time.Now())
		if err != nil || event.ID != in.Key.String() {
			w.WriteHeader(400)
			return
		}
	} else {
		if len(in.Task) > 0 {
			dec := json.NewDecoder(bytes.NewReader(in.Task))
			dec.DisallowUnknownFields()
			if bytes.Equal(bytes.TrimSpace(in.Task), []byte("null")) || dec.Decode(&filter) != nil {
				w.WriteHeader(400)
				return
			}
		}
		if filter.Project != uuid.Nil && filter.Project != in.Project {
			w.WriteHeader(403)
			return
		}
		filter.Project = in.Project
		if !filter.valid() {
			w.WriteHeader(400)
			return
		}
	}
	var inserted bool
	err = pgx.BeginFunc(ctx, s.store.Pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if e := q.LockTicketProject(ctx, workspace, in.Project, false); e != nil {
			return e
		}
		if e := recheck(q); e != nil {
			return e
		}
		if in.Kind == "activity_snapshot" {
			page, e := activityResponse(ctx, tx, workspace, filter)
			out.Context = page
			return e
		}
		// Serialize only the validated value. A retry of identical content is an
		// acknowledgement even if the original receipt was lost.
		data, e := json.Marshal(event)
		if e != nil {
			return e
		}
		tag, e := tx.Exec(ctx, `INSERT INTO session_activity
  (workspace_id,project_id,session_id,grant_id,event_id,child_id,generation,sequence,observation)
  VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT DO NOTHING`,
			workspace, in.Project, out.Session, grant, in.Key, event.Child, event.Generation, event.Sequence, data)
		if e != nil {
			return e
		}
		inserted = tag.RowsAffected() == 1
		if !inserted {
			var same bool
			e = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM session_activity
    WHERE (workspace_id,project_id,session_id,grant_id,event_id)=($1,$2,$3,$4,$5)
    AND observation=$6::jsonb)`, workspace, in.Project, out.Session, grant, in.Key, data).Scan(&same)
			if e != nil {
				return e
			}
			if !same {
				return errActivityConflict
			}
		}
		out.Context, e = json.Marshal(map[string]any{"accepted": true, "event_id": in.Key})
		return e
	})
	switch {
	case errors.Is(err, errActivityConflict):
		w.WriteHeader(409)
	case errors.Is(err, pgx.ErrNoRows):
		w.WriteHeader(403)
	case err != nil:
		w.WriteHeader(503)
	default:
		if inserted {
			boardCommitted()
		}
		_ = json.NewEncoder(w).Encode(out)
	}
}

var errActivityConflict = errors.New("activity identity conflict")

type activityFilter struct {
	Ticket  uuid.UUID `json:"ticket_id"`
	owner   bool      // Only the owner board needs source labels for its filters.
	Project uuid.UUID `json:"project_id"`
	Device  uuid.UUID `json:"device_id"`
	Session uuid.UUID `json:"session_id"`
	Agent   string    `json:"agent"`
	State   string    `json:"state"`
	Limit   int       `json:"limit"`
	Offset  int       `json:"offset"`
}

func (f *activityFilter) valid() bool {
	if f.Limit == 0 {
		f.Limit = 10
	}
	if f.Offset < 0 || f.Limit < 1 || f.Limit > 100 || len(f.Agent) > 63 {
		return false
	}
	if f.Ticket != uuid.Nil && (f.Project == uuid.Nil || f.Agent != "" || f.State != "" || f.Session != uuid.Nil || f.Device != uuid.Nil || f.Limit > 10) {
		return false
	}
	switch f.State {
	case "", "running", "waiting", "idle", "ended", "error", "unknown":
		return true
	}
	return false
}

func (s *ownerServer) ownerActivity(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		w.WriteHeader(400)
		return
	}
	f := activityFilter{owner: true}
	for key, values := range query {
		if len(values) != 1 || values[0] == "" {
			w.WriteHeader(400)
			return
		}
		v := values[0]
		switch key {
		case "project_id", "device_id", "session_id", "ticket_id":
			id, e := uuid.Parse(v)
			if e != nil || id == uuid.Nil {
				w.WriteHeader(400)
				return
			}
			switch key {
			case "ticket_id":
				f.Ticket = id
			case "project_id":
				f.Project = id
			case "device_id":
				f.Device = id
			case "session_id":
				f.Session = id
			}
		case "agent":
			f.Agent = v
		case "state":
			f.State = v
		case "offset":
			f.Offset, err = strconv.Atoi(v)
		case "limit":
			f.Limit, err = strconv.Atoi(v)
		default:
			w.WriteHeader(400)
			return
		}
		if err != nil {
			w.WriteHeader(400)
			return
		}
	}
	if !f.valid() {
		w.WriteHeader(400)
		return
	}
	page, err := activityResponse(r.Context(), s.store.Pool, s.store.Workspace, f)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	_ = json.NewEncoder(w).Encode(page)
}
