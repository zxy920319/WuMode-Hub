package main

import (
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"net/http"
	"regexp"
	"strings"
)

var ticketLookup = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,15}-[0-9]{1,32}$`)

// Ticket numbers survive transfers. Only the current work row grants a destination.
var findTicketSQL = `SELECT coalesce(json_agg(t),'[]') FROM (
 SELECT w.id,p.id project,p.name,w.state,num.ticket_key AS key,
 coalesce(ed.ticket->>'title',c.title,r.record->>'title',num.ticket_key) title
 FROM ticket_numbers num JOIN ticket_work w ON (w.workspace_id,w.project_id,w.id)=(num.workspace_id,num.project_id,num.ticket_id)
 JOIN projects p ON (p.workspace_id,p.id)=(w.workspace_id,w.project_id) AND NOT p.archived
 LEFT JOIN LATERAL (WITH candidates AS (SELECT w.id) ` + strings.ReplaceAll(db.HomeEdits, "$2", "p.id") + `) ed ON ed.ticket_id=w.id
 LEFT JOIN legacy_records r ON r.workspace_id=w.workspace_id AND r.collection='tickets' AND r.source_id=w.id::text AND r.record->>'project_id'=w.project_id::text
 LEFT JOIN owner_captures c ON (c.workspace_id,c.project_id,c.id)=(w.workspace_id,w.project_id,w.id)
 WHERE num.workspace_id=$1 AND num.ticket_key=$2 AND NOT coalesce((r.record->>'archived')::boolean,false)
 AND NOT coalesce(ed.ticket->>'board_archive'='true',false) ORDER BY p.id LIMIT 8) t`

func (s *ownerServer) findObjects(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in struct{ Query string }
	if !readLimited(w, r, &in, 4096) {
		w.WriteHeader(400)
		return
	}
	term := strings.ToUpper(strings.TrimSpace(in.Query))
	if !ticketLookup.MatchString(term) {
		w.WriteHeader(400)
		return
	}
	prefix, num, _ := strings.Cut(term, "-")
	for len(num) < 3 {
		num = "0" + num
	}
	var raw []byte
	if err := s.store.Pool.QueryRow(r.Context(), findTicketSQL, s.store.Workspace, prefix+"-"+num).Scan(&raw); err != nil {
		w.WriteHeader(503)
		return
	}
	_, _ = w.Write(raw)
}
