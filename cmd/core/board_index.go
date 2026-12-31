package main

import (
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Restrict query parameters to project index reads. Other owner routes
// retain their existing query policy.
func boardIndexQuery(r *http.Request) bool {
	project, ok := strings.CutPrefix(r.URL.Path, boardPath+"/")
	if !ok || len(project) != 36 || r.URL.RawQuery == "" {
		return false
	}
	if _, err := uuid.Parse(project); err != nil {
		return false
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query["index"]) != 1 || query.Get("index") != "1" {
		return false
	}
	return len(query) == 1 || len(query) == 2 && (len(query["q"]) == 1 || len(query["page"]) == 1)
}

// Keep hierarchy, filters and optimistic versions available even outside the
// visible page. Never use an index entry as an editable ticket definition.
type boardEntry struct {
	Preview                                                *cardPreview `db:"-" json:",omitempty"`
	ID                                                     uuid.UUID
	Parent                                                 *uuid.UUID
	Key, Title, State, Goal, Assignee, Priority, Attention string
	Tags                                                   []string `json:",omitempty"`
	Historical, Archived                                   bool     `json:",omitempty"`
	Reason, Progress                                       string   `json:",omitempty"`
	Version                                                int64
	Due                                                    string `json:",omitempty"`
	Rank                                                   int64
	ClosedAsIs                                             bool `json:",omitempty"`
	Type                                                   string
	CompletedAt                                            *time.Time `json:",omitempty"`
	CompletedBy                                            string     `json:",omitempty"`
}

const indexFrom = `
 FROM ticket_work w JOIN ticket_numbers num ON (num.workspace_id,num.project_id,num.ticket_id)=(w.workspace_id,w.project_id,w.id) JOIN projects p ON p.workspace_id=w.workspace_id AND p.id=w.project_id
 LEFT JOIN edits ed ON ed.ticket_id=w.id ` + db.PositionJoin + `
 LEFT JOIN workspace_evidence r ON r.workspace_id=w.workspace_id AND r.collection='tickets'
 AND r.source_id=w.id::text AND r.record->>'project_id'=w.project_id::text
 LEFT JOIN collaboration_sessions s ON (s.workspace_id,s.project_id,s.id)=(w.workspace_id,w.project_id,w.session_id)
 LEFT JOIN agent_instances ai ON ai.workspace_id=w.workspace_id AND ai.actor_id=s.actor_id
 LEFT JOIN workspace_evidence ag ON ag.workspace_id=w.workspace_id AND ag.collection='agents' AND ag.source_id=r.record->'assignee'->>'id'
 LEFT JOIN board_links l ON l.workspace_id=w.workspace_id AND l.project_id=w.project_id AND l.ticket_id=w.id
 LEFT JOIN owner_captures c ON c.workspace_id=w.workspace_id AND c.project_id=w.project_id AND c.id=w.id
`
const indexWhere = ` WHERE w.workspace_id=$1 AND w.project_id=$2 AND NOT p.archived `

const indexSQL = db.BoardView + `, finished AS (
 SELECT ticket_id,max(at) at FROM (
 SELECT ticket_id,at FROM owner_board_moves WHERE workspace_id=$1 AND project_id=$2 AND state='done'
 UNION ALL SELECT ticket_id,recorded_at FROM manual_reviews WHERE workspace_id=$1 AND project_id=$2
 UNION ALL SELECT ticket_id,at FROM owner_stops WHERE workspace_id=$1 AND project_id=$2
 UNION ALL SELECT ticket_id,recorded_at FROM group_decisions WHERE workspace_id=$1 AND project_id=$2
 UNION ALL SELECT ticket_id,recorded_at FROM imported_parent_acceptances WHERE workspace_id=$1 AND project_id=$2
 UNION ALL SELECT e.ticket_id,er.recorded_at FROM executions e JOIN execution_results er ON (er.workspace_id,er.project_id,er.execution_id)=(e.workspace_id,e.project_id,e.id) WHERE e.workspace_id=$1 AND e.project_id=$2 AND e.state='completed'
 ) events GROUP BY ticket_id
)
SELECT w.id,l.parent_ticket_id,
 num.ticket_key,
 COALESCE(ed.ticket->>'title',c.title,r.record->>'title',w.id::text),w.state,
 COALESCE(ed.ticket->'definition'->>'goal',''),
 CASE WHEN w.state='in_progress' AND w.session_id IS NULL AND EXISTS(SELECT FROM owner_board_moves m WHERE (m.workspace_id,m.project_id,m.ticket_id,m.version,m.state)=(w.workspace_id,w.project_id,w.id,` + joinedStateVersion + `,w.state)) THEN 'Owner' WHEN w.session_id IS NOT NULL AND w.state NOT IN ('done','cancelled') THEN coalesce(ai.provider,'Agent')
 WHEN r.record->'assignee'->>'kind'='agent' THEN coalesce(ag.record->>'name','Agent')
 WHEN r.record->'assignee'->>'kind'='owner' THEN 'Owner' ELSE '' END,
 coalesce(ed.ticket->>'priority',r.record->>'priority',''),
 coalesce(nullif(r.record->'attention'->>'kind','none'),''),
 ARRAY(SELECT json_array_elements_text(coalesce(nullif(coalesce(ed.ticket->'tags',r.record->'tags')::text,'null')::json,'[]'::json))),
 (w.session_id IS NULL OR w.state IN ('done','cancelled')) AND coalesce(r.record->'assignee'->>'kind','') IN ('agent','owner'),
 COALESCE((r.record->>'archived')::boolean,false) OR coalesce(ed.ticket->>'board_archive'='true',false),
 ` + boardReasonSQL + `,
 ` + activeProgressSQL + `,
 w.row_version, coalesce(to_char(w.due_date,'YYYY-MM-DD'),''),` + db.EffectiveRank + `,EXISTS(SELECT FROM owner_stops os WHERE (os.workspace_id,os.project_id,os.ticket_id,os.version)=(w.workspace_id,w.project_id,w.id,` + joinedStateVersion + `)),
 coalesce(ed.ticket->>'type',r.record->>'type',c.task_type,'general'),
 CASE WHEN w.state='done' THEN finished.at END,
 coalesce(CASE WHEN w.state='done' THEN (
 SELECT CASE WHEN a.role='owner' THEN 'Owner' ELSE 'Agent' END
 FROM owner_board_moves m JOIN actors a ON (a.workspace_id,a.id)=(m.workspace_id,m.actor_id)
 WHERE (m.workspace_id,m.project_id,m.ticket_id,m.version,m.state)=(w.workspace_id,w.project_id,w.id,` + joinedStateVersion + `,w.state)
 ) END,'')
 ` + indexFrom + ` LEFT JOIN finished ON finished.ticket_id=w.id ` + indexWhere + ` ORDER BY ` + db.PositionOrder

func (s *ownerServer) boardIndex(w http.ResponseWriter, r *http.Request, project uuid.UUID) {
	ctx, pool, workspace := r.Context(), s.store.Pool, s.store.Workspace
	params := r.URL.Query()
	if params.Has("q") {
		rows, err := pool.Query(ctx, db.BoardView+` SELECT w.id `+indexFrom+indexWhere+` AND strpos(lower(concat_ws(' ',num.ticket_key,coalesce(ed.ticket->>'title',c.title,r.record->>'title',w.id::text),coalesce(ed.ticket->'definition'->>'description',r.record->'definition'->>'description',''))),lower($3::text))>0`, workspace, project, params.Get("q"))
		if err != nil {
			w.WriteHeader(503)
			return
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			w.WriteHeader(503)
			return
		}
		_ = json.NewEncoder(w).Encode(ids)
		return
	}
	if params.Has("page") {
		parts := strings.Split(params.Get("page"), ",")
		if len(parts) > 10 {
			w.WriteHeader(400)
			return
		}
		ids := []uuid.UUID{}
		for _, v := range parts {
			id, err := uuid.Parse(v)
			if err != nil {
				w.WriteHeader(400)
				return
			}
			ids = append(ids, id)
		}
		previews, err := s.cardPreviews(r, project, ids)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		_ = json.NewEncoder(w).Encode(previews)
		return
	}
	rows, err := pool.Query(ctx, indexSQL, workspace, project)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	entries, err := pgx.CollectRows(rows, pgx.RowToStructByPos[boardEntry])
	if err != nil {
		w.WriteHeader(503)
		return
	}
	// Fetch card content only for active lanes and the first visible done page.
	var done []boardEntry
	ids := []uuid.UUID{}
	for _, e := range entries {
		if e.State != "done" {
			ids = append(ids, e.ID)
			continue
		}
		if !e.Archived && e.Parent == nil {
			done = append(done, e)
		}
	}
	sort.SliceStable(done, func(i, j int) bool {
		a, b := done[i].CompletedAt, done[j].CompletedAt
		return a != nil && (b == nil || a.UnixMilli() > b.UnixMilli())
	})
	for _, e := range done[:min(10, len(done))] {
		ids = append(ids, e.ID)
	}
	previews, err := s.cardPreviews(r, project, ids)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	byID := map[uuid.UUID]*cardPreview{}
	for i := range previews {
		byID[previews[i].ID] = &previews[i]
	}
	for i := range entries {
		entries[i].Preview = byID[entries[i].ID]
	}
	_ = json.NewEncoder(w).Encode(entries)
}

type cardPreview struct {
	ID        uuid.UUID
	FileCount int
	Cover     json.RawMessage
}

func (s *ownerServer) cardPreviews(r *http.Request, project uuid.UUID, ids []uuid.UUID) ([]cardPreview, error) {
	rows, err := s.store.Pool.Query(r.Context(), `SELECT w.id,
 (SELECT count(distinct (a.file_id,a.version_id)) FROM file_refs a JOIN project_files f ON (f.workspace_id,f.project_id,f.id)=(a.workspace_id,a.project_id,a.file_id) WHERE (a.workspace_id,a.project_id,a.target)=(w.workspace_id,w.project_id,w.id) AND a.kind IN ('ticket','delivery') AND f.deleted_at IS NULL),
 (SELECT json_build_object('file_id',a.file_id,'version_id',a.version_id) FROM file_refs a JOIN project_files f ON (f.workspace_id,f.project_id,f.id)=(a.workspace_id,a.project_id,a.file_id) WHERE (a.workspace_id,a.project_id,a.target)=(w.workspace_id,w.project_id,w.id) AND a.cover AND f.deleted_at IS NULL)
 FROM ticket_work w JOIN projects p ON p.workspace_id=w.workspace_id AND p.id=w.project_id
 WHERE w.workspace_id=$1 AND w.project_id=$2 AND NOT p.archived AND w.id=ANY($3::uuid[])`, s.store.Workspace, project, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[cardPreview])
}
