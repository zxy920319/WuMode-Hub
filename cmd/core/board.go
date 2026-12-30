package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/compat"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

const boardPath = "/app/board"

type boardProject struct {
	Category, Background string
	Dimming              int
	DefaultType          string
	ID                   uuid.UUID
	Name, Description    string
}

// Display-only. A progress report must never change the requirements snapshot.
const activeProgressSQL = `coalesce((SELECT pr.summary FROM executions ex JOIN remote_progress pr USING(workspace_id,project_id)
 WHERE pr.execution_id=ex.id AND (ex.workspace_id,ex.project_id,ex.ticket_id,ex.session_id,ex.assignment_epoch)=(w.workspace_id,w.project_id,w.id,w.session_id,w.assignment_epoch)
 AND ex.state='active' ORDER BY pr.recorded_at DESC,pr.request_id DESC LIMIT 1),'')`

// These reads have already joined the latest edit as ed.
const joinedStateVersion = `coalesce(CASE WHEN (ed.ticket->>'board_row_version')::bigint=w.row_version THEN (ed.ticket->>'board_state_version')::bigint END,w.row_version)`

// The owner board shows the current execution's reason. A progress report
// or a block on a prior assignment is not the reason for this interruption.
// Keep the original attention summary for imported cards and other notices.
const boardReasonSQL = `CASE WHEN w.state='blocked' AND w.session_id IS NOT NULL THEN
 coalesce((SELECT b.reason FROM executions ex JOIN run_events b
 ON (b.workspace_id,b.project_id,b.ticket_id,b.execution_id)=(ex.workspace_id,ex.project_id,ex.ticket_id,ex.id)
 WHERE (ex.workspace_id,ex.project_id,ex.ticket_id,ex.session_id,ex.assignment_epoch)
 = (w.workspace_id,w.project_id,w.id,w.session_id,w.assignment_epoch)
 AND ex.state='active' AND b.kind='block' ORDER BY b.version DESC LIMIT 1),'')
 WHEN w.state='blocked' THEN coalesce((SELECT nullif(m.note,'') FROM owner_board_moves m
 WHERE (m.workspace_id,m.project_id,m.ticket_id,m.version,m.state)
 = (w.workspace_id,w.project_id,w.id,` + joinedStateVersion + `,w.state)),r.record->'attention'->>'summary','')
 ELSE coalesce(r.record->'attention'->>'summary','') END`

type boardCard struct {
	Outcomes                                                        []db.RecordedOutcome `db:"-" json:",omitempty"`
	Checks                                                          []string             `json:",omitempty"`
	FileCount                                                       int
	Cover                                                           json.RawMessage
	Type, WorkBranch, TargetBranch                                  string
	TaskScope, OutOfScope, ResourceScopes                           []string
	Resources, Tools                                                string
	Native, Prepared                                                bool
	Specs, Dependencies                                             []string
	Activity                                                        []string
	Background                                                      *db.IdeaBackground `db:"-"`
	Sessions                                                        []linkedSession    `db:"-"`
	ID                                                              uuid.UUID
	Parent                                                          *uuid.UUID
	Key, Title, State, Description, Goal, GoalSource, GoalSourceKey string
	GoalVersion                                                     int64
	Assignee, Priority, Attention, Summary                          string
	Criteria, Tags, Evidence                                        []string
	Historical, Archived                                            bool
	Reason, Commit, Progress                                        string
	Version                                                         int64
	Editable, Structural                                            bool
	Due                                                             string
	Rank                                                            int64
	ClosedAsIs                                                      bool
	Restorable, Manual, CanStop                                     bool
	Scope                                                           json.RawMessage
	CompletionMove                                                  json.RawMessage `json:",omitempty"`
}

