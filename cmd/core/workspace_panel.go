package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"io"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"
)

type panelCommand struct {
	SetupWish                                               *wishSetup
	SetupSpace                                              string
	ReviewDraft                                             bool
	TargetKind, TargetRef, AppliesTo                        string
	RetroKind                                               string
	TicketID                                                uuid.UUID
	Category, Background                                    string
	Dimming                                                 int
	Repository                                              *repoSetting
	Action, Name, Key, Description, Body, Title, Kind, Note string
	Project, ID                                             uuid.UUID
	Version                                                 int64
	Archived                                                bool
}

func (c panelCommand) invalidText() bool {
	return utf8.RuneCountInString(c.Name) > 200 || utf8.RuneCountInString(c.Title) > 200 || len(c.Body) > 1<<20 || strings.ContainsRune(c.Title+c.Body+c.Name+c.Note+c.Description, 0)
}

func (s *ownerServer) workspacePanel(w http.ResponseWriter, r *http.Request, owner uuid.UUID) {
	ctx, pool, ws := r.Context(), s.store.Pool, s.store.Workspace
	if r.URL.Path == boardPath+"/workspace/wishes" {
		s.wishes(w, r, owner)
		return
	}
	if strings.HasPrefix(r.URL.Path, foundationPath) {
		s.foundationDraft(w, r)
		return
	}
	if r.Method == "GET" && r.URL.Path == boardPath+"/workspace/reviews" {
		s.reviews(w, r)
		return
	}
	if r.Method == "GET" && strings.HasPrefix(r.URL.Path, boardPath+"/workspace/changes/") {
		s.readChanges(w, r)
		return
	}
	if r.Method == "GET" && strings.HasPrefix(r.URL.Path, boardPath+"/workspace/pull-links/") {
		p, err := uuid.Parse(strings.TrimPrefix(r.URL.Path, boardPath+"/workspace/pull-links/"))
		if err != nil {
			w.WriteHeader(400)
			return
		}
		data, err := pullLinks(ctx, pool, ws, p)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		_ = json.NewEncoder(w).Encode(data)
		return
	}
	if r.Method == "GET" {
		path := strings.TrimPrefix(r.URL.Path, boardPath+"/workspace")
		var result []byte
		var err error
		resource, rawID, scoped := strings.Cut(strings.TrimPrefix(path, "/"), "/")
		var id uuid.UUID
		switch resource {
		case "records", "overview", "specs", "archives", "timeline", "activity":
			id, err = uuid.Parse(rawID)
			if !scoped || err != nil {
				w.WriteHeader(400)
				return
			}
		}
		if path == "/retrospectives" || strings.HasPrefix(path, "/retrospectives/") {
			var project *uuid.UUID
			if path != "/retrospectives" {
				raw := strings.TrimPrefix(path, "/retrospectives/")
				id, e := uuid.Parse(raw)
				if e != nil {
					w.WriteHeader(400)
					return
				}
				project = &id
			}
			err = pool.QueryRow(ctx, `SELECT coalesce(json_agg(json_build_object(
   'id',r.id,'project',p.id,'revision',r.revision,'title',r.report->>'title',
   'body',r.report->>'body','kind',r.report->>'kind','ticket',r.report->>'ticket_id',
   'key',n.ticket_key,'runs',coalesce(r.report->'runs','[]'),'at',r.recorded_at)
   ORDER BY r.recorded_at DESC,r.revision DESC),'[]')
   FROM retrospectives r JOIN projects p ON (p.workspace_id,p.id)=(r.workspace_id,r.project_id)
   LEFT JOIN ticket_numbers n ON (n.workspace_id,n.project_id,n.ticket_id::text)=(r.workspace_id,r.project_id,r.report->>'ticket_id')
   WHERE r.workspace_id=$1 AND NOT p.archived AND ($2::uuid IS NULL OR r.project_id=$2)`, ws, project).Scan(&result)
		} else if resource == "records" {
			err = pool.QueryRow(ctx, db.BoardView+recordList, ws, id).Scan(&result)
		} else if resource == "overview" {
			o, e := s.overview(ctx, id)
			if e != nil {
				w.WriteHeader(404)
				return
			}
			spaces, e := s.charterOptions(ctx, id)
			if e != nil {
				w.WriteHeader(503)
				return
			}
			json.NewEncoder(w).Encode(struct {
				overview
				Spaces json.RawMessage
			}{o, spaces})
			return
		} else if resource == "specs" {
			err = pool.QueryRow(ctx, `SELECT coalesce(json_agg(t ORDER BY t.title),'[]') FROM (SELECT d.id,d.kind,v.title,d.published,d.archived FROM documents d JOIN document_revisions v ON (v.workspace_id,v.project_id,v.document_id,v.revision)=(d.workspace_id,d.project_id,d.id,d.published) WHERE d.workspace_id=$1 AND d.project_id=$2 AND d.kind='spec' AND NOT d.archived)t`, ws, id).Scan(&result)
		} else if resource == "archives" {
			err = pool.QueryRow(ctx, archiveSQL, ws, id).Scan(&result)
		} else if resource == "timeline" {
			err = pool.QueryRow(ctx, projectTimeline, ws, id).Scan(&result)
		} else if resource == "activity" {
			err = pool.QueryRow(ctx, `SELECT json_build_object(
 'sessions',coalesce((SELECT json_agg(json_build_object('provider',ai.provider,'profile',ai.profile_label,'session',cs.id,'started',cs.started_at,'ended',cs.ended_at,'branch',b.branch,'path',b.local_path,'bound',live.id IS NOT NULL,'ticket_keys',(SELECT json_object_agg(t.id,n.ticket_key) FROM ticket_work t
 JOIN ticket_numbers n ON (n.workspace_id,n.project_id,n.ticket_id)=(t.workspace_id,t.project_id,t.id)
 WHERE (t.workspace_id,t.project_id,t.session_id)=(cs.workspace_id,cs.project_id,cs.id) AND state NOT IN ('done','cancelled')),
 'tickets',ARRAY(SELECT id FROM ticket_work t WHERE (t.workspace_id,t.project_id,t.session_id)=(cs.workspace_id,cs.project_id,cs.id) AND state NOT IN ('done','cancelled'))) ORDER BY cs.started_at DESC)
 FROM collaboration_sessions cs LEFT JOIN agent_instances ai ON ai.workspace_id=cs.workspace_id AND ai.actor_id=cs.actor_id
 LEFT JOIN workspace_bindings b ON (b.workspace_id,b.project_id,b.id)=(cs.workspace_id,cs.project_id,cs.binding_id)
 LEFT JOIN live_device_sessions live ON (live.workspace_id,live.project_id,live.id)=(cs.workspace_id,cs.project_id,cs.id)
 WHERE cs.workspace_id=$1 AND cs.project_id=$2),'[]'),
 'repos',coalesce((SELECT json_agg(json_build_object('success',(SELECT success_at FROM delivery_sync s WHERE s.workspace_id=b.workspace_id AND s.project_id=b.project_id AND s.revision=b.revision),'name',full_name,'branch',canonical_branch,'method',merge_method,'revision',revision) ORDER BY revision DESC) FROM active_repository_bindings b WHERE workspace_id=$1 AND project_id=$2),'[]'),
 'reports',coalesce((SELECT json_agg(json_build_object('id',id,'revision',revision,'title',report->>'title','body',report->>'body','ticket_id',report->>'ticket_id','kind',report->>'kind','runs',coalesce(report->'runs','[]'),'at',recorded_at) ORDER BY recorded_at DESC) FROM retrospectives WHERE workspace_id=$1 AND project_id=$2),'[]'),
 'feeds',coalesce((SELECT json_agg(json_build_object('id',id,'at',created_at) ORDER BY created_at DESC) FROM calendar_feeds WHERE workspace_id=$1 AND project_id=$2 AND owner_id=$3 AND revoked_at IS NULL),'[]'),
 'files',coalesce((SELECT json_agg(json_build_object('id',id,'type',media_type,'size',byte_length,'sha',sha256)) FROM project_attachment_blobs WHERE workspace_id=$1 AND project_id=$2),'[]'),
 'tools',coalesce((SELECT json_agg(record->'requirements') FROM workspace_evidence WHERE workspace_id=$1 AND collection='tool_manifests' AND record->>'project_id'=$2::uuid::text),'[]')
 )`, ws, id, owner).Scan(&result)
		} else if strings.HasPrefix(path, "/file/") {
			parts := strings.Split(strings.TrimPrefix(path, "/file/"), "/")
			if len(parts) != 2 {
				w.WriteHeader(400)
				return
			}
			p, e := uuid.Parse(parts[0])
			id, e2 := uuid.Parse(parts[1])
			if e != nil || e2 != nil {
				w.WriteHeader(400)
				return
			}
			if err = pool.QueryRow(ctx, "SELECT content FROM project_attachment_blobs WHERE workspace_id=$1 AND project_id=$2 AND id=$3", ws, p, id).Scan(&result); err != nil {
				w.WriteHeader(404)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", "attachment; filename="+id.String())
		} else if path == "/catalog" {
			// One owner-scoped summary per project. Never expose repository or device credentials.
			err = pool.QueryRow(ctx, `SELECT coalesce(json_agg(t ORDER BY t.name,t.id),'[]') FROM (
  SELECT p.id,p.name,p.project_key,p.description,p.category,p.background,p.dimming,p.default_ticket_type,p.archived,
    (SELECT count(*) FROM ticket_work w WHERE w.workspace_id=p.workspace_id AND w.project_id=p.id AND w.state='in_progress') running,
    (SELECT count(*) FROM ticket_work w WHERE w.workspace_id=p.workspace_id AND w.project_id=p.id AND
     (w.state='blocked' OR (w.state NOT IN ('done','cancelled') AND w.due_date<=current_date))) attention,
    (SELECT count(DISTINCT s.actor_id) FROM executions e JOIN collaboration_sessions s
     ON (s.workspace_id,s.project_id,s.id)=(e.workspace_id,e.project_id,e.session_id)
     WHERE e.workspace_id=p.workspace_id AND e.project_id=p.id AND e.state='active') agents,
    greatest(p.created_at,
      (SELECT max(published_at) FROM document_revisions WHERE workspace_id=p.workspace_id AND project_id=p.id),
      (SELECT max(started_at) FROM executions WHERE workspace_id=p.workspace_id AND project_id=p.id),
      (SELECT max(created_at) FROM context_snapshots WHERE workspace_id=p.workspace_id AND project_id=p.id),
      (SELECT max(at) FROM owner_board_moves WHERE workspace_id=p.workspace_id AND project_id=p.id),
      (SELECT max(recorded_at) FROM run_events WHERE workspace_id=p.workspace_id AND project_id=p.id),
      (SELECT max(recorded_at) FROM remote_progress WHERE workspace_id=p.workspace_id AND project_id=p.id),
      (SELECT max(recorded_at) FROM execution_results WHERE workspace_id=p.workspace_id AND project_id=p.id)) updated
  FROM projects p WHERE p.workspace_id=$1)t`, ws).Scan(&result)
		} else if path == "" {
			w.Header().Set("Cache-Control", "private, no-store")
			err = pool.QueryRow(ctx, `SELECT coalesce(json_agg(t ORDER BY t.archived,t.name),'[]') FROM (SELECT id,project_key,name,description,category,background,dimming,archived,row_version,default_ticket_type,
 (SELECT json_build_object('review',i.review_draft,'pending',r.request_id)
 FROM project_space_setup i LEFT JOIN LATERAL (
 SELECT a.request_id,w.state FROM memory_actions a JOIN memory_writes w
 ON (w.workspace_id,w.project_id,w.actor,w.request_id)=(a.workspace_id,a.scope_id,a.actor,a.request_id)
 WHERE a.workspace_id=i.workspace_id AND a.scope_id=i.project_id AND a.actor=i.workspace_id
 AND a.result->>'Operation'='space_apply' AND a.result->>'Space'=i.space_id
 ORDER BY a.created_at DESC LIMIT 1
 ) r ON true WHERE i.workspace_id=p.workspace_id AND i.project_id=p.id
 AND (r.request_id IS NULL OR r.state='pending')) AS setup,
 (SELECT json_build_object('ID',i.wish_id,'Revision',i.revision,'Expected',i.seq,
 'Summary',i.payload->>'Summary','Contribution',i.payload->>'Contribution','Verification',i.payload->>'Verification')
 FROM wish_events i WHERE i.workspace_id=p.workspace_id AND i.owner_id=$2 AND i.project_id=p.id AND i.kind='prepare'
 AND NOT EXISTS(SELECT FROM wish_events e WHERE e.workspace_id=i.workspace_id AND e.owner_id=i.owner_id AND e.wish_id=i.wish_id AND e.project_id=i.project_id AND e.seq>i.seq AND e.kind IN ('share','revoke'))) AS wish,
 json_build_object('URL',e.canonical_url,'Branch',e.integration_branch,'Version',e.version,'Aliases',e.aliases,'Strategy',e.strategy) repository
 FROM projects p JOIN (`+effectiveSettings+`) e ON p.workspace_id=e.workspace_id AND p.id=e.project_id WHERE p.workspace_id=$1)t`, ws, owner).Scan(&result)
			if err == nil {
				result, err = addGuidance(result)
			}
		} else {
			projectPath, docPath, detail := strings.Cut(strings.TrimPrefix(path, "/"), "/")
			id, parse := uuid.Parse(projectPath)
			if parse != nil {
				w.WriteHeader(400)
				return
			}
			if !detail {
				err = pool.QueryRow(ctx, `SELECT coalesce(json_agg(t ORDER BY t.kind,t.title),'[]') FROM (SELECT id,title,kind,published,row_version,archived FROM documents WHERE workspace_id=$1 AND project_id=$2)t`, ws, id).Scan(&result)
			} else {
				doc, invalid := uuid.Parse(docPath)
				if invalid != nil {
					w.WriteHeader(400)
					return
				}
				err = pool.QueryRow(ctx, `SELECT coalesce(json_agg(t ORDER BY t.kind,t.title),'[]') FROM (SELECT d.id,d.title,d.kind,d.body,d.published,d.row_version,d.archived,
 (SELECT coalesce(json_agg(json_build_object('revision',v.revision,'body',v.body,'title',v.title,'note',v.change_note,'at',v.published_at,'sha256',v.body_sha256) ORDER BY v.revision DESC),'[]') FROM document_revisions v WHERE (v.workspace_id,v.project_id,v.document_id)=(d.workspace_id,d.project_id,d.id)) revisions
 FROM documents d WHERE d.workspace_id=$1 AND d.project_id=$2 AND d.id=$3)t`, ws, id, doc).Scan(&result)
			}
		}
		if err != nil {
			w.WriteHeader(503)
			return
		}
		_, _ = w.Write(result)
		return
	}
	var c panelCommand
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	dec.DisallowUnknownFields()
	if !single(r, "Content-Type", "application/json") || dec.Decode(&c) != nil || dec.Decode(new(any)) != io.EOF || c.Project == uuid.Nil || c.Version < 0 || c.invalidText() {
		w.WriteHeader(400)
		return
	}
	affected, err := s.panelMutation(ctx, pool, owner, c)
	if err == nil && c.Action == "project" && c.Version == 0 {
		s.registerKitProjects(ctx)
	}
	var pg *pgconn.PgError
	switch {
	case err == nil:
		w.WriteHeader(204)
	case len(affected) > 0:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(409)
		json.NewEncoder(w).Encode(map[string]any{"affected": affected})
	case errors.Is(err, pgx.ErrNoRows), errors.As(err, &pg) && pg.Code == "23505":
		w.WriteHeader(409)
	case errors.Is(err, db.ErrInvalidCommand):
		w.WriteHeader(400)
	default:
		w.WriteHeader(503)
	}
}

// Compare only documents actually adopted by the active execution.
const documentImpact = `
 SELECT e.ticket_id::text FROM executions e
 JOIN context_snapshots s ON (s.workspace_id,s.project_id,s.ticket_id,s.id)=(e.workspace_id,e.project_id,e.ticket_id,e.snapshot_id)
 CROSS JOIN LATERAL json_array_elements(json_build_array(s.canonical_json::json->'instruction')) a(doc)
 WHERE e.workspace_id=$1 AND e.project_id=$2 AND e.state='active'
 AND EXISTS(SELECT FROM (SELECT a.doc AS ref UNION ALL SELECT value FROM json_array_elements(s.canonical_json::json->'specs')) refs
 WHERE ref->>'id'=$3::uuid::text AND ($4 OR ($5 AND CASE WHEN ref->>'sha256' IS NOT NULL
 THEN ref->>'sha256' IS DISTINCT FROM encode(sha256(convert_to($6::text,'UTF8')),'hex')
 ELSE ref->>'body' IS DISTINCT FROM $6 END)))
 ORDER BY e.ticket_id`

const archiveSQL = `
WITH entries AS (
 SELECT 'spec' kind,id,title,archived,archived_at at,archived_by actor,row_version::text version
 FROM documents WHERE workspace_id=$1 AND project_id=$2 AND kind='spec'
 UNION ALL
 SELECT 'file',f.id,v.name,f.archived_at IS NOT NULL,f.archived_at,f.archived_by,f.current_version::text
 FROM project_files f JOIN file_versions v ON (f.workspace_id,f.project_id,f.id,f.current_version)=(v.workspace_id,v.project_id,v.file_id,v.id)
 WHERE f.workspace_id=$1 AND f.project_id=$2 AND f.deleted_at IS NULL
 UNION ALL
 (SELECT DISTINCT ON (s.ticket_id) 'task',s.ticket_id,'',true,cr.recorded_at,cr.actor_id,''
 FROM context_snapshots s JOIN command_receipts cr ON (cr.workspace_id,cr.project_id,cr.etag)=(s.workspace_id,s.project_id,s.id::text)
 WHERE s.workspace_id=$1 AND s.project_id=$2 AND s.canonical_json::json->'ticket'->>'board_archive'='true'
 AND cr.operation IN ('POST /app/board/edit/'||s.ticket_id::text,'POST /remote/v1/manage/task/'||s.ticket_id::text)
 ORDER BY s.ticket_id,cr.recorded_at DESC)
)
SELECT coalesce(json_agg(e),'[]') FROM entries e WHERE EXISTS(SELECT FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived)`

type businessStore interface {
	db.DBTX
	Begin(context.Context) (pgx.Tx, error)
}

func (s *ownerServer) panelMutation(ctx context.Context, pool businessStore, owner uuid.UUID, c panelCommand) ([]string, error) {
	ws := s.store.Workspace
	var affected []string
	var err error
	if c.Action == "link_pull" {
		err = s.linkPull(ctx, pool, owner, c)
	} else if c.Action == "recheck_pulls" {
		err = s.checkPulls(ctx, pool, c.Project, nil)
	} else if c.Action == "archive_file" {
		err = pool.QueryRow(ctx, `UPDATE project_files f SET archived_at=CASE WHEN $4 THEN now() END,archived_by=CASE WHEN $4 THEN $5::uuid END
 WHERE workspace_id=$1 AND project_id=$2 AND id=$3 AND deleted_at IS NULL AND (archived_at IS NULL)=$4 AND current_version::text=$6
 AND EXISTS(SELECT FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived) RETURNING id`, ws, c.Project, c.ID, c.Archived, owner, c.TargetRef).Scan(&c.ID)
	} else if c.Action == "charter" {
		err = s.adopt(ctx, owner, c)
	} else if c.Action == "fact" {
		err = s.recordFactIn(ctx, pool, owner, c)
	} else if c.Action == "sync" && c.ID != uuid.Nil {
		err = s.scanChangesIn(ctx, pool, c, s.github.ReadPull, s.github.Recent)
	} else if c.Action == "bind" || c.Action == "import" || c.Action == "annotate" {
		err = s.importChangeIn(ctx, pool, owner, c, s.github.ReadPull)
	} else {
		err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			q := db.New(tx)
			if c.Action == "record" {
				return writeRecord(ctx, tx, ws, owner, c)
			}
			if c.Action == "stop" {
				return db.StopAsIs(ctx, tx, ws, c.Project, c.ID, owner, c.Version, c.Note)
			}
			if c.Action == "review" {
				return reviewResult(ctx, tx, ws, owner, c)
			}
			if c.Action == "retro" {
				return db.AppendRetro(ctx, tx, ws, c.Project, owner, db.RetroRevision{ID: c.ID, Ticket: c.TicketID, Version: c.Version, Title: c.Title, Body: c.Body, Kind: c.RetroKind})
			}
			if c.Action == "project" {
				if utf8.RuneCountInString(c.Category) > 80 || strings.ContainsAny(c.Category, "\x00\r\n") || c.Dimming < 0 || c.Dimming > 90 || len(c.Background) > 1<<20 {
					return db.ErrInvalidCommand
				}
				switch c.Background {
				case "", "mist", "dusk", "forest":
				default:
					prefix, raw, ok := strings.Cut(c.Background, ",")
					data, e := base64.StdEncoding.Strict().DecodeString(raw)
					if !ok || e != nil || strings.ContainsAny(raw, "\r\n") || (prefix != "data:image/jpeg;base64" && prefix != "data:image/png;base64") || prefix != "data:"+http.DetectContentType(data)+";base64" {
						return db.ErrInvalidCommand
					}
				}
				if strings.TrimSpace(c.Name) == "" || !regexp.MustCompile("^[A-Z][A-Z0-9]{1,15}$").MatchString(c.Key) || (c.Kind != "general" && c.Kind != "code") {
					return db.ErrInvalidCommand
				}
				if c.Version == 0 {
					inserted, err := tx.Exec(ctx, `INSERT INTO projects(workspace_id,id,project_key,name,description,default_ticket_type,category,background,dimming) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT(id) DO NOTHING`, ws, c.Project, c.Key, c.Name, c.Description, c.Kind, c.Category, c.Background, c.Dimming)
					if err != nil {
						return err
					}
					if err := tx.QueryRow(ctx, "SELECT id FROM projects WHERE workspace_id=$1 AND id=$2 AND project_key=$3 AND name=$4 AND description=$5 AND default_ticket_type=$6 AND category=$7 AND background=$8 AND dimming=$9 AND NOT archived", ws, c.Project, c.Key, c.Name, c.Description, c.Kind, c.Category, c.Background, c.Dimming).Scan(&c.Project); err != nil {
						return err
					}
					if inserted.RowsAffected() == 0 {
						var target string
						var review bool
						if err := tx.QueryRow(ctx, `SELECT coalesce(space_id,''),coalesce(review_draft,false)
 FROM (VALUES(1)) t LEFT JOIN project_space_setup ON workspace_id=$1 AND project_id=$2`, ws, c.Project).Scan(&target, &review); err != nil {
							return err
						}
						if target != c.SetupSpace || review != (c.SetupSpace != "" && c.ReviewDraft) {
							return pgx.ErrNoRows
						}
					} else if c.SetupSpace != "" {
						if !regexp.MustCompile("^[a-z0-9]+(-[a-z0-9]+)*$").MatchString(c.SetupSpace) {
							return db.ErrInvalidCommand
						}
						if _, err := tx.Exec(ctx, `INSERT INTO project_space_setup(workspace_id,project_id,space_id,review_draft) VALUES($1,$2,$3,$4)`, ws, c.Project, c.SetupSpace, c.ReviewDraft); err != nil {
							return err
						}
					}
					if err := saveWishSetup(ctx, tx, ws, owner, c, inserted.RowsAffected() == 0); err != nil {
						return err
					}
					if inserted.RowsAffected() == 0 && c.Repository != nil {
						if err := tx.QueryRow(ctx, `SELECT project_id FROM effective_repositories WHERE workspace_id=$1 AND project_id=$2 AND canonical_url=$3 AND integration_branch=$4`, ws, c.Project, c.Repository.URL, c.Repository.Branch).Scan(&c.Project); err != nil {
							return err
						}
						return nil
					}
					return saveSetting(ctx, tx, ws, owner, c)
				}
				if c.Archived && c.Project == s.app.project {
					return pgx.ErrNoRows
				}
				if err := tx.QueryRow(ctx, `UPDATE projects SET project_key=$11,name=$4,description=$5,default_ticket_type=$6,archived=$7,category=$8,background=$9,dimming=$10,row_version=row_version+1 WHERE workspace_id=$1 AND id=$2 AND row_version=$3 AND ((NOT $7 AND default_ticket_type=$6) OR NOT EXISTS(SELECT FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND (state='in_progress' OR session_id IS NOT NULL AND state NOT IN ('done','cancelled')))) RETURNING id`, ws, c.Project, c.Version, c.Name, c.Description, c.Kind, c.Archived, c.Category, c.Background, c.Dimming, c.Key).Scan(&c.Project); err != nil {
					return err
				}
				return saveSetting(ctx, tx, ws, owner, c)
			}
			if c.ID == uuid.Nil || c.Action != "document" || (c.Kind != "instruction" && c.Kind != "spec") || (c.Kind == "instruction" && c.Title != "") || (c.Kind == "spec" && strings.TrimSpace(c.Title) == "") {
				return db.ErrInvalidCommand
			}
			if err := db.New(tx).LockTicketProject(ctx, ws, c.Project, true); err != nil {
				return err
			}
			if c.Archived || c.Note != "" || c.Version > 0 {
				var err error
				affected, err = db.QueryRows(ctx, tx, pgx.RowTo[string], documentImpact, ws, c.Project, c.ID, c.Archived, c.Note != "", c.Body)
				if err != nil {
					return err
				}
				if len(affected) > 0 {
					return pgx.ErrNoRows
				}
			}
			if c.Version == 0 {
				_, err := tx.Exec(ctx, "INSERT INTO documents(workspace_id,project_id,id,kind,title,body) VALUES($1,$2,$3,$4,$5,$6)", ws, c.Project, c.ID, c.Kind, c.Title, c.Body)
				if err != nil {
					return err
				}
				c.Version = 1
			} else {
				err := tx.QueryRow(ctx, `UPDATE documents SET title=$5,body=$6,archived=$7,archived_at=CASE WHEN $7 THEN coalesce(archived_at,now()) END,archived_by=CASE WHEN $7 THEN coalesce(archived_by,$9) END,row_version=row_version+1 WHERE workspace_id=$1 AND project_id=$2 AND id=$3 AND row_version=$4 AND kind=$8 AND (NOT $7 OR kind='spec') RETURNING row_version`, ws, c.Project, c.ID, c.Version, c.Title, c.Body, c.Archived, c.Kind, owner).Scan(&c.Version)
				if err != nil {
					return err
				}
			}
			if c.Note != "" {
				if strings.TrimSpace(c.Note) == "" || strings.TrimSpace(c.Body) == "" {
					return db.ErrInvalidCommand
				}
				_, err := q.Publish(ctx, db.PublishParams{WorkspaceID: ws, ProjectID: c.Project, ID: c.ID, RowVersion: c.Version, ActorID: owner, ChangeNote: c.Note})
				return err
			}
			return nil
		})
	}

	return affected, err
}
