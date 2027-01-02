package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/memorydir"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"net/http"
	"strings"
)

type memoryCommand struct {
	Files   []portableFile            `json:",omitempty"`
	Choices map[string]portableChoice `json:",omitempty"`
	Paths   []string                  `json:",omitempty"`

	CitedSnapshot uuid.UUID        `json:",omitzero"`
	Path          string           `json:",omitempty"`
	Destination   string           `json:",omitempty"`
	Version       string           `json:",omitempty"`
	Notebook      *notebookRequest `json:",omitempty"`
	personalRequest
	Project, Proposal, Receipt                                           uuid.UUID
	Mode, Event, Evidence, Outcome, Note, Commit, Scope, Space, Decision string
	Preferences, Confirm, Shared                                         bool
	Entries                                                              []db.PersonalMemory
	Preview, Filename, Data                                              string
	Selected                                                             []int
}
type workCaller struct {
	grant                           uuid.UUID
	owner                           bool
	actor, session, project, device uuid.UUID
	readOnly, mayWrite              bool
	recheck                         func(*db.Queries) error
}
type workSettings struct {
	Mode        string
	Preferences bool
	Revision    int64
}
type workSession struct {
	intent   *directoryIntent
	business bool
	*ownerServer
	workCaller
	ctx           context.Context
	tx            pgx.Tx
	ws, scope     uuid.UUID
	settings      workSettings
	erased        map[uuid.UUID]bool
	review        *reviewSource
	restoreReview bool
}

var (
	badMemory      = errors.New("invalid memory operation")
	deniedMemory   = errors.New("memory permission denied")
	conflictMemory = db.ErrPersonalConflict
)

