package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"regexp"
	"strings"
)

// Keep board ordering and dependent counts identical to the explicit export.
const historyTasks = `'tasks',(SELECT coalesce(json_agg(json_build_object(
 'id',w.id,'key',num.ticket_key,'version',w.row_version,'state',w.state,'title',coalesce(ed.ticket->>'title',r.record->>'title',c.title),
 'type',coalesce(ed.ticket->>'type',r.record->>'type',c.task_type,'general'),
 'dependency_keys',(SELECT coalesce(json_object_agg(n.ticket_id,n.ticket_key),'{}') FROM ticket_numbers n
 WHERE n.workspace_id=$1 AND n.project_id=$2 AND n.ticket_id::text IN
 (SELECT json_array_elements_text(nullif((coalesce(ed.ticket,r.record)->'definition'->'depends_on_ids')::text,'null')::json))),
 'parent_id',l.parent_ticket_id,'parent_key',(SELECT ticket_key FROM ticket_numbers WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=l.parent_ticket_id),'archived',coalesce((ed.ticket->>'board_archive')::boolean,false) OR coalesce((r.record->>'archived')::boolean,false),
 'rank',` + EffectiveRank + `) ORDER BY ` + PositionOrder + `),'[]')
 FROM ticket_work w JOIN ticket_numbers num ON (num.workspace_id,num.project_id,num.ticket_id)=(w.workspace_id,w.project_id,w.id) LEFT JOIN edits ed ON ed.ticket_id=w.id LEFT JOIN board_links l ON l.ticket_id=w.id
 LEFT JOIN owner_captures c ON (c.workspace_id,c.project_id,c.id)=(w.workspace_id,w.project_id,w.id)
 LEFT JOIN workspace_evidence r ON r.workspace_id=$1 AND r.collection='tickets' AND r.source_id=w.id::text
 ` + PositionJoin + ` WHERE w.workspace_id=$1 AND w.project_id=$2`

func (q *Queries) HistoryCandidates(ctx context.Context, w, p uuid.UUID) (json.RawMessage, error) {
	var raw json.RawMessage
	const sql = `WITH candidates AS (SELECT id FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND state IN ('todo','backlog','in_progress','blocked')), edits AS (` + HomeEdits + `), board_links AS (` + BoardLinks + `)
 SELECT json_build_object('project',json_build_object('id',$2::uuid),` + historyTasks + `
 AND w.id IN (SELECT id FROM candidates) AND NOT coalesce((ed.ticket->>'board_archive')::boolean,false)
 AND NOT coalesce((r.record->>'archived')::boolean,false)))`
	err := q.db.QueryRow(ctx, sql, w, p).Scan(&raw)
	return raw, err
}