func (s *ownerServer) board(w http.ResponseWriter, r *http.Request, owner uuid.UUID) {
	ctx, pool, workspace := r.Context(), s.store.Pool, s.store.Workspace
	w.Header().Set("Content-Type", "application/json")
	if r.Method == "POST" && r.URL.Path == boardPath+"/context-preview" {
		s.contextPreview(w, r, owner)
		return
	}
	if r.Method == "GET" && r.URL.Path == boardPath+"/home-health" {
		w.Header().Set("Cache-Control", "private, no-store")
		if r.URL.RawQuery != "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(s.homeHealth(ctx))
		return
	}
	if r.Method == "GET" && r.URL.Path == boardPath+"/activity" {
		s.ownerActivity(w, r)
		return
	}
	if r.Method == "POST" && r.URL.Path == boardPath+"/files" {
		var in remote.Request
		if !readLimited(w, r, &in, remote.RequestLimit("files")) || in.Project == uuid.Nil {
			w.WriteHeader(400)
			return
		}
		s.files(w, r, in, owner, remote.Response{}, nil)
		return
	}
	if r.Method == "POST" && r.URL.Path == boardPath+"/find" {
		s.findObjects(w, r)
		return
	}
	if r.Method == "POST" && r.URL.Path == boardPath+"/ideas" {
		s.ownerIdeas(w, r, owner)
		return
	}
	if r.Method == "POST" && r.URL.Path == boardPath+"/automation" {
		s.automation(w, r, owner)
		return
	}
	if r.Method == "POST" && r.URL.Path == boardPath+"/waza" {
		s.waza(w, r, owner)
		return
	}
	if r.Method == "POST" && r.URL.Path == boardPath+"/launch" {
		s.launchLink(w, r)
		return
	}
	if (r.Method == "POST" && r.URL.Path == boardPath+"/vault/control") || (r.Method == "GET" && strings.HasPrefix(r.URL.Path, boardPath+"/vault/history/")) {
		s.vaultHistory(w, r, owner)
		return
	}
	if r.Method == "POST" && r.URL.Path == boardPath+"/vault/dispatch" {
		s.vaultDispatch(w, r, owner)
		return
	}
	if r.URL.Path == boardPath+"/vault" {
		s.vaultOwner(w, r, owner)
		return
	}
	if r.URL.Path == boardPath+"/workspace" || strings.HasPrefix(r.URL.Path, boardPath+"/workspace/") {
		s.workspacePanel(w, r, owner)
		return
	}
	if r.URL.Path == boardPath+"/properties" && r.Method == "POST" {
		s.boardProperties(w, r)
		return
	}
	if r.URL.Path == boardPath+"/delivery" && r.Method == "POST" {
		var input struct {
			Project, Request uuid.UUID
			Revision         int64
			Change           json.RawMessage
		}
		if !readLimited(w, r, &input, 262144) || input.Project == uuid.Nil || input.Request == uuid.Nil {
			w.WriteHeader(400)
			return
		}
		data, _ := json.Marshal(input)
		cmd := db.Command{WorkspaceID: workspace, ProjectID: input.Project, ActorID: owner, Key: input.Request, Operation: "POST /app/board/delivery", Payload: data}
		_, _, err := db.ExecuteOnce(ctx, pool, cmd, func(ctx context.Context, q *db.Queries) (db.Reply, []db.Message, error) {
			return q.ChangeDelivery(ctx, cmd, input.Revision, input.Change)
		})
		if err != nil {
			w.WriteHeader(409)
			return
		}
		boardCommitted()
		w.WriteHeader(204)
		return
	}
	if r.Method == "POST" && r.URL.Path == boardPath+"/edit" {
		var e db.BoardEdit
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 262144))
		dec.DisallowUnknownFields()
		if !single(r, "Content-Type", "application/json") || dec.Decode(&e) != nil || dec.Decode(new(any)) != io.EOF || !e.Valid() {
			w.WriteHeader(400)
			return
		}
		data, _ := json.Marshal(e)
		cmd := db.Command{WorkspaceID: workspace, ProjectID: e.Project, ActorID: owner, Key: e.Request, Operation: "POST /app/board/edit/" + e.ID.String(), Payload: data}
		_, _, err := db.ExecuteOnce(ctx, pool, cmd, func(ctx context.Context, q *db.Queries) (db.Reply, []db.Message, error) {
			if e.Placement != nil && e.Placement.Lane != "" {
				return q.ArrangeOwnerCard(ctx, workspace, owner, e)
			}
			if e.Create {
				if e.Version != 1 {
					return db.Reply{}, nil, db.ErrInvalidCommand
				}
				if err := q.CaptureBoardTask(ctx, workspace, owner, e); err != nil {
					return db.Reply{}, nil, err
				}
			}
			return q.ApplyBoardEdit(ctx, workspace, e)
		})
		var gap db.DeliveryGap
		if errors.As(err, &gap) {
			w.WriteHeader(422)
			_ = json.NewEncoder(w).Encode(map[string]string{"delivery": gap.Error()})
			return
		}
		var impact *db.ReopenRequired
		if errors.As(err, &impact) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(impact)
			return
		}
		var warning *db.MoveWarning
		if errors.As(err, &warning) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(422)
			_ = json.NewEncoder(w).Encode(warning)
			return
		}
		switch {
		case errors.Is(err, pgx.ErrNoRows), errors.Is(err, db.ErrKeyReused):
			w.WriteHeader(409)
		case errors.Is(err, db.ErrInvalidCommand):
			w.WriteHeader(400)
		case err != nil:
			w.WriteHeader(503)
		default:
			boardCommitted()
			if e.Create {
				var key string
				if err := pool.QueryRow(ctx, ticketKeySQL, workspace, e.Project, e.ID).Scan(&key); err != nil {
					w.WriteHeader(503)
					return
				}
				compat.SetHeader(w.Header(), compat.TicketKeyHeader, compat.LegacyTicketKey, key)
			}
			w.WriteHeader(204)
		}
		return
	}
	if r.Method == "POST" {
		var req struct {
			ID, Project uuid.UUID
			Title       string
		}
		if !readBody(w, r, &req) || req.ID == uuid.Nil || req.Project == uuid.Nil {
			w.WriteHeader(400)
			return
		}
		title := strings.TrimSpace(req.Title)
		if title == "" || utf8.RuneCountInString(title) > 200 || strings.ContainsAny(title, "\x00\r\n") {
			w.WriteHeader(400)
			return
		}
		// Lock the project through the insert so archival cannot race capture.
		// A retry with the same id must match the original owner and content.
		var ticketKey string
		accepted := false
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			err := db.New(tx).LockTicketProject(ctx, workspace, req.Project, false)
			if err == pgx.ErrNoRows {
				return nil
			}
			if err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `INSERT INTO ticket_work(workspace_id,project_id,id)
    VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, workspace, req.Project, req.ID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM owner_captures WHERE workspace_id=$1 AND project_id=$2 AND id=$3 AND owner_id=$4 AND title=$5)`, workspace, req.Project, req.ID, owner, title).Scan(&accepted)
			} else {
				_, err = tx.Exec(ctx, `INSERT INTO owner_captures(workspace_id,project_id,id,owner_id,title,task_type) SELECT $1,$2,$3,$4,$5,default_ticket_type FROM projects WHERE workspace_id=$1 AND id=$2`, workspace, req.Project, req.ID, owner, title)
				accepted = err == nil
			}
			if err == nil && accepted {
				err = tx.QueryRow(ctx, ticketKeySQL, workspace, req.Project, req.ID).Scan(&ticketKey)
			}
			return err
		})
		if err != nil {
			w.WriteHeader(503)
		} else if !accepted {
			w.WriteHeader(409)
		} else {
			boardCommitted()
			compat.SetHeader(w.Header(), compat.TicketKeyHeader, compat.LegacyTicketKey, ticketKey)
			w.WriteHeader(204)
		}
		return
	}
	if day, ok := strings.CutPrefix(r.URL.Path, boardPath+"/home/"); ok && r.Method == "GET" {
		date, raw, _ := strings.Cut(day, "/")
		_, err := time.Parse(time.DateOnly, date)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		recent := []uuid.UUID{}
		if raw != "" {
			for _, part := range strings.Split(raw, ",") {
				id, err := uuid.Parse(part)
				if err != nil || len(recent) >= 12 {
					w.WriteHeader(400)
					return
				}
				recent = append(recent, id)
			}
		}
		var data json.RawMessage
		defaultID, found := s.requestProject(w, r, false)
		if !found {
			return
		}
		err = pool.QueryRow(ctx, homeBoardSQL, workspace, date, recent, defaultID).Scan(&data)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		_ = json.NewEncoder(w).Encode(data)
		return
	}
	if (r.URL.Path == boardPath+"/delivery-summary" || r.URL.Path == boardPath+"/release-summary") && r.Method == "GET" {
		release := r.URL.Path == boardPath+"/release-summary"
		books, e := db.New(pool).DeliverySummaries(ctx, workspace, release)
		if e != nil {
			w.WriteHeader(503)
			return
		}
		summary := map[uuid.UUID][]db.ReleaseTarget{}
		result := map[uuid.UUID][]string{}
		for id, l := range books {
			if release {
				if l.ProjectStage != db.Archived && len(l.Inventory) > 0 {
					for j := range l.Inventory {
						row := &l.Inventory[j]
						row.Main = nil
						row.Artifacts = nil
						row.Evidence = ""
					}
					summary[id] = l.Inventory
				}
				continue
			}
			if l.ProjectStage != db.InUse {
				continue
			}
			for ticket, plan := range l.Plans {
				if plan.Pending() {
					result[id] = append(result[id], ticket)
				}
			}
		}
		if release {
			_ = json.NewEncoder(w).Encode(summary)
			return
		}
		_ = json.NewEncoder(w).Encode(result)
		return
	}
	if r.URL.Path == boardPath {
		defaultID, found := s.requestProject(w, r, false)
		if !found {
			return
		}
		rows, err := pool.Query(ctx, `SELECT category,background,dimming,default_ticket_type,id,name,description FROM projects WHERE workspace_id=$1 AND NOT archived ORDER BY id=$2 DESC,name,id`, workspace, defaultID)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		projects, err := pgx.CollectRows(rows, pgx.RowToStructByPos[boardProject])
		if err != nil {
			w.WriteHeader(503)
			return
		}
		_ = json.NewEncoder(w).Encode(projects)
		return
	}
	projectPath, ticketPath, detail := strings.Cut(strings.TrimPrefix(r.URL.Path, boardPath+"/"), "/")
	project, err := uuid.Parse(projectPath)
	if err != nil {
		w.WriteHeader(400)
		return
	}
	if detail && ticketPath == "delivery" && r.Method == "GET" {
		l, e := db.New(pool).DeliveryView(ctx, workspace, project)
		if e != nil {
			w.WriteHeader(503)
			return
		}
		_ = json.NewEncoder(w).Encode(l)
		return
	}
	// Only fetch the full recorded evidence on explicit drill-down.
	ticketPath, milestoneRead := strings.CutSuffix(ticketPath, "/milestone")
	ticketPath, pageOffset, _ := strings.Cut(ticketPath, "/ideas/")
	var ticket *uuid.UUID
	if detail {
		id, err := uuid.Parse(ticketPath)
		if err != nil && strings.Contains(ticketPath, "-") {
			err = pool.QueryRow(ctx, resolveTicketSQL, workspace, project, strings.ToUpper(ticketPath)).Scan(&id)
			if err == pgx.ErrNoRows {
				w.WriteHeader(404)
				return
			}
			if err != nil {
				w.WriteHeader(503)
				return
			}
		}
		if err != nil || id == uuid.Nil {
			w.WriteHeader(400)
			return
		}
		ticket = &id
	}
	if ticket != nil && r.Method == "GET" && milestoneRead && pageOffset == "" {
		w.Header().Set("Cache-Control", "private, no-store")
		var view db.MilestoneProgress
		err = pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
			var readErr error
			view, readErr = db.New(tx).MilestoneProgress(ctx, db.RemoteContextParams{WorkspaceID: workspace, ProjectID: project, ID: *ticket})
			return readErr
		})
		if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, db.ErrInvalidCommand) {
			w.WriteHeader(404)
			return
		}
		if err != nil {
			w.WriteHeader(503)
			return
		}
		_ = json.NewEncoder(w).Encode(view)
		return
	}
	if !detail && r.URL.Query().Has("index") {
		s.boardIndex(w, r, project)
		return
	}
	// Read state from Core, using the immutable archive for source metadata only.
	rows, err := pool.Query(ctx, db.BoardView+` SELECT
 CASE WHEN $3::uuid IS NULL THEN ARRAY[]::text[] ELSE ARRAY(
 SELECT concat_ws(' · ',ac->>'id',ac->>'text',ac->>'verification',ac#>>'{check,product}',ac#>>'{check,environment}',ac#>>'{check,version}')
 FROM json_array_elements(nullif((coalesce(ed.ticket,r.record)->'definition'->'acceptance')::text,'null')::json) ac
 WHERE ac->'check' IS NOT NULL OR ac->>'verification' IN ('human','mixed')) END,
 (SELECT count(distinct (a.file_id,a.version_id)) FROM file_refs a JOIN project_files f ON (f.workspace_id,f.project_id,f.id)=(a.workspace_id,a.project_id,a.file_id) WHERE (a.workspace_id,a.project_id,a.target)=(w.workspace_id,w.project_id,w.id) AND a.kind IN ('ticket','delivery') AND f.deleted_at IS NULL),
 (SELECT json_build_object('file_id',a.file_id,'version_id',a.version_id) FROM file_refs a JOIN project_files f ON (f.workspace_id,f.project_id,f.id)=(a.workspace_id,a.project_id,a.file_id) WHERE (a.workspace_id,a.project_id,a.target)=(w.workspace_id,w.project_id,w.id) AND a.cover AND f.deleted_at IS NULL),coalesce(ed.ticket->>'type',r.record->>'type',c.task_type,'general'),coalesce(ed.ticket->>'work_branch',r.record->>'work_branch',''),coalesce((SELECT target FROM run_events WHERE workspace_id=w.workspace_id AND project_id=w.project_id AND ticket_id=w.id AND target IS NOT NULL ORDER BY version DESC LIMIT 1),ed.ticket->>'target_branch',r.record->>'target_branch',''),
 ARRAY(SELECT json_array_elements_text(nullif((coalesce(ed.ticket,r.record)->'definition'->'scope')::text,'null')::json)),
 ARRAY(SELECT json_array_elements_text(nullif((coalesce(ed.ticket,r.record)->'definition'->'out_of_scope')::text,'null')::json)),
 ARRAY(SELECT json_array_elements_text(nullif((coalesce(ed.ticket,r.record)->'definition'->'resource_scopes')::text,'null')::json)),
coalesce(ed.ticket->'definition'->>'board_references',''),coalesce(ed.ticket->'definition'->>'board_tools',''),c.id IS NOT NULL,coalesce((ed.ticket->>'prepared')::boolean,false),
 ARRAY(SELECT json_array_elements_text(coalesce(nullif((coalesce(ed.ticket,r.record)->'definition'->'spec_ids')::text,'null')::json,'[]'::json))),
 ARRAY(SELECT json_array_elements_text(coalesce(nullif((coalesce(ed.ticket,r.record)->'definition'->'depends_on_ids')::text,'null')::json,'[]'::json))),
 CASE WHEN $3::uuid IS NULL THEN ARRAY[]::text[] ELSE ARRAY(
 SELECT num.ticket_key||' · '||line FROM (
 SELECT at,concat_ws(' · ',at,CASE WHEN session_actor.role='owner' THEN 'Owner' ELSE 'Agent · chat' END,previous_state,state,nullif(note,'')) AS line FROM owner_board_moves om JOIN actors session_actor ON session_actor.workspace_id=om.workspace_id AND session_actor.id=om.actor_id WHERE om.workspace_id=w.workspace_id AND om.project_id=w.project_id AND om.ticket_id=w.id
 UNION ALL SELECT recorded_at,concat_ws(' · ',recorded_at,source,previous_state,'in_progress',reason,(SELECT ticket_key FROM ticket_numbers WHERE project_id=w.project_id AND ticket_id=descendant_id))
 FROM parent_backfills WHERE workspace_id=w.workspace_id AND project_id=w.project_id AND ticket_id=w.id
 UNION ALL SELECT recorded_at AS at,concat_ws(' · ',recorded_at,kind,session_id,reason,nullif(previous_target,''),target,recipient,acknowledged) AS line FROM run_events WHERE workspace_id=w.workspace_id AND project_id=w.project_id AND ticket_id=w.id
 UNION ALL SELECT ex.started_at AS at,concat_ws(' · ',ex.started_at,ai.provider,ex.state,ex.id) AS line FROM executions ex
 JOIN collaboration_sessions cs ON (cs.workspace_id,cs.project_id,cs.id)=(ex.workspace_id,ex.project_id,ex.session_id)
 LEFT JOIN agent_instances ai ON ai.workspace_id=cs.workspace_id AND ai.actor_id=cs.actor_id
 WHERE (ex.workspace_id,ex.project_id,ex.ticket_id)=(w.workspace_id,w.project_id,w.id)
 UNION ALL SELECT pr.recorded_at,concat_ws(' · ',pr.recorded_at,pr.summary) FROM remote_progress pr JOIN executions ex ON (ex.workspace_id,ex.project_id,ex.id)=(pr.workspace_id,pr.project_id,pr.execution_id)
 WHERE (ex.workspace_id,ex.project_id,ex.ticket_id)=(w.workspace_id,w.project_id,w.id)
 UNION ALL SELECT cr.recorded_at,concat_ws(' · ',cr.recorded_at,CASE WHEN cr.session_id IS NULL THEN 'Owner' ELSE 'Agent' END,cr.actor_id,cr.session_id,
 'v'||(snap.canonical_json::json->'ticket'->>'task_version'),snap.canonical_json::json->'ticket'->>'title',
 snap.canonical_json::json->'edit_record'->>'fields') FROM context_snapshots snap JOIN command_receipts cr ON cr.workspace_id=snap.workspace_id AND cr.project_id=snap.project_id AND cr.etag=snap.id::text AND cr.operation IN ('POST /app/board/edit/'||w.id::text,'POST /remote/v1/manage/task/'||w.id::text)
 WHERE (snap.workspace_id,snap.project_id,snap.ticket_id)=(w.workspace_id,w.project_id,w.id)
 ) events ORDER BY at DESC) END,w.id, l.parent_ticket_id,
 num.ticket_key,
 COALESCE(ed.ticket->>'title',c.title,r.record->>'title',w.id::text),w.state,
 COALESCE(ed.ticket->'definition'->>'description',r.record->'definition'->>'description',''),
 COALESCE(ed.ticket->'definition'->>'goal',''),
 COALESCE(ed.ticket->'definition'->>'goal_source',''), COALESCE(ed.ticket->'definition'->>'goal_source_key',''),
 coalesce((ed.ticket->>'task_version')::bigint,0),
 CASE WHEN w.state='in_progress' AND w.session_id IS NULL AND EXISTS(SELECT FROM owner_board_moves m WHERE (m.workspace_id,m.project_id,m.ticket_id,m.version,m.state)=(w.workspace_id,w.project_id,w.id,`+joinedStateVersion+`,w.state)) THEN 'Owner' WHEN w.session_id IS NOT NULL AND w.state NOT IN ('done','cancelled') THEN coalesce(ai.provider,'Agent')
 WHEN r.record->'assignee'->>'kind'='agent' THEN coalesce(ag.record->>'name','Agent')
 WHEN r.record->'assignee'->>'kind'='owner' THEN 'Owner' ELSE '' END,
 coalesce(ed.ticket->>'priority',r.record->>'priority',''),
 coalesce(nullif(r.record->'attention'->>'kind','none'),''),
 coalesce((SELECT concat_ws(' · ','Closed as-is',count(ac->>'evidence')||'/'||jsonb_array_length(st.criteria),st.at,st.note) FROM owner_stops st LEFT JOIN LATERAL jsonb_array_elements(st.criteria) ac ON true WHERE st.workspace_id=w.workspace_id AND st.project_id=w.project_id AND st.ticket_id=w.id AND st.version=`+joinedStateVersion+` GROUP BY st.criteria,st.at,st.note),(SELECT summary FROM group_decisions g WHERE g.workspace_id=w.workspace_id AND g.project_id=w.project_id AND g.ticket_id=w.id AND g.version=`+db.BoardResultVersion+`),res.payload->>'summary',cl.record->>'summary',done.record->>'summary',''),
 ARRAY(SELECT criterion->>'text' FROM json_array_elements(coalesce(nullif((coalesce(ed.ticket,r.record)->'definition'->'acceptance')::text,'null')::json,'[]'::json)) criterion WHERE criterion->>'text' IS NOT NULL),
 ARRAY(SELECT json_array_elements_text(coalesce(nullif(coalesce(ed.ticket->'tags',r.record->'tags')::text,'null')::json,'[]'::json))),
 CASE WHEN $3::uuid IS NULL THEN ARRAY[]::text[] ELSE ARRAY(
 SELECT concat_ws(' · ',ac->>'id',ac->>'text',coalesce(ac->>'evidence','Unverified')) FROM owner_stops st CROSS JOIN LATERAL jsonb_array_elements(st.criteria) ac WHERE st.workspace_id=w.workspace_id AND st.project_id=w.project_id AND st.ticket_id=w.id AND st.version=`+joinedStateVersion+`
 UNION ALL SELECT key||' · '||value FROM json_each_text(coalesce((pa.decision->'evidence')::json,res.payload->'evidence',(SELECT g.evidence::json FROM group_decisions g WHERE g.workspace_id=w.workspace_id AND g.project_id=w.project_id AND g.ticket_id=w.id AND g.version=`+db.BoardResultVersion+`),'{}'::json))
 UNION ALL
 SELECT concat_ws(' · ',item->>'id',item->>'status',item->>'evidence') FROM
 json_array_elements(coalesce(nullif((coalesce(cl.record,done.record)->'acceptance_results')::text,'null')::json,'[]'::json)) item
 WHERE item->>'evidence' IS NOT NULL
 ) END,
 (w.session_id IS NULL OR w.state IN ('done','cancelled')) AND coalesce(r.record->'assignee'->>'kind','') IN ('agent','owner'),
 COALESCE((r.record->>'archived')::boolean,false) OR coalesce(ed.ticket->>'board_archive'='true',false),
 `+boardReasonSQL+`,coalesce((SELECT git->>'Result' FROM group_decisions WHERE workspace_id=w.workspace_id AND project_id=w.project_id AND ticket_id=w.id AND version=`+db.BoardResultVersion+`),res.payload->>'result_commit',done.record->'result'->>'result_commit',''),
 `+activeProgressSQL+`,
 w.row_version, `+db.BoardContentEditable+`, `+db.BoardEditable+`,coalesce(to_char(w.due_date,'YYYY-MM-DD'),''),`+db.EffectiveRank+`,EXISTS(SELECT FROM owner_stops os WHERE (os.workspace_id,os.project_id,os.ticket_id,os.version)=(w.workspace_id,w.project_id,w.id,`+joinedStateVersion+`)),coalesce(w.state='cancelled' AND ed.ticket->>'board_state'='cancelled',false),
 coalesce(r.record->>'manual_acceptance'='true',false) OR EXISTS(SELECT FROM json_array_elements(nullif((coalesce(ed.ticket,r.record)->'definition'->'acceptance')::text,'null')::json) ac WHERE ac->>'verification'='human' AND ac->>'required'='true'),coalesce(ed.ticket->>'type',r.record->>'type',c.task_type,'general')='general' AND w.state NOT IN ('done','cancelled') AND NOT EXISTS(SELECT FROM board_links l WHERE l.parent_ticket_id=w.id),
 CASE WHEN $3::uuid IS NOT NULL THEN coalesce(
 (SELECT jsonb_build_object('closed',true,'items',st.criteria,'at',st.at,'note',st.note) FROM owner_stops st WHERE (st.workspace_id,st.project_id,st.ticket_id,st.version)=(w.workspace_id,w.project_id,w.id,`+joinedStateVersion+`)),
 CASE WHEN w.state NOT IN ('done','cancelled') THEN jsonb_build_object('closed',false,'items',coalesce(`+db.StopCriteria+`,'[]'::jsonb)) END
 ) END,
 CASE WHEN w.state='done' THEN (SELECT jsonb_build_object('at',m.at,'owner',a.role='owner','note',m.note)
 FROM owner_board_moves m JOIN actors a ON (a.workspace_id,a.id)=(m.workspace_id,m.actor_id)
 WHERE (m.workspace_id,m.project_id,m.ticket_id,m.version,m.state)=(w.workspace_id,w.project_id,w.id,`+joinedStateVersion+`,w.state)) END
 FROM ticket_work w JOIN ticket_numbers num ON (num.workspace_id,num.project_id,num.ticket_id)=(w.workspace_id,w.project_id,w.id) JOIN projects p ON p.workspace_id=w.workspace_id AND p.id=w.project_id
 LEFT JOIN edits ed ON ed.ticket_id=w.id `+db.PositionJoin+`
 LEFT JOIN legacy_records r ON r.workspace_id=w.workspace_id AND r.collection='tickets'
 AND r.source_id=w.id::text AND r.record->>'project_id'=w.project_id::text
 LEFT JOIN collaboration_sessions s ON (s.workspace_id,s.project_id,s.id)=(w.workspace_id,w.project_id,w.session_id)
 LEFT JOIN agent_instances ai ON ai.workspace_id=w.workspace_id AND ai.actor_id=s.actor_id
 LEFT JOIN legacy_records ag ON ag.workspace_id=w.workspace_id AND ag.collection='agents' AND ag.source_id=r.record->'assignee'->>'id'
 LEFT JOIN legacy_records done ON done.workspace_id=w.workspace_id AND done.collection='completions' AND done.source_id=r.record->>'current_completion_id' AND done.record->>'ticket_id'=w.id::text
 LEFT JOIN legacy_records cl ON cl.workspace_id=w.workspace_id AND cl.collection='closures' AND cl.source_id=r.record->>'current_closure_id' AND cl.record->>'ticket_id'=w.id::text
 LEFT JOIN imported_parent_acceptances pa ON (pa.workspace_id,pa.project_id,pa.ticket_id,pa.previous_version)=(w.workspace_id,w.project_id,w.id,w.row_version-1)
 LEFT JOIN LATERAL (SELECT er.payload FROM executions e JOIN execution_results er ON (er.workspace_id,er.project_id,er.execution_id)=(e.workspace_id,e.project_id,e.id)
 WHERE (e.workspace_id,e.project_id,e.ticket_id)=(w.workspace_id,w.project_id,w.id) AND e.state='completed' ORDER BY er.recorded_at DESC LIMIT 1) res ON true
 LEFT JOIN board_links l ON l.workspace_id=w.workspace_id AND l.project_id=w.project_id AND l.ticket_id=w.id
 LEFT JOIN owner_captures c ON c.workspace_id=w.workspace_id AND c.project_id=w.project_id AND c.id=w.id
 WHERE w.workspace_id=$1 AND w.project_id=$2 AND NOT p.archived AND ($3::uuid IS NULL OR w.id=$3)
 ORDER BY `+db.PositionOrder, workspace, project, ticket)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	cards, err := pgx.CollectRows(rows, pgx.RowToStructByPos[boardCard])
	if err != nil {
		w.WriteHeader(503)
		return
	}
	if ticket != nil && len(cards) == 1 {
		cards[0].Outcomes, err = db.New(pool).RecordedOutcomes(ctx, workspace, project, *ticket)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		cards[0].Sessions, err = s.linkedSessions(ctx, project, *ticket)
		if err == nil {
			offset := 0
			if value := pageOffset; value != "" {
				offset, err = strconv.Atoi(value)
				if err != nil || offset < 0 {
					w.WriteHeader(400)
					return
				}
			}
			cards[0].Background, err = db.New(pool).TicketIdeas(ctx, workspace, project, *ticket, offset)
		}
		if err != nil {
			w.WriteHeader(503)
			return
		}
	}
	_ = json.NewEncoder(w).Encode(cards)
}

