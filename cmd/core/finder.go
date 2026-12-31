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
 LEFT JOIN workspace_evidence r ON r.workspace_id=w.workspace_id AND r.collection='tickets' AND r.source_id=w.id::text AND r.record->>'project_id'=w.project_id::text
 LEFT JOIN owner_captures c ON (c.workspace_id,c.project_id,c.id)=(w.workspace_id,w.project_id,w.id)
 WHERE num.workspace_id=$1 AND num.ticket_key=$2 AND NOT coalesce((r.record->>'archived')::boolean,false)
 AND NOT coalesce(ed.ticket->>'board_archive'='true',false) ORDER BY p.id LIMIT 8) t`

// Resolve edits once per project and send bounded metadata only.
var findContentSQL = `WITH matches AS (
 SELECT 'project' kind,p.id,p.id project,p.name,p.project_key AS key,p.name title,'' state
 FROM projects p WHERE p.workspace_id=$1 AND NOT p.archived AND
 (strpos(lower(p.name),lower($2))>0 OR strpos(lower(p.description),lower($2))>0 OR strpos(lower(p.project_key),lower($2))>0)
 UNION ALL
 SELECT 'ticket',t.id,p.id,p.name,t.ticket_key,t.title,t.state FROM projects p CROSS JOIN LATERAL (
 WITH edits AS MATERIALIZED (` + strings.ReplaceAll(db.BoardEdits, "$2", "p.id") + `)
 SELECT w.id,num.ticket_key,coalesce(ed.ticket->>'title',c.title,r.record->>'title',num.ticket_key) title,w.state
 FROM ticket_work w JOIN ticket_numbers num ON (num.workspace_id,num.project_id,num.ticket_id)=(w.workspace_id,w.project_id,w.id)
 LEFT JOIN edits ed ON ed.ticket_id=w.id
 LEFT JOIN workspace_evidence r ON r.workspace_id=w.workspace_id AND r.collection='tickets' AND r.source_id=w.id::text AND r.record->>'project_id'=w.project_id::text
 LEFT JOIN owner_captures c ON (c.workspace_id,c.project_id,c.id)=(w.workspace_id,w.project_id,w.id)
 WHERE w.workspace_id=$1 AND w.project_id=p.id AND NOT coalesce((r.record->>'archived')::boolean,false)
 AND NOT coalesce(ed.ticket->>'board_archive'='true',false)
 AND (strpos(lower(coalesce(ed.ticket->>'title',c.title,r.record->>'title',num.ticket_key)),lower($2))>0
 OR strpos(lower(coalesce(ed.ticket->>'description',r.record->>'description','')),lower($2))>0)
 ) t WHERE p.workspace_id=$1 AND NOT p.archived
 ) SELECT coalesce(json_agg(h),'[]') FROM (
 SELECT * FROM matches ORDER BY lower(title)=lower($2) DESC,kind,title,id LIMIT 16) h`

func (s *ownerServer) findObjects(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in struct{ Query string }
	if !readLimited(w, r, &in, 4096) {
		w.WriteHeader(400)
		return
	}
	term := strings.ToUpper(strings.TrimSpace(in.Query))
	if term == "" || len([]rune(term)) > 200 || strings.ContainsRune(term, 0) {
		w.WriteHeader(400)
		return
	}
	sql := findContentSQL
	if ticketLookup.MatchString(term) {
		prefix, num, _ := strings.Cut(term, "-")
		for len(num) < 3 {
			num = "0" + num
		}
		term = prefix + "-" + num
		sql = findTicketSQL
	}
	var raw []byte
	if err := s.store.Pool.QueryRow(r.Context(), sql, s.store.Workspace, term).Scan(&raw); err != nil {
		w.WriteHeader(503)
		return
	}
	_, _ = w.Write(raw)
}