func digest(v any) string { b, _ := json.Marshal(v); return fmt.Sprintf("%x", sha256.Sum256(b)) }
func decodeWork(data []byte, in *memoryCommand) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return json.Valid(data) && d.Decode(in) == nil
}
func (s *ownerServer) memoryWork(w http.ResponseWriter, r *http.Request, in memoryCommand, c workCaller, out *remote.Response) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	result, err := s.runMemory(r.Context(), in, c)
	if err != nil {
		if errors.Is(err, errMemoryLag) {
			memoryUnavailable(w, err)
			return
		}
		status := 503
		switch {
		case errors.Is(err, badMemory):
			status = 400
		case errors.Is(err, deniedMemory):
			status = 403
		case errors.Is(err, pgx.ErrNoRows):
			status = 404
		case errors.Is(err, conflictMemory):
			status = 409
		}
		w.WriteHeader(status)
		if status == 409 && s.memoryDir != "" && in.Project != uuid.Nil {
			if tree, e := memorydir.Scan(r.Context(), s.memoryDir); e == nil {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": "conflict", "current_version": tree.Commit()})
			}
		}
		return
	}
	if out != nil {
		out.Context = result
		_ = json.NewEncoder(w).Encode(out)
		return
	}
	_, _ = w.Write(result)
}
func readMemoryAction(action string) bool {
	switch action {
	case "file_list", "file_read", "file_export", "file_preview", "personal_markdown", "space_list", "space_preview":
		return true
	case "notebook_list", "references", "note_titles", "open_note", "reviews", "capabilities", "list", "history", "preferences", "pending", "receipt", "events", "lessons", "activity", "preview", "organize", "export", "changes", "diff":
		return true
	}
	return false
}
func (s *ownerServer) runMemory(ctx context.Context, in memoryCommand, c workCaller) (json.RawMessage, error) {
	ws := s.store.Workspace
	if c.actor == uuid.Nil || in.Offset < 0 || in.Offset > 10000000 || in.Offset%25 != 0 || len(in.Event) > 512 || len(in.Evidence) > 1024 || len(in.Note) > 4096 || len(in.Query) > 1024 {
		return nil, badMemory
	}
	if c.readOnly && !readMemoryAction(in.Action) {
		return nil, deniedMemory
	}
	personal := in.Project == uuid.Nil
	scope := in.Project
	if !personal && scope != c.project {
		return nil, deniedMemory
	}
	if (in.Action == "note_titles" || in.Action == "open_note") && (!personal || !c.owner) {
		return nil, deniedMemory
	}
	if personal {
		scope = ws
	}
	if !personal && scope == ws {
		return nil, badMemory
	}
	var result json.RawMessage
	var publish, directory, rescan bool
	key := in.RequestID
	if in.Action == "receipt" {
		key = in.Receipt
	}
	err := pgx.BeginFunc(ctx, s.store.Pool, func(tx pgx.Tx) error {
		m := workSession{ownerServer: s, workCaller: c, tx: tx, ctx: ctx, ws: ws, scope: scope}
		// A workspace lock covers all projects sharing a Git ref. No network or
		// model calls run under it. A committed intent survives a stopped worker.
		var locked bool
		if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended($1,451))", ws.String()).Scan(&locked); err != nil {
			return err
		}
		if !locked {
			return conflictMemory
		}
		if c.owner && c.session != uuid.Nil {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT true FROM owner_sessions WHERE workspace_id=$1 AND id=$2 AND revoked_at IS NULL AND expires_at>now() FOR SHARE`, ws, c.session).Scan(&ok); err != nil {
				return deniedMemory
			}
			if !personal {
				if err := tx.QueryRow(ctx, `SELECT true FROM owner_memory_reads WHERE workspace_id=$1 AND session_id=$2 AND project_id=$3 FOR SHARE`, ws, c.session, scope).Scan(&ok); err != nil {
					return deniedMemory
				}
			}
		}
		if c.recheck != nil {
			q := db.New(tx)
			if err := c.recheck(q); err != nil {
				return deniedMemory
			}
			if c.grant != uuid.Nil {
				enabled, err := q.HasBusinessAccess(ctx, ws, c.device, c.actor, c.grant)
				if err != nil {
					return err
				}
				m.business = enabled
			}
		}
		// Confirmations, erasure and automatic collection settings are never
		// delegated by the business switch. Check before any receipt replay.
		if !c.owner && (in.Confirm || in.Action == "decide" || in.Action == "forget" || in.Action == "settings") {
			return deniedMemory
		}
		if !personal {
			var ok bool
			if err := tx.QueryRow(ctx, "SELECT true FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived FOR SHARE", ws, scope).Scan(&ok); err != nil {
				return err
			}
		}
		m.settings.Mode = "off"
		e := tx.QueryRow(ctx, "SELECT mode,preferences,revision FROM memory_settings WHERE workspace_id=$1 AND scope_id=$2", ws, scope).Scan(&m.settings.Mode, &m.settings.Preferences, &m.settings.Revision)
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if notebookAction(in.Action) {
			if err := m.notebookAccess(in, personal); err != nil {
				return err
			}
		} else if in.Notebook != nil {
			return badMemory
		}
		if personal {
			direct := in.Action == "save" && m.settings.Mode == "auto" && in.Decision == "explicit" && in.Category == "preference" && in.Revision == 0 && !in.Disabled
			// Explicit maintenance is independent of automatic capture. A legacy
			// grant retains only the original preference and proposal paths.
			manual := m.business && (notebookAction(in.Action) || readMemoryAction(in.Action) || in.Action == "save" && in.Decision == "explicit")
			if !c.owner && !manual && !direct && in.Action != "preferences" && in.Action != "propose" && in.Action != "capabilities" {
				return deniedMemory
			}
			if err := m.replayErasure(); err != nil {
				return err
			}
		}
		// Check membership authority even for a replay of a committed request.
		if spaceAction(in.Action) && (personal || !c.owner && (!m.business || !c.mayWrite)) {
			return deniedMemory
		}
		if in.Action == "architecture_update" {
			if err := m.architectureAccess(in); err != nil {
				return err
			}
		}
		write := !readMemoryAction(in.Action)
		if fileAction(in.Action) {
			if personal || s.memoryDir == "" || !c.owner && (!m.business || write && !c.mayWrite) || write && in.Decision != "explicit" {
				return deniedMemory
			}
		}
		if !personal && s.memoryDir != "" && write && !c.owner && !c.mayWrite {
			return deniedMemory
		}
		if write && in.RequestID == uuid.Nil {
			return badMemory
		}
		if write || in.Action == "receipt" {
			var hash string
			err := tx.QueryRow(ctx, "SELECT digest,result,file_intent IS NOT NULL FROM memory_actions WHERE workspace_id=$1 AND scope_id=$2 AND actor=$3 AND request_id=$4", ws, scope, c.actor, key).Scan(&hash, &result, &directory)
			if err == nil {
				rescan = in.Action == "file_rescan" && bytes.Contains(result, []byte(`"requested"`))
				if write && hash != digest(in) {
					return conflictMemory
				}
				publish = !personal && bytes.Contains(result, []byte(`"Commit"`))
				return nil
			}
			if !write || !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		if !personal && s.memoryDir != "" && write && in.Action != "file_rescan" {
			var pending bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM memory_actions WHERE workspace_id=$1 AND file_intent IS NOT NULL)", ws).Scan(&pending); err != nil {
				return err
			}
			if pending {
				return conflictMemory
			}
		}
		rescan = in.Action == "file_rescan"
		value, err := m.apply(in, personal)
		if err != nil {
			return err
		}
		if m.intent != nil {
			directory = true
			receipt, ok := value.(map[string]any)
			if !ok {
				return badMemory
			}
			receipt["Status"] = "pending_files"
			receipt["Version"] = m.intent.Target
			receipt["RequestID"] = in.RequestID
		}
		result, err = json.Marshal(value)
		if err != nil {
			return err
		}
		if !write {
			return nil
		}
		publish = !personal && bytes.Contains(result, []byte(`"Commit"`))
		// Results containing private bodies are removed with their owning ID.
		err = tx.QueryRow(ctx, `INSERT INTO memory_actions(workspace_id,scope_id,actor,request_id,digest,item,result) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING result`, ws, scope, c.actor, in.RequestID, digest(in), in.ID, result).Scan(&result)
		if err == nil && m.intent != nil {
			_, err = tx.Exec(ctx, "UPDATE memory_actions SET file_intent=$5 WHERE workspace_id=$1 AND scope_id=$2 AND actor=$3 AND request_id=$4", ws, scope, c.actor, key, m.intent)
		}
		return err
	})
	if err == nil && s.memoryDir != "" && !personal {
		if fileAction(in.Action) && readMemoryAction(in.Action) {
			var read struct{ Version string }
			if json.Unmarshal(result, &read) != nil {
				return nil, badMemory
			}
			current, e := memorydir.Scan(ctx, s.memoryDir)
			if e != nil || current.Commit() != read.Version {
				return nil, conflictMemory
			}
		}
		if directory && in.Action != "receipt" {
			_ = s.reconcileDirectory(ctx, false)
			result, err = s.fileReceipt(ctx, c, key)
		} else if rescan {
			err = s.reconcileDirectory(ctx, true)
			if err == nil {
				err = s.store.Pool.QueryRow(ctx, `UPDATE memory_actions SET result=result||'{"Status":"searchable"}'::jsonb WHERE workspace_id=$1 AND scope_id=$2 AND actor=$3 AND request_id=$4 RETURNING result`, ws, scope, c.actor, key).Scan(&result)
			}
		}
		publish = false
		if err == nil && c.owner && c.session != uuid.Nil {
			var allowed bool
			e := s.store.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM owner_memory_reads a JOIN owner_sessions o ON o.workspace_id=a.workspace_id AND o.id=a.session_id JOIN projects p ON p.workspace_id=a.workspace_id AND p.id=a.project_id WHERE a.workspace_id=$1 AND a.session_id=$2 AND a.project_id=$3 AND o.revoked_at IS NULL AND o.expires_at>now() AND NOT p.archived)`, ws, c.session, c.project).Scan(&allowed)
			if e != nil || !allowed {
				return nil, deniedMemory
			}
		}
		if err == nil && c.recheck != nil && c.recheck(db.New(s.store.Pool)) != nil {
			return nil, deniedMemory
		}
	}
	if err == nil && publish {
		var receipt map[string]any
		if json.Unmarshal(result, &receipt) == nil {
			receipt["Status"] = "saved_pending_index"
			if s.finishMemory(ctx) == nil {
				receipt["Status"] = "searchable"
				if receipt["Operation"] == "architecture_update" {
					s.checkArchitectureReceipt(ctx, c, receipt)
				}
			}
			result, _ = json.Marshal(receipt)
		}
	}
	if err == nil && publish && c.recheck != nil {
		// Publication runs after commit. A revoked caller must not receive the
		// reply even though an already committed operation remains durable.
		if e := c.recheck(db.New(s.store.Pool)); e != nil {
			return nil, deniedMemory
		}
	}
	return result, err
}
func (m *workSession) apply(in memoryCommand, personal bool) (any, error) {
	ctx, tx, w, p := m.ctx, m.tx, m.ws, m.scope
	if fileAction(in.Action) {
		return m.directoryAction(in)
	}
	switch in.Action {
	case "architecture_update":
		return m.updateArchitecture(in)
	case "space_list", "space_preview", "space_apply":
		return m.membership(in)
	case "publish_review", "withdraw_review":
		if personal {
			return nil, badMemory
		}
		return m.reviewExcerpt(in)
	case "capabilities":
		info := map[string]any{"Settings": m.settings, "Owner": m.owner, "BusinessAccess": m.business, "Write": m.owner || m.mayWrite, "LocalGit": m.localMemory != nil, "Personal": personal}
		if personal && (m.owner || m.business) {
			info["Notebook"] = notebookMode()
		}
		if !personal && m.memoryDir != "" {
			delete(info, "LocalGit")
			idx := m.libraryIndex()
			info["Source"], info["DirectoryID"], info["Writable"] = "directory", idx.Source, (m.owner || m.business && m.mayWrite) && !m.readOnly
			info["IndexState"] = "unavailable"
			if e := m.memoryReadiness(ctx, idx); errors.Is(e, errMemoryLag) {
				info["IndexState"] = "index_lag"
			} else if e == nil {
				active, e := idx.Active(ctx)
				if e != nil {
					return nil, e
				}
				info["IndexState"], info["Version"], info["Snapshot"] = "ready", active.CommitSha, active.ID
			}
		}
		if !personal && m.localMemory != nil {
			tip, err := m.localMemory.Head(ctx)
			if err != nil {
				return nil, err
			}
			info["Head"] = tip
			var live bool
			if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM memory_local_refs WHERE workspace_id=$1 AND head=$2 AND writable)", w, tip).Scan(&live); err != nil {
				return nil, err
			}
			info["Writable"] = live && (m.owner || m.mayWrite)
		}
		return info, nil
	case "settings":
		if !m.owner {
			return nil, deniedMemory
		}
		if in.Mode != "off" && in.Mode != "candidate" && in.Mode != "auto" || in.Revision != m.settings.Revision {
			return nil, conflictMemory
		}
		_, err := tx.Exec(ctx, `INSERT INTO memory_settings(workspace_id,scope_id,mode,preferences,revision) VALUES($1,$2,$3,$4,1) ON CONFLICT(workspace_id,scope_id) DO UPDATE SET enabled_at=CASE WHEN memory_settings.mode='off' THEN clock_timestamp() ELSE memory_settings.enabled_at END,mode=excluded.mode,preferences=excluded.preferences,revision=memory_settings.revision+1`, w, p, in.Mode, in.Preferences)
		return workSettings{in.Mode, in.Preferences, in.Revision + 1}, err
	case "pending":
		if !m.owner && !m.business {
			return nil, deniedMemory
		}
		return m.jsonRows(`SELECT id AS "Proposal",payload AS "Entry",created_at AS "Time" FROM memory_proposals WHERE workspace_id=$1 AND scope_id=$2 AND status='pending' ORDER BY created_at DESC,id LIMIT 25 OFFSET $3`, w, p, in.Offset)
	case "activity":
		if !m.owner && !m.business {
			return nil, deniedMemory
		}
		return m.jsonRows(`SELECT item AS "ID",request_id AS "RequestID",created_at AS "Time",CASE WHEN EXISTS (SELECT FROM memory_writes m WHERE m.workspace_id=$1 AND m.commit_sha=result->>'Commit' AND (m.project_id,m.actor,m.request_id)=(memory_actions.scope_id,memory_actions.actor,memory_actions.request_id) AND m.state='indexed') THEN 'searchable' ELSE coalesce(result->>'Status','saved') END AS "Status",result->>'Revision' AS "Revision" FROM memory_actions WHERE workspace_id=$1 AND scope_id=$2 ORDER BY created_at DESC LIMIT 25 OFFSET $3`, w, p, in.Offset)
	case "propose":
		if !m.owner && !(m.business && in.Decision == "explicit") && m.settings.Mode == "off" {
			return nil, deniedMemory
		}
		if in.ID == uuid.Nil || m.erased[in.ID] || !validEntry(in.personalRequest) || personal && in.Category == "lesson" || (!personal && (in.Evidence == "" || in.Category != "lesson")) {
			return nil, badMemory
		}
		if !m.owner && (!m.business || in.Decision != "explicit") && (in.Scope != "" && in.Scope != "project" || personal && in.Revision != 0) {
			return nil, deniedMemory
		}
		if !personal && in.Scope != "" && in.Scope != "project" {
			if in.Scope != "global" && in.Scope != "space" || in.Scope == "space" && in.Space == "" {
				return nil, badMemory
			}
			// A proposal cannot publish shared content. The owner's accept
			// operation rechecks the target space, current revision and Confirm.
		}
		// Only persist the reviewed fields. Never capture the request envelope.
		proposal := memoryCommand{personalRequest: in.personalRequest, Evidence: in.Evidence, Note: in.Note, Event: in.Event, Scope: in.Scope, Space: in.Space, Project: in.Project}
		proposal.Action = "save"
		proposal.RequestID = uuid.Nil
		raw, _ := json.Marshal(proposal)
		fingerprint := digest([]any{in.Title, in.Body, in.Evidence, in.Context, in.Category, in.Scope, in.Space, in.Revision})
		id := uuid.New()
		var state string
		err := tx.QueryRow(ctx, `INSERT INTO memory_proposals(workspace_id,scope_id,id,creator,submitted_by,payload,fingerprint) VALUES($1,$2,$3,$4,$5,$6,$7)
 ON CONFLICT(workspace_id,scope_id,fingerprint) DO UPDATE SET fingerprint=excluded.fingerprint RETURNING id,status`, w, p, id, m.actor, m.session, raw, fingerprint).Scan(&id, &state)
		return map[string]any{"Proposal": id, "Status": state}, err
	case "decide":
		if !m.owner {
			return nil, deniedMemory
		}
		if in.Decision != "accept" && in.Decision != "reject" && in.Decision != "hold" {
			return nil, badMemory
		}
		if in.Decision == "hold" {
			return map[string]string{"Status": "pending"}, nil
		}
		var data []byte
		err := tx.QueryRow(ctx, `UPDATE memory_proposals SET status=$4 WHERE workspace_id=$1 AND scope_id=$2 AND id=$3 AND status='pending' RETURNING payload`, w, p, in.Proposal, in.Decision).Scan(&data)
		if err != nil {
			return nil, err
		}
		if in.Decision != "accept" {
			return map[string]string{"Status": in.Decision}, nil
		}
		var prop memoryCommand
		if !decodeWork(data, &prop) || prop.ID != in.ID || prop.Revision != in.Revision {
			return nil, conflictMemory
		}
		prop.RequestID = in.RequestID
		prop.Confirm = in.Confirm
		prop.Version = in.Version
		if in.Title != "" {
			prop.Title = in.Title
			prop.Body = in.Body
		}
		in = prop
	}
	if personal {
		return m.personal(in)
	}
	return m.lessons(in)
}
func validEntry(r personalRequest) bool {
	r.Action = "save"
	if r.Category == "lesson" {
		r.Category = "note"
	}
	return r.valid() && !strings.ContainsAny(r.Title, "\r\n")
}
func (m *workSession) jsonRows(query string, args ...any) (json.RawMessage, error) {
	var raw json.RawMessage
	err := m.tx.QueryRow(m.ctx, "SELECT coalesce(json_agg(t),'[]') FROM ("+query+") t", args...).Scan(&raw)
	return raw, err
}