// The owner home page needs titles, dates and links, never plan or evidence
// bodies. Keep the same edit precedence and lane ordering as the full board.
var homeBoardSQL = `SELECT coalesce(json_agg(json_build_object('ID',p.id,'Name',p.name,'Cards',coalesce(summary.cards,'[]'::json))
 ORDER BY p.id=$4 DESC,p.name,p.id),'[]'::json)
 FROM projects p CROSS JOIN LATERAL (
 WITH questions AS MATERIALIZED (
 SELECT DISTINCT a.ticket_id FROM assistant_dispatches a
 JOIN executions e ON (e.workspace_id,e.project_id,e.ticket_id,e.id)=(a.workspace_id,a.project_id,a.ticket_id,a.execution)
 JOIN assistant_devices d ON (d.workspace_id,d.project_id,d.device_id)=(a.workspace_id,a.project_id,a.device_id)
 WHERE a.workspace_id=$1 AND a.project_id=p.id AND e.state='active' AND d.revoked_at IS NULL
 AND a.state='claimed' AND a.phase IN ('needs_input','retryable','paused')
 ), approvals AS MATERIALIZED (
 SELECT DISTINCT jsonb_array_elements_text(f.change->'Tickets') ticket
 FROM fulfillment_events f WHERE f.workspace_id=$1 AND f.project_id=p.id AND f.change->>'Action'='request'
 AND NOT EXISTS (SELECT FROM fulfillment_events d WHERE d.workspace_id=$1 AND d.project_id=p.id
 AND d.revision>f.revision AND d.change->>'Release'=f.change->>'Release'
 AND d.change->>'Action' IN ('decision','agent_approve'))
 ), candidates AS MATERIALIZED (
 SELECT w.* FROM ticket_work w WHERE w.workspace_id=$1 AND w.project_id=p.id
 AND (w.id=ANY($3::uuid[]) OR w.id IN (SELECT ticket_id FROM questions) OR w.id::text IN (SELECT ticket FROM approvals) OR w.state IN ('blocked','in_progress') OR (w.state NOT IN ('done','cancelled') AND w.due_date<=$2::date))
 ), edits AS MATERIALIZED (` + strings.ReplaceAll(db.HomeEdits, "$2", "p.id") + `)
 SELECT json_agg(json_build_object('ID',w.id,'Key',num.ticket_key,'Title',coalesce(ed.ticket->>'title',c.title,r.record->>'title',w.id::text),
 'State',w.state,'Due',coalesce(to_char(w.due_date,'YYYY-MM-DD'),''),
 'Question',w.id IN (SELECT ticket_id FROM questions),
 'Approval',w.id::text IN (SELECT ticket FROM approvals),
 'Reason',CASE WHEN w.state='blocked' THEN left(` + boardReasonSQL + `,400) END,
 'RecoveryDevice',(SELECT a.device_id FROM assistant_dispatches a JOIN executions e
 ON (e.workspace_id,e.project_id,e.ticket_id,e.id,e.snapshot_id)=(a.workspace_id,a.project_id,a.ticket_id,a.execution,a.snapshot_id)
 WHERE (a.workspace_id,a.project_id,a.ticket_id)=($1,p.id,w.id) AND a.state='claimed'
 AND a.phase='waiting' AND a.control='' AND a.transfer IS NULL AND e.state='active' AND e.assignment_epoch=w.assignment_epoch
 ORDER BY a.updated_at DESC LIMIT 1),
 'WaitingFor',CASE WHEN w.state IN ('todo','blocked') THEN ARRAY(
 SELECT n.ticket_key FROM json_array_elements_text(nullif((coalesce(ed.ticket,r.record)#>'{definition,depends_on_ids}')::text,'null')::json) dep(id)
 JOIN ticket_work tw ON tw.workspace_id=$1 AND tw.project_id=p.id AND tw.id::text=dep.id
 JOIN ticket_numbers n ON (n.workspace_id,n.project_id,n.ticket_id)=(tw.workspace_id,tw.project_id,tw.id)
 WHERE tw.state IN ('todo','in_progress','blocked','backlog') ORDER BY n.ticket_key) END) ORDER BY ` + db.PositionOrder + `) cards
 FROM candidates w JOIN ticket_numbers num ON (num.workspace_id,num.project_id,num.ticket_id)=(w.workspace_id,w.project_id,w.id)
 LEFT JOIN edits ed ON ed.ticket_id=w.id ` + db.PositionJoin + `
 LEFT JOIN legacy_records r ON r.workspace_id=w.workspace_id AND r.collection='tickets' AND r.source_id=w.id::text AND r.record->>'project_id'=w.project_id::text
 LEFT JOIN owner_captures c ON (c.workspace_id,c.project_id,c.id)=(w.workspace_id,w.project_id,w.id)
 WHERE NOT coalesce((r.record->>'archived')::boolean,false) AND NOT coalesce(ed.ticket->>'board_archive'='true',false)
 ) summary WHERE p.workspace_id=$1 AND NOT p.archived`