func (q *Queries) ProjectHistory(ctx context.Context, w, p, s, id uuid.UUID) (json.RawMessage, error) {
	var raw json.RawMessage
	view := BoardView
	if id != uuid.Nil {
		view = `WITH candidates AS (SELECT id FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id=$4), edits AS (` + HomeEdits + `), board_links AS (` + BoardLinks + `) `
	}
	err := q.db.QueryRow(ctx, view+`SELECT json_build_object(
 'parent_backfills',(SELECT coalesce(json_agg(b ORDER BY ticket_id),'[]') FROM parent_backfills b
 WHERE workspace_id=$1 AND project_id=$2 AND ($4='00000000-0000-0000-0000-000000000000'::uuid OR ticket_id=$4)),
 'group_deliveries',(SELECT coalesce(json_agg(json_build_object('ticket_id',ticket_id,'ticket_key',(SELECT ticket_key FROM ticket_numbers WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$4),'version',version,'git',git,'children',children,'summary',summary) ORDER BY version DESC),'[]') FROM group_decisions WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$4 AND git IS NOT NULL),
 'ticket_revision',(SELECT json_build_object('before',prev.canonical_json::json->'ticket','after',snap.canonical_json::json->'ticket','change',snap.canonical_json::json->'edit_record')
 FROM context_snapshots snap JOIN command_receipts cr ON snap.workspace_id=cr.workspace_id AND snap.project_id=cr.project_id AND snap.id::text=cr.etag
 LEFT JOIN context_snapshots prev ON prev.workspace_id=snap.workspace_id AND prev.project_id=snap.project_id AND prev.ticket_id=snap.ticket_id
 AND prev.id::text=snap.canonical_json::json->'edit_record'->>'previous_snapshot'
 WHERE snap.workspace_id=$1 AND snap.project_id=$2 AND snap.id=$4
 AND cr.operation IN ('POST /app/board/edit/'||snap.ticket_id::text,'POST /remote/v1/manage/task/'||snap.ticket_id::text)),
 'ticket_edits',(SELECT coalesce(json_agg(json_build_object('actor',cr.actor_id,'session',cr.session_id,'at',cr.recorded_at,'snapshot',snap.id,
 'version',snap.canonical_json::json->'ticket'->'task_version','title',snap.canonical_json::json->'ticket'->>'title','type',snap.canonical_json::json->'ticket'->>'type','goal',snap.canonical_json::json->'ticket'->'definition'->>'goal','change',snap.canonical_json::json->'edit_record') ORDER BY cr.recorded_at DESC),'[]')
 FROM command_receipts cr JOIN context_snapshots snap ON snap.workspace_id=cr.workspace_id AND snap.project_id=cr.project_id AND snap.id::text=cr.etag
 WHERE cr.workspace_id=$1 AND cr.project_id=$2 AND snap.ticket_id=$4 AND cr.operation IN ('POST /app/board/edit/'||$4::uuid::text,'POST /remote/v1/manage/task/'||$4::uuid::text)),
 'parent_closures',(SELECT coalesce(json_agg(json_build_object('session',g.session_id,'at',g.recorded_at,'version',g.version,'summary',g.summary,'children',g.children,'evidence',g.evidence) ORDER BY g.version DESC),'[]')
 FROM group_decisions g WHERE g.workspace_id=$1 AND g.project_id=$2 AND g.ticket_id=$4 AND g.git IS NULL),
 'chat_closures',(SELECT coalesce(json_agg(json_build_object('session',cr.session_id,'actor',cr.actor_id,'at',cr.recorded_at,'decision',convert_from(cr.response,'UTF8')::json->'context')),'[]')
 FROM command_receipts cr WHERE cr.workspace_id=$1 AND cr.project_id=$2 AND cr.operation='POST /remote/v1/manage/force_close/'||$4::uuid::text),
 'chat_continuations',(SELECT coalesce(json_agg(json_build_object('session',cr.session_id,'actor',cr.actor_id,'at',cr.recorded_at,'decision',convert_from(cr.response,'UTF8')::json->'context')),'[]')
 FROM command_receipts cr WHERE cr.workspace_id=$1 AND cr.project_id=$2 AND cr.operation='POST /remote/v1/manage/continue_work/'||$4::uuid::text),
 'reopen_confirmations',(SELECT coalesce(json_agg(json_build_object('session',cr.session_id,'actor',cr.actor_id,'at',cr.recorded_at,'decision',convert_from(cr.response,'UTF8')::json->'context')),'[]')
 FROM command_receipts cr WHERE cr.workspace_id=$1 AND cr.project_id=$2 AND cr.session_id IS NOT NULL
 AND cr.operation='POST /remote/v1/manage/task/'||$4::uuid::text
 AND convert_from(cr.response,'UTF8')::json->'context'->>'kind'='agent_relayed_confirmation'),
 'access_requests',(SELECT coalesce(json_agg(json_build_object('id',id,'action',action,'expires',expires_at,
 'decision',coalesce(decision,CASE WHEN expires_at<=clock_timestamp() THEN 'expired' ELSE 'pending' END))),'[]')
 FROM access_requests WHERE workspace_id=$1 AND project_id=$2 AND session_id=$3 AND id=$4),
 'project',(SELECT json_build_object('id',id,'key',project_key,'name',name,'description',description,'version',row_version,'archived',archived,'default_type',default_ticket_type) FROM projects WHERE workspace_id=$1 AND id=$2),
 'revisions',(SELECT coalesce(json_agg(r ORDER BY revision DESC),'[]') FROM document_revisions r
 WHERE workspace_id=$1 AND project_id=$2 AND document_id=$4),
  'contributions',(SELECT coalesce(json_agg(json_build_object('ticket_id',x.ticket_id,'ticket_key',(SELECT ticket_key FROM ticket_numbers WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=x.ticket_id),'repository',er.payload->'git'->'Repository','target',er.payload->'git'->'Target','merge',m)),'[]')
 FROM executions x JOIN execution_results er ON (er.workspace_id,er.project_id,er.execution_id)=(x.workspace_id,x.project_id,x.id)
 CROSS JOIN LATERAL json_array_elements((er.payload->'git'->'Merges')::json) m
 WHERE x.workspace_id=$1 AND x.project_id=$2 AND ($4='00000000-0000-0000-0000-000000000000'::uuid OR x.ticket_id=$4)),
 'records',(SELECT coalesce(json_agg(r ORDER BY created_at),'[]') FROM project_records r WHERE workspace_id=$1 AND project_id=$2 AND ($4::uuid='00000000-0000-0000-0000-000000000000'::uuid OR id=$4) AND kind<>'attachment' AND (recipient IS NULL OR recipient=$3 OR session_id=$3)),
 'documents',(SELECT coalesce(json_agg(d),'[]') FROM documents d WHERE workspace_id=$1 AND project_id=$2 AND ($4='00000000-0000-0000-0000-000000000000'::uuid OR id=$4)),
 `+historyTasks+` AND ($4='00000000-0000-0000-0000-000000000000'::uuid OR w.id=$4)),
 'sessions',(SELECT coalesce(json_agg(json_build_object('id',id,'ended_at',ended_at)),'[]') FROM collaboration_sessions WHERE workspace_id=$1 AND project_id=$2 AND $4::uuid='00000000-0000-0000-0000-000000000000'))`, w, p, s, id).Scan(&raw)
	return raw, err
}

