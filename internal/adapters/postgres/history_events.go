package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"strings"
	"time"
)

type eventFilter struct {
	Limit                int
	Since                *time.Time
	Type, Search, Cursor string
	Expand               bool
}
type eventCursor struct {
	Scope   [32]byte
	At      time.Time
	Kind    string
	ID      string
	Version int64
}
type historyEvent struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"type"`
	ID      string    `json:"id"`
	Version int64     `json:"version"`
	Ticket  string    `json:"ticket,omitempty"`
	Title   string    `json:"title"`
	Body    string    `json:"body,omitempty"`
}

// Only immutable events. The seek tuple distinguishes equal timestamps and versions.
// A cursor is a position, never authority. Reapply all grant and recipient conditions.
func (q *Queries) HistoryEvents(ctx context.Context, w, s uuid.UUID, in remote.Request) (json.RawMessage, error) {
	var f eventFilter
	dec := json.NewDecoder(bytes.NewReader(in.Task))
	dec.DisallowUnknownFields()
	if in.BeforeRevision != 0 || in.ExactRevision != 0 || in.AfterSession != nil || in.Key != uuid.Nil || dec.Decode(&f) != nil || f.Limit < 1 || f.Limit > 25 || len(f.Type) > 256 || len(f.Search) > 256 || strings.ContainsRune(f.Type+f.Search, 0) || len(f.Cursor) > 1024 {
		return nil, ErrHistoryPage
	}
	token := f.Cursor
	f.Cursor = ""
	raw, _ := json.Marshal([]any{w, in.Project, s, in.Object, f})
	scope := sha256.Sum256(raw)
	var c eventCursor
	if token != "" {
		data, err := base64.RawURLEncoding.DecodeString(token)
		if err != nil || json.Unmarshal(data, &c) != nil || c.Scope != scope || c.At.IsZero() {
			return nil, ErrHistoryPage
		}
	}
	if in.Object != uuid.Nil {
		var exists bool
		if err := q.db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM ticket_numbers WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3)", w, in.Project, in.Object).Scan(&exists); err != nil {
			return nil, err
		}
		if !exists {
			return nil, ErrHistoryPage
		}
	}
	rows, err := q.db.Query(ctx, `WITH source AS (
 SELECT created_at AS at,'record.'||kind AS kind,id::text AS id,version,'' AS ticket,title,body FROM project_records
 WHERE workspace_id=$1 AND project_id=$2 AND $4::uuid='00000000-0000-0000-0000-000000000000' AND kind<>'attachment' AND (recipient IS NULL OR recipient=$3 OR session_id=$3)
 UNION ALL
 SELECT r.recorded_at,'progress',r.execution_id::text||'/'||r.request_id::text,1,n.ticket_key,'Progress',r.summary
 FROM remote_progress r JOIN executions e ON (e.workspace_id,e.project_id,e.id)=(r.workspace_id,r.project_id,r.execution_id)
 JOIN ticket_numbers n ON (n.workspace_id,n.project_id,n.ticket_id)=(e.workspace_id,e.project_id,e.ticket_id)
 WHERE r.workspace_id=$1 AND r.project_id=$2 AND ($4='00000000-0000-0000-0000-000000000000' OR e.ticket_id=$4)
 UNION ALL
 SELECT r.recorded_at,'result',r.id::text,1,n.ticket_key,'Execution result',coalesce(r.payload->>'summary','')
 FROM execution_results r JOIN executions e ON (e.workspace_id,e.project_id,e.id)=(r.workspace_id,r.project_id,r.execution_id)
 JOIN ticket_numbers n ON (n.workspace_id,n.project_id,n.ticket_id)=(e.workspace_id,e.project_id,e.ticket_id)
 WHERE r.workspace_id=$1 AND r.project_id=$2 AND ($4='00000000-0000-0000-0000-000000000000' OR e.ticket_id=$4)
 UNION ALL
 SELECT cr.recorded_at,'edit',snap.id::text,1,n.ticket_key,coalesce(snap.canonical_json::json->'ticket'->>'title',''),coalesce(snap.canonical_json::json->'ticket'->'definition'->>'description','')
 FROM context_snapshots snap JOIN command_receipts cr ON snap.workspace_id=cr.workspace_id AND snap.project_id=cr.project_id AND snap.id::text=cr.etag
 JOIN ticket_numbers n ON (n.workspace_id,n.project_id,n.ticket_id)=(snap.workspace_id,snap.project_id,snap.ticket_id)
 WHERE snap.workspace_id=$1 AND snap.project_id=$2 AND ($4='00000000-0000-0000-0000-000000000000' OR snap.ticket_id=$4)
 AND cr.operation IN ('POST /app/board/edit/'||snap.ticket_id::text,'POST /remote/v1/manage/task/'||snap.ticket_id::text)
 )
 SELECT at,kind,id,version,ticket,left(title,120),CASE WHEN $14 THEN body ELSE '' END FROM source
 WHERE ($5::timestamptz IS NULL OR at>=$5) AND ($6='' OR kind=$6) AND ($7='' OR strpos(lower(title||' '||body),lower($7))>0)
 AND ($8 OR (at,kind,id,version)<($9,$10,$11,$12))
 ORDER BY at DESC,kind DESC,id DESC,version DESC LIMIT $13`, w, in.Project, s, in.Object, f.Since, f.Type, f.Search, token == "", c.At, c.Kind, c.ID, c.Version, f.Limit+1, f.Expand)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]historyEvent, 0, f.Limit)
	next := ""
	for rows.Next() {
		if len(events) == f.Limit {
			last := events[len(events)-1]
			b, _ := json.Marshal(eventCursor{scope, last.At, last.Kind, last.ID, last.Version})
			next = base64.RawURLEncoding.EncodeToString(b)
			break
		}
		var e historyEvent
		if err := rows.Scan(&e.At, &e.Kind, &e.ID, &e.Version, &e.Ticket, &e.Title, &e.Body); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"project": in.Project, "events": events, "next_cursor": next})
}
