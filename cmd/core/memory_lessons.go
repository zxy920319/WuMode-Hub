package main

import (
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/memorydir"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
	"go.yaml.in/yaml/v3"
	"slices"
	"strings"
	"time"
)

type lessonVersion struct {
	ReviewID                                             string `json:",omitempty"`
	SourceRevision                                       int64  `json:",omitempty"`
	ID                                                   uuid.UUID
	Revision                                             int64
	Title, Body, Context, Scope, Space, Evidence, Commit string
}
type lessonRef struct {
	ID                      uuid.UUID
	Revision                int64
	Path, Commit, Operation string
}

func (m *workSession) lessons(in memoryCommand) (any, error) {
	ctx, tx, w, p := m.ctx, m.tx, m.ws, m.scope
	manual := m.business && (in.Decision == "explicit" || in.Action == "feedback" || in.Action == "review" || in.Action == "import")
	if !m.owner && !manual && !readMemoryAction(in.Action) && m.settings.Mode == "off" {
		return nil, deniedMemory
	}
	if in.Action == "reviews" {
		// Missing reviews are derived at read time. Never write anything during
		// completion or infer that an empty review happened from the absence of one.
		return m.jsonRows(`SELECT r.execution_id AS "Event",r.recorded_at AS "Time",coalesce(e.outcome,'not_triggered') AS "Outcome"
 FROM execution_results r JOIN memory_settings s ON s.workspace_id=r.workspace_id AND s.scope_id=r.project_id
 LEFT JOIN LATERAL (SELECT outcome FROM memory_events WHERE workspace_id=r.workspace_id AND project_id=r.project_id AND kind='review' AND event_ref=r.execution_id::text ORDER BY created_at DESC LIMIT 1) e ON true
 WHERE r.workspace_id=$1 AND r.project_id=$2 AND s.mode<>'off' AND r.recorded_at>=s.enabled_at ORDER BY r.recorded_at DESC,r.execution_id LIMIT 25 OFFSET $3`, w, p, in.Offset)
	}
	if in.Action == "review" {
		if !slices.Contains([]string{"skipped", "failed", "empty", "pending", "saved", "not_triggered"}, in.Outcome) || in.ID != uuid.Nil {
			return nil, badMemory
		}
		in.Decision = "review"
		return m.event(in)
	}
	if in.Action == "events" {
		return m.jsonRows(`SELECT actor AS "Actor",session_id AS "Session",lesson AS "ID",revision AS "Revision",commit_sha AS "Commit",kind AS "Kind",event_ref AS "Event",evidence AS "Evidence",outcome AS "Outcome",note AS "Note",created_at AS "Time" FROM memory_events WHERE workspace_id=$1 AND project_id=$2 AND ($3::uuid=$4 OR lesson=$3) ORDER BY created_at DESC,id LIMIT 25 OFFSET $5`, w, p, in.ID, uuid.Nil, in.Offset)
	}
	if m.memoryDir == "" && (m.memorySource == nil || m.localMemory == nil) {
		return nil, db.ErrMemoryUnavailable
	}
	idx := m.libraryIndex()
	if err := m.memoryReadiness(ctx, idx); err != nil {
		return nil, err
	}
	v, err := idx.View(ctx, db.MemoryIdentity{Project: p, Device: m.device}, in.Shared)
	if err != nil {
		return nil, err
	}
	if in.Action == "preview" || in.Action == "import" {
		return m.importLessons(in, v.Commit, v.Project.Slug)
	}
	if in.ID != uuid.Nil && m.review == nil && (in.Action == "save" || in.Action == "archive" || in.Action == "delete") {
		var managed bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM memory_actions WHERE workspace_id=$1 AND result->>'ID'=$2 AND result ? 'ReviewID')`, w, in.ID.String()).Scan(&managed)
		if err != nil {
			return nil, err
		}
		if managed {
			return nil, deniedMemory
		}
	}
	id := "knowledge:" + in.ID.String()
	d, visible := v.Documents[id]
	switch in.Action {
	case "lessons", "history", "changes", "diff", "export":
		paths := []string{}
		for key, doc := range v.Documents {
			if strings.Contains(doc.Path, "/lessons/") && (in.ID == uuid.Nil || key == id) {
				paths = append(paths, doc.Path)
			}
		}
		history := in.Action == "history" || in.Action == "diff" || in.Action == "changes"
		if history && !visible && in.ID != uuid.Nil {
			// A retired document has no current index entry. Only its origin
			// project may recover history, under today's registry membership.
			var path string
			e := tx.QueryRow(ctx, `SELECT path FROM (
				SELECT w.path,a.result->>'Operation' AS op
				FROM memory_writes w JOIN memory_actions a ON a.workspace_id=w.workspace_id
				  AND a.scope_id=w.project_id AND a.actor=w.actor AND a.request_id=w.request_id
				WHERE w.workspace_id=$1 AND w.project_id=$2 AND w.lesson=$3 AND w.state='indexed'
				ORDER BY w.revision DESC LIMIT 1
			) latest WHERE op IN ('delete','archive')`, w, p, in.ID).Scan(&path)
			if e != nil {
				return nil, e
			}
			suffix := "/lessons/" + in.ID.String() + ".md"
			ok := path == "data/projects/"+v.Project.Slug+suffix
			if in.Shared {
				ok = ok || path == "data/global"+suffix
				for _, space := range v.Project.Spaces {
					ok = ok || path == "data/spaces/"+space+suffix
				}
			}
			if !ok {
				return nil, pgx.ErrNoRows
			}
			d.Path = path
			paths = append(paths, path)
		}
		if history && in.ID == uuid.Nil {
			return nil, pgx.ErrNoRows
		}
		refs, e := db.QueryRows(ctx, tx, pgx.RowToStructByPos[lessonRef], `WITH versions AS (SELECT *,row_number() OVER(PARTITION BY lesson ORDER BY revision DESC) n FROM memory_writes WHERE workspace_id=$1 AND path=ANY($2) AND state='indexed')
   SELECT lesson,revision,path,commit_sha,coalesce((SELECT a.result->>'Operation' FROM memory_actions a WHERE a.workspace_id=v.workspace_id AND a.scope_id=v.project_id AND a.actor=v.actor AND a.request_id=v.request_id),'') FROM versions v WHERE ($3 OR n=1) AND NOT EXISTS (
   SELECT FROM memory_actions retired WHERE retired.workspace_id=v.workspace_id AND retired.scope_id=v.project_id
   AND retired.result->>'Operation'='withdraw_review' AND retired.result->>'ID'=v.lesson::text
   AND (retired.result->>'Revision')::bigint>=v.revision
   ) AND ($4='' OR EXISTS(SELECT FROM memory_documents WHERE workspace_id=$1 AND snapshot_id=$5 AND path=v.path AND (strpos(lower(markdown),lower($4))>0 OR document_id IN (SELECT doc_id FROM memory_corrected_ids($1,$5,$7,$4))))) ORDER BY created_at DESC,lesson LIMIT 26 OFFSET $6`, w, paths, history, in.Query, v.Snapshot, in.Offset, (memoryRequest{}).allowed(v))
		if e != nil {
			return nil, e
		}
		items := []lessonVersion{}
		for _, ref := range refs[:min(25, len(refs))] {
			if history && (ref.Operation == "delete" || ref.Operation == "archive") {
				items = append(items, lessonVersion{ID: ref.ID, Revision: ref.Revision, Title: ref.Operation, Scope: "retired", Commit: ref.Commit})
				continue
			}
			var raw string
			if history && m.memoryDir != "" {
				if e := tx.QueryRow(ctx, "SELECT lesson_record FROM memory_writes WHERE workspace_id=$1 AND lesson=$2 AND revision=$3 AND path=$4 AND state='indexed' AND lesson_record IS NOT NULL", w, ref.ID, ref.Revision, ref.Path).Scan(&raw); e != nil {
					return nil, e
				}
			} else if history {
				tree, e := m.localMemory.Tree(ctx, ref.Commit)
				if e != nil {
					return nil, e
				}
				data, e := tree.Read(ctx, ref.Path, 128<<10)
				if e != nil {
					return nil, e
				}
				raw = string(data)
			} else {
				doc, e := db.New(tx).MemoryDocument(ctx, v, "knowledge:"+ref.ID.String())
				if e != nil {
					return nil, e
				}
				raw = doc.Markdown
			}
			header, body, ok := strings.Cut(strings.TrimPrefix(raw, "---\n"), "\n---\n")
			var meta struct {
				Title, Scope, Context, Evidence string
				ReviewID                        string `yaml:"review_id"`
				SourceRevision                  int64  `yaml:"source_revision"`
				Space                           string `yaml:"space_id"`
			}
			if !ok || yaml.Unmarshal([]byte(header), &meta) != nil {
				return nil, db.ErrMemoryUnavailable
			}
			items = append(items, lessonVersion{meta.ReviewID, meta.SourceRevision, ref.ID, ref.Revision, meta.Title, strings.TrimSuffix(strings.TrimPrefix(body, "# "+meta.Title+"\n\n"), "\n"), meta.Context, meta.Scope, meta.Space, meta.Evidence, ref.Commit})
		}
		if in.Action == "export" {
			if in.ID == uuid.Nil || len(items) != 1 {
				return nil, badMemory
			}
			return map[string]any{"format": "wumode-lessons-v1", "entries": items}, nil
		}
		result := map[string]any{"Items": items, "More": len(refs) > 25}
		// Project audit details stay out of shared projections and portable exports.
		if history && len(items) > 0 && d.Path == "data/projects/"+v.Project.Slug+"/lessons/"+in.ID.String()+".md" {
			commits := make([]string, 0, len(items))
			for _, item := range items {
				commits = append(commits, item.Commit)
			}
			trace, err := m.jsonRows(`SELECT w.revision AS "Revision",w.commit_sha AS "Commit",w.request_id AS "RequestID",e.note AS "Note",e.evidence AS "Evidence"
            FROM memory_writes w JOIN memory_events e ON e.workspace_id=w.workspace_id AND e.project_id=w.project_id AND e.lesson=w.lesson AND e.commit_sha=w.commit_sha AND e.revision=w.revision AND e.kind='source'
            WHERE w.workspace_id=$1 AND w.project_id=$2 AND w.lesson=$3 AND w.commit_sha=ANY($4) AND w.state='indexed'
            ORDER BY w.revision DESC`, w, p, in.ID, commits)
			if err != nil {
				return nil, err
			}
			result["Trace"] = trace
		}
		return result, nil
	case "feedback":
		if !visible {
			return nil, pgx.ErrNoRows
		}
		if !slices.Contains([]string{"cite", "adopt", "support", "feedback"}, in.Decision) {
			return nil, badMemory
		}
		if in.Decision == "feedback" {
			if !slices.Contains([]string{"effective", "partial", "ineffective", "not_applicable", "regression", "unknown"}, in.Outcome) {
				return nil, badMemory
			}
		} else if in.Outcome != "" {
			return nil, badMemory
		}
		if (in.Decision == "support" || in.Decision == "feedback") && strings.TrimSpace(in.Evidence) == "" {
			return nil, badMemory
		}
		var sha string
		err = tx.QueryRow(ctx, "SELECT commit_sha FROM memory_writes WHERE workspace_id=$1 AND lesson=$2 AND revision=$3 AND path=$4 AND state='indexed'", w, in.ID, in.Revision, d.Path).Scan(&sha)
		if err != nil {
			return nil, err
		}
		if in.Commit != sha {
			return nil, conflictMemory
		}
		return m.event(in)
	case "archive", "delete":
		if !m.owner && (!m.business || in.Decision != "explicit") {
			return nil, deniedMemory
		}
		if in.ID == uuid.Nil || in.Revision < 1 {
			return nil, badMemory
		}
	case "save":
	default:
		return nil, badMemory
	}
	if !m.owner && !manual && (m.settings.Mode != "auto" || in.Revision != 0) {
		return nil, deniedMemory
	}
	retire := in.Action == "archive" || in.Action == "delete"
	if !retire && (!validEntry(in.personalRequest) || in.Category != "lesson" || in.Disabled || strings.TrimSpace(in.Evidence) == "" || strings.TrimSpace(in.Title) != in.Title) {
		return nil, badMemory
	}
	if m.memoryDir != "" {
		if in.Version != v.Commit {
			return nil, conflictMemory
		}
	} else {
		var writable bool
		err = tx.QueryRow(ctx, `SELECT writable AND head=$2 AND NOT EXISTS(SELECT FROM memory_writes WHERE workspace_id=$1 AND state='pending') FROM memory_local_refs WHERE workspace_id=$1`, w, v.Commit).Scan(&writable)
		if err != nil {
			return nil, err
		}
		if !writable {
			return nil, conflictMemory
		}
	}
	if in.Scope == "" {
		in.Scope = "project"
	}
	meta := map[string]any{"schema_version": "1.0", "id": id, "type": "knowledge", "title": in.Title, "category": "lesson", "context": in.Context, "scope": in.Scope, "updated_at": time.Now().UTC().Format(time.RFC3339), "revision": in.Revision + 1, "source": map[string]string{"system": "hub", "ref": id}}
	if m.review != nil {
		meta["review_id"] = m.review.ReviewID
		meta["source_revision"] = m.review.SourceRevision
		meta["source"] = map[string]string{"system": "hub", "ref": in.Evidence}
	}
	var folder string
	if in.Scope != "project" && (!m.owner || !in.Confirm) {
		return nil, deniedMemory
	}
	switch in.Scope {
	case "project":
		folder = "projects/" + v.Project.Slug
		meta["project_id"] = p.String()
		meta["evidence"] = in.Evidence
	case "global":
		folder = "global"
	case "space":
		if !slices.Contains(v.Project.Spaces, in.Space) {
			return nil, deniedMemory
		}
		folder = "spaces/" + in.Space
		meta["space_id"] = in.Space
	default:
		return nil, badMemory
	}
	path := "data/" + folder + "/lessons/" + in.ID.String() + ".md"
	var rev int64
	var oldPath, fp string
	err = tx.QueryRow(ctx, "SELECT revision,path,fingerprint FROM memory_writes WHERE workspace_id=$1 AND lesson=$2 ORDER BY revision DESC LIMIT 1", w, in.ID).Scan(&rev, &oldPath, &fp)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if rev != in.Revision || rev > 0 && (oldPath != path || m.review == nil && (!visible || d.Path != path)) || rev == 0 && visible {
		return nil, conflictMemory
	}
	if retire {
		var commit string
		var e error
		if m.memoryDir != "" {
			commit, e = m.stageFiles(v.Commit, map[string][]byte{path: nil})
		} else {
			commit, e = m.localMemory.Retire(ctx, v.Commit, path, in.RequestID, in.Action == "archive")
		}
		if e != nil {
			return nil, e
		}
		return m.recordLesson(in, path, commit, v.Commit, digest([]string{in.Action, commit}))
	}
	fingerprint := digest([]string{folder, strings.TrimSpace(in.Body), in.Context})
	var same uuid.UUID
	err = tx.QueryRow(ctx, `SELECT lesson FROM (SELECT DISTINCT ON(lesson) lesson,fingerprint FROM memory_writes WHERE workspace_id=$1 ORDER BY lesson,revision DESC) latest WHERE fingerprint=$2 LIMIT 1`, w, fingerprint).Scan(&same)
	if err == nil && (same != in.ID || fp == fingerprint && d.Title == in.Title) {
		return map[string]any{"ID": same, "Status": "duplicate"}, nil
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	var tree knowledge.Manifest
	if m.memoryDir != "" {
		tree, err = memorydir.Scan(ctx, m.memoryDir)
	} else {
		tree, err = m.localMemory.Tree(ctx, v.Commit)
	}
	if err != nil {
		return nil, err
	}
	if _, exists := tree.BlobID(path); exists != (rev > 0 && !m.restoreReview) {
		return nil, conflictMemory
	}
	header, err := yaml.Marshal(meta)
	if err != nil {
		return nil, err
	}
	raw := "---\n" + string(header) + "---\n# " + in.Title + "\n\n" + strings.ReplaceAll(in.Body, "\r\n", "\n") + "\n"
	var commit string
	if m.memoryDir != "" {
		commit, err = m.stageFiles(v.Commit, map[string][]byte{path: []byte(raw)})
	} else {
		commit, err = m.localMemory.Prepare(ctx, v.Commit, path, []byte(raw), in.RequestID)
	}
	if err != nil {
		return nil, err
	}
	result, err := m.recordLesson(in, path, commit, v.Commit, fingerprint)
	if err == nil && m.memoryDir != "" {
		_, err = tx.Exec(ctx, "UPDATE memory_writes SET lesson_record=$3 WHERE workspace_id=$1 AND lesson=$2 AND revision=$4", w, in.ID, raw, in.Revision+1)
	}
	return result, err
}

func (m *workSession) recordLesson(in memoryCommand, path, commit, parent, fingerprint string) (any, error) {
	ctx, tx, w, p := m.ctx, m.tx, m.ws, m.scope
	if err := m.validateCommit(commit); err != nil {
		return nil, err
	}
	_, err := tx.Exec(ctx, `INSERT INTO memory_writes(workspace_id,project_id,request_id,actor,lesson,revision,parent,commit_sha,path,state,fingerprint) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'pending',$10)`, w, p, in.RequestID, m.actor, in.ID, in.Revision+1, parent, commit, path, fingerprint)
	if err != nil {
		return nil, err
	}
	in.Decision = "source"
	in.Revision++
	in.Commit = commit
	in.Event = in.RequestID.String()
	if _, err = m.event(in); err != nil {
		return nil, err
	}
	return map[string]any{"ID": in.ID, "Revision": in.Revision, "Operation": in.Action, "Commit": commit, "Status": "saved_pending_index"}, nil
}
func (m *workSession) event(in memoryCommand) (any, error) {
	if strings.TrimSpace(in.Event) == "" {
		return nil, badMemory
	}
	if in.Decision == "support" {
		var known bool
		if err := m.tx.QueryRow(m.ctx, `SELECT EXISTS(SELECT FROM memory_events WHERE workspace_id=$1 AND project_id=$2 AND lesson=$3 AND evidence=$4 AND kind IN ('source','support'))`, m.ws, m.scope, in.ID, strings.TrimSpace(in.Evidence)).Scan(&known); err != nil {
			return nil, err
		}
		if known {
			return map[string]any{"Status": "duplicate"}, nil
		}
	}
	tag, err := m.tx.Exec(m.ctx, `INSERT INTO memory_events(workspace_id,project_id,id,actor,session_id,lesson,revision,commit_sha,kind,event_ref,evidence,outcome,note) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) ON CONFLICT DO NOTHING`, m.ws, m.scope, uuid.New(), m.actor, m.session, in.ID, in.Revision, in.Commit, in.Decision, in.Event, strings.TrimSpace(in.Evidence), in.Outcome, in.Note)
	status := "recorded"
	if tag.RowsAffected() == 0 {
		status = "duplicate"
	}
	return map[string]any{"Status": status}, err
}
