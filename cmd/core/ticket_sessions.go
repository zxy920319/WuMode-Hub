package main

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"net/http"
	"sync"
	"time"
)

type linkedSession struct {
	ID, Device                          uuid.UUID
	Provider, Native, Directory, Branch string
	Last                                time.Time
	Ended, Live, Busy                   bool
}

const linkedSessionsCTE = `WITH linked AS (
 SELECT session_id, NULL::timestamptz AS at FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id=$3
 UNION ALL SELECT e.session_id, greatest(e.started_at,p.recorded_at,r.recorded_at) FROM executions e
 LEFT JOIN remote_progress p ON (p.workspace_id,p.project_id,p.execution_id)=(e.workspace_id,e.project_id,e.id)
 LEFT JOIN execution_results r ON (r.workspace_id,r.project_id,r.execution_id)=(e.workspace_id,e.project_id,e.id)
 WHERE e.workspace_id=$1 AND e.project_id=$2 AND e.ticket_id=$3
 UNION ALL SELECT unnest(array[session_id,recipient]),recorded_at FROM run_events WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3
 )`

func (s *ownerServer) linkedSessions(ctx context.Context, project, ticket uuid.UUID) ([]linkedSession, error) {
	rows, err := s.store.Pool.Query(ctx, linkedSessionsCTE+`
 SELECT c.id,c.device_id,coalesce(a.provider,''),coalesce(c.native_id,''),coalesce(b.local_path,''),coalesce(b.branch,''),greatest(c.started_at,c.ended_at,l.at),
 c.ended_at IS NOT NULL,live.id IS NOT NULL,
 EXISTS(SELECT FROM executions x WHERE x.workspace_id=c.workspace_id AND x.project_id=c.project_id AND x.session_id=c.id AND x.state='active')
 FROM (SELECT session_id,max(at) at FROM linked GROUP BY session_id) l
 JOIN collaboration_sessions c ON (c.workspace_id,c.project_id,c.id)=($1,$2,l.session_id)
 JOIN projects pr ON pr.workspace_id=c.workspace_id AND pr.id=c.project_id AND NOT pr.archived
 LEFT JOIN agent_instances a ON a.workspace_id=c.workspace_id AND a.actor_id=c.actor_id
 LEFT JOIN workspace_bindings b ON (b.workspace_id,b.project_id,b.id)=(c.workspace_id,c.project_id,c.binding_id)
 LEFT JOIN live_device_sessions live ON (live.workspace_id,live.project_id,live.id)=(c.workspace_id,c.project_id,c.id)
 ORDER BY 7 DESC,1`, s.store.Workspace, project, ticket)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[linkedSession])
}

// Restarting Core invalidates outstanding launch links. No command or path comes from a URI.
type launchGrant struct {
	Project, Session, Device uuid.UUID
	Until                    time.Time
}
type launchStore struct {
	mu      sync.Mutex
	pending map[uuid.UUID]launchGrant
}

func (l *launchStore) issue(g launchGrant) uuid.UUID {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.pending == nil {
		l.pending = make(map[uuid.UUID]launchGrant)
	}
	for k, v := range l.pending {
		if !time.Now().Before(v.Until) {
			delete(l.pending, k)
		}
	}
	if len(l.pending) >= 256 {
		return uuid.Nil
	}
	k := uuid.New()
	l.pending[k] = g
	return k
}
func (l *launchStore) take(k, p, s, d uuid.UUID) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	g, ok := l.pending[k]
	delete(l.pending, k)
	return ok && g.Project == p && g.Session == s && g.Device == d && time.Now().Before(g.Until)
}
func (s *ownerServer) launchLink(w http.ResponseWriter, r *http.Request) {
	var in struct{ Project, Ticket, Session uuid.UUID }
	if !readLimited(w, r, &in, 1024) {
		w.WriteHeader(400)
		return
	}
	s.issueLaunch(w, r, in.Project, in.Ticket, in.Session, uuid.Nil)
}
func (s *ownerServer) issueLaunch(w http.ResponseWriter, r *http.Request, project, ticket, session, device uuid.UUID) {
	list, err := s.linkedSessions(r.Context(), project, ticket)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	for _, v := range list {
		if v.ID != session || device != uuid.Nil && v.Device != device || v.Ended || !v.Live || v.Busy || v.Provider != "codex" || v.Directory == "" {
			continue
		}
		n, e := uuid.Parse(v.Native)
		if e != nil || n == uuid.Nil || n.String() != v.Native {
			continue
		}
		key := s.launches.issue(launchGrant{project, v.ID, v.Device, time.Now().Add(time.Minute)})
		if key == uuid.Nil {
			w.WriteHeader(429)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		// Installed PWAs and CLIs from before the rename still validate and open
		// the legacy scheme. Current clients accept both forms for this transition.
		_ = json.NewEncoder(w).Encode("witchup-core://ticket/" + project.String() + "/" + v.Device.String() + "/" + v.ID.String() + "/" + v.Native + "/" + key.String())
		return
	}
	w.WriteHeader(409)
}