// Keep the same visible cards, approvals, dependency facts and recovery device
// as Home. Only actionable items belong in the headless pending list.
var pendingSQL = `WITH cards AS (
 SELECT (p->>'ID')::uuid project_id,c FROM json_array_elements((` + homeBoardSQL + `)) p
 CROSS JOIN LATERAL json_array_elements(p->'Cards') c
 WHERE c->>'State'<>'cancelled' AND (c->>'State'<>'done' OR (c->>'Approval')::boolean)
), items AS (
 SELECT project_id,c->>'Key' ticket_key,c->>'ID' id,c->>'State' state,nullif(c->>'Due','') due,
 CASE WHEN (c->>'Approval')::boolean THEN 3 WHEN (c->>'Question')::boolean THEN 0
 WHEN c->>'RecoveryDevice' IS NOT NULL THEN CASE WHEN NOT EXISTS (
   SELECT FROM assistant_devices d WHERE d.workspace_id=$1 AND d.project_id=cards.project_id
   AND d.device_id::text=c->>'RecoveryDevice' AND d.revoked_at IS NULL AND d.expires_at>clock_timestamp()) THEN 1 END
 WHEN json_array_length(nullif((c->'WaitingFor')::text,'null')::json)>0 AND coalesce(btrim(c->>'Reason'),'')='' THEN NULL
 WHEN c->>'State'='blocked' THEN 1 WHEN nullif(c->>'Due','')::date<=$2::date THEN 2 END kind FROM cards)
 SELECT coalesce(json_agg(i ORDER BY kind=3 DESC,kind,due NULLS FIRST,ticket_key),'[]') FROM items i WHERE kind IS NOT NULL`