func (q *Queries) ManageProject(ctx context.Context, c Command, in remote.Request) (Reply, []Message, error) {
	w, p, s, id, v := c.WorkspaceID, c.ProjectID, *c.SessionID, in.Object, in.Version
	bad := func() (Reply, []Message, error) { return Reply{}, nil, ErrInvalidCommand }
	if id == uuid.Nil || v < 0 || strings.ContainsRune(in.Title+in.Summary+in.Source, 0) || len(in.Title) > 200 {
		return bad()
	}
	var locked uuid.UUID
	if err := q.db.QueryRow(ctx, "SELECT id FROM projects WHERE workspace_id=$1 AND id=$2 AND (NOT archived OR $3) FOR UPDATE", w, p, in.Kind == "restore_project").Scan(&locked); err != nil {
		return Reply{}, nil, err
	}
	var err error
	var reply Reply
	var audit json.RawMessage
	advance := int64(1)
	switch in.Kind {
	case "document_relation":
		return q.changeDocumentRelation(ctx, c, in)
	case "milestone_baseline":
		return q.setMilestoneBaseline(ctx, c, in)
	case "requirement_link", "requirement_withdraw", "requirement_retire", "requirement_restore":
		return q.changeRequirement(ctx, c, in)
	case "create_project":
		if v != 0 || strings.TrimSpace(in.Title) == "" || !regexp.MustCompile("^[A-Z][A-Z0-9]{1,15}$").MatchString(in.Source) {
			return bad()
		}
		err = q.db.QueryRow(ctx, `INSERT INTO projects(workspace_id,id,project_key,name,description,default_ticket_type)
 VALUES($1,$2,$3,$4,$5,'general') ON CONFLICT DO NOTHING RETURNING id`, w, id, in.Source, in.Title, in.Summary).Scan(&locked)
	case "edit_project", "archive_project", "restore_project":
		if id != p || v == 0 || in.Kind == "edit_project" && (strings.TrimSpace(in.Title) == "" ||
			in.Source != "" && !regexp.MustCompile("^[A-Z][A-Z0-9]{1,15}$").MatchString(in.Source)) {
			return bad()
		}
		err = q.db.QueryRow(ctx, `UPDATE projects SET name=CASE WHEN $4='edit_project' THEN $5 ELSE name END,
 project_key=CASE WHEN $4='edit_project' AND $7::text<>'' THEN $7 ELSE project_key END,
 description=CASE WHEN $4='edit_project' THEN $6 ELSE description END,
 archived=($4='archive_project'),row_version=row_version+1
 WHERE workspace_id=$1 AND id=$2 AND row_version=$3 AND archived=($4='restore_project')
 AND ($4<>'archive_project' OR NOT EXISTS(SELECT FROM ticket_work WHERE workspace_id=$1 AND project_id=$2
 AND (state='in_progress' OR session_id IS NOT NULL AND state NOT IN ('done','cancelled')))) RETURNING id`,
			w, p, v, in.Kind, in.Title, in.Summary, in.Source).Scan(&locked)
		var conflict *pgconn.PgError
		if errors.As(err, &conflict) && conflict.Code == "23505" {
			return Reply{}, nil, pgx.ErrNoRows
		}
	case "publish_spec", "publish_instruction":
		if v == 0 || strings.TrimSpace(in.Summary) == "" || len(in.Summary) > 2048 || in.Title != "" || len(in.Task) != 0 {
			return bad()
		}
		// Check the stored kind under lock; a grant for one kind cannot publish the other.
		err = q.db.QueryRow(ctx, `SELECT id FROM documents WHERE workspace_id=$1 AND project_id=$2 AND id=$3
 AND kind=$4 AND row_version=$5 AND NOT archived AND body ~ '[^[:space:]]' FOR UPDATE`,
			w, p, id, strings.TrimPrefix(in.Kind, "publish_"), v).Scan(&locked)
		if err != nil {
			return Reply{}, nil, err
		}
		_, err = q.Publish(ctx, PublishParams{WorkspaceID: w, ProjectID: p, ID: id, RowVersion: v, ActorID: c.ActorID, ChangeNote: in.Summary})
	case "task":
		var e BoardEdit
		if json.Unmarshal(in.Task, &e) != nil {
			return bad()
		}
		if e.Placement != nil {
			if len(e.Placement.ConfirmedWarnings) > 0 || v == 0 || e.Archived != nil || e.State != "" || e.Plan != nil || e.Due != nil {
				return bad()
			}
		}
		e.ID, e.Project, e.Request, e.Version, e.Create = id, p, c.Key, max(1, v), v == 0
		if !e.Valid() {
			return bad()
		}
		if e.Create {
			if err = q.CaptureBoardTask(ctx, w, c.ActorID, e); err != nil {
				return Reply{}, nil, err
			}
			v = 1
		}
		// A preview binds the proposed edit, session and exact ancestor versions.
		// It is not proof of identity. The authorized planner attests to the
		// user's decision and the immutable command receipt records attribution.
		fingerprint := func(edit BoardEdit) (string, error) {
			raw, err := json.Marshal(struct {
				Session uuid.UUID
				Edit    BoardEdit
			}{s, edit})
			if err != nil {
				return "", err
			}
			digest, err := requestDigest(raw)
			return fmt.Sprintf("chat-reopen:%x", digest), err
		}
		relay := false
		if strings.HasPrefix(in.Source, "chat-reopen:") {
			if !e.intent().reviewAncestors || !e.Move || e.Parent == nil || len(e.Reopen) == 0 || e.Placement != nil || strings.TrimSpace(in.Summary) == "" || len(in.Summary) > 1024 {
				return bad()
			}
			expected, ferr := fingerprint(e)
			if ferr != nil || expected != in.Source {
				return Reply{}, nil, pgx.ErrNoRows
			}
			relay = true
		}
		reply, _, err = q.applyBoardEdit(ctx, w, e, relay, false)
		var impact *ReopenRequired
		if errors.As(err, &impact) {
			e.Reopen = map[uuid.UUID]int64{}
			for _, item := range impact.Ancestors {
				e.Reopen[item.ID] = item.Version
			}
			impact.Preview, _ = fingerprint(e)
		}
		if relay && err == nil {
			audit, _ = json.Marshal(map[string]any{"kind": "agent_relayed_confirmation", "confirmation": in.Summary, "ancestors": e.Reopen, "parent": e.Parent, "child": id, "title": e.Title, "preview": in.Source})
		}
		if e.Placement != nil {
			// Placement only changes presentation metadata.
			advance = 0
		}
	case "spec", "instruction":
		if in.Kind == "spec" && strings.TrimSpace(in.Title) == "" || in.Kind == "instruction" && in.Title != "" {
			return bad()
		}
		err = q.db.QueryRow(ctx, `WITH changed AS (UPDATE documents SET title=$5,body=$6,row_version=row_version+1 WHERE workspace_id=$1 AND project_id=$2 AND id=$3 AND kind=$4 AND row_version=$7 AND NOT archived RETURNING id),
 added AS (INSERT INTO documents(workspace_id,project_id,id,kind,title,body) SELECT $1,$2,$3,$4,$5,$6 WHERE $7=0 ON CONFLICT DO NOTHING RETURNING id)
 SELECT id FROM added UNION ALL SELECT id FROM changed`, w, p, id, in.Kind, in.Title, in.Summary, v).Scan(&locked)
	case "reference", "message", "receipt":
		var prior string
		var version int64
		var sender, recipient *uuid.UUID
		err = q.db.QueryRow(ctx, "SELECT kind,version,session_id,recipient FROM project_records WHERE workspace_id=$1 AND project_id=$2 AND id=$3 ORDER BY version DESC LIMIT 1", w, p, id).Scan(&prior, &version, &sender, &recipient)
		if err != nil && err != pgx.ErrNoRows {
			return Reply{}, nil, err
		}
		if version != v {
			return Reply{}, nil, pgx.ErrNoRows
		}
		switch in.Kind {
		case "message":
			if v != 0 || strings.TrimSpace(in.Summary) == "" {
				return bad()
			}
			recipient = &in.Recipient
			if err = q.db.QueryRow(ctx, "SELECT id FROM collaboration_sessions WHERE workspace_id=$1 AND project_id=$2 AND id=$3 AND ended_at IS NULL FOR SHARE", w, p, *recipient).Scan(&locked); err != nil {
				return Reply{}, nil, err
			}
		case "receipt":
			if prior != "message" || recipient == nil || *recipient != s {
				return bad()
			}
			recipient = sender
		case "reference":
			if v != 0 && prior != "reference" || strings.TrimSpace(in.Title) == "" || strings.TrimSpace(in.Source) == "" {
				return bad()
			}
		}
		_, err = q.db.Exec(ctx, "INSERT INTO project_records(workspace_id,project_id,id,version,kind,actor_id,session_id,recipient,title,body,source) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)", w, p, id, v+1, in.Kind, c.ActorID, s, recipient, in.Title, in.Summary, in.Source)
	default:
		return bad()
	}
	if err != nil {
		return Reply{}, nil, err
	}
	reply.Status = 200
	reply.Body, _ = json.Marshal(remote.Response{Session: s, State: in.Kind, Version: v + advance, Context: audit})
	return reply, nil, nil
}
