package main

import (
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/compat"
	"strings"
)

type notebookRequest struct {
	Project                   uuid.UUID
	View, Day, Previous, Zone string
	Kind                      string
	Target                    uuid.UUID
	Group                     uuid.UUID
	Name                      string
	Revision                  int64
	Direction                 int
}

// This switch cannot grant access. Owners and devices still use memoryWork.
func notebookMode() string {
	switch compat.Getenv("WUMODE_NOTEBOOK_MODE") {
	case "off":
		return ""
	case "read":
		return "read"
	default:
		return "write"
	}
}

func notebookAction(action string) bool {
	switch action {
	case "excerpt", "set_day", "set_view", "notebook_list", "make_group", "rename_group", "move_group", "remove_group", "join_group", "leave_group", "references", "link_record", "unlink_record":
		return true
	}
	return false
}

func (m *workSession) notebookAccess(in memoryCommand, personal bool) error {
	if !personal || in.Notebook == nil || notebookMode() == "" || (!m.owner && !m.business) {
		return deniedMemory
	}
	if !readMemoryAction(in.Action) && (notebookMode() != "write" || (!m.owner && (!m.mayWrite || in.Decision != "explicit"))) {
		return deniedMemory
	}
	n := in.Notebook
	if n.Kind == "project" && !m.owner && n.Target != uuid.Nil && n.Target != m.project {
		return deniedMemory
	}
	if in.Offset < 0 || len([]rune(in.Query)) > 200 || strings.ContainsRune(in.Query, 0) {
		return badMemory
	}
	return nil
}

func (m *workSession) activeReference(n *notebookRequest) error {
	var ok bool
	var sql string
	switch n.Kind {
	case "project":
		sql = `SELECT true FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived FOR SHARE`
	case "idea":
		sql = `SELECT true FROM ideas WHERE workspace_id=$1 AND id=$2 AND data->>'status'<>'Archived' FOR SHARE`
	default:
		return badMemory
	}
	return m.tx.QueryRow(m.ctx, sql, m.ws, n.Target).Scan(&ok)
}

const liveNotebook = `WITH latest AS (
 SELECT DISTINCT ON(id) id,category,disabled,title,body,saved_at,revision,origin,context_hint
 FROM personal_memory_versions WHERE workspace_id=$1 ORDER BY id,revision DESC
) `

func (m *workSession) notebook(in memoryCommand) (any, error) {
	n := in.Notebook
	if in.Action == "excerpt" {
		return m.excerpt(in)
	}
	if in.Action != "references" && in.Action != "link_record" && in.Action != "unlink_record" {
		return m.groups(in)
	}
	if n.Kind != "project" && n.Kind != "idea" {
		return nil, badMemory
	}
	if n.Target != uuid.Nil {
		if err := m.activeReference(n); err != nil {
			return nil, err
		}
	}
	if in.ID != uuid.Nil {
		var enabled bool
		err := m.tx.QueryRow(m.ctx, `SELECT category='note' AND NOT disabled FROM personal_memory_versions WHERE workspace_id=$1 AND id=$2 ORDER BY revision DESC LIMIT 1`, m.ws, in.ID).Scan(&enabled)
		if err != nil {
			return nil, err
		}
		if !enabled {
			return nil, pgx.ErrNoRows
		}
	}
	if in.Action == "references" {
		term := strings.TrimSpace(in.Query)
		if in.ID == uuid.Nil && n.Target != uuid.Nil {
			return m.jsonRows(liveNotebook+`SELECT v.id,v.title,v.revision,v.saved_at,l.created_at,l.note_id IS NOT NULL AS linked
 FROM latest v LEFT JOIN notebook_links l ON l.workspace_id=$1 AND l.note_id=v.id AND l.kind=$2 AND l.target=$3
 WHERE NOT v.disabled AND v.category='note' AND (strpos(lower(v.title),lower($4))>0 OR strpos(lower(v.body),lower($4))>0)
 ORDER BY linked DESC,v.saved_at DESC,v.id LIMIT 25 OFFSET $5`, m.ws, n.Kind, n.Target, term, in.Offset)
		}
		if in.ID == uuid.Nil || n.Target != uuid.Nil {
			return nil, badMemory
		}
		source := `SELECT id,name title,project_key AS label FROM projects WHERE workspace_id=$1 AND NOT archived AND ($6::uuid IS NULL OR id=$6)`
		if n.Kind == "idea" {
			source = `SELECT id,data->>'title' title,data->>'status' AS label FROM ideas WHERE workspace_id=$1 AND data->>'status'<>'Archived' AND $6::uuid IS NULL`
		}
		return m.jsonRows(`SELECT t.id,t.title,t.label,l.created_at,l.note_id IS NOT NULL AS linked FROM (`+source+`) t
 LEFT JOIN notebook_links l ON l.workspace_id=$1 AND l.note_id=$2 AND l.kind=$3 AND l.target=t.id
 WHERE strpos(lower(coalesce(t.title,'')||' '||t.label),lower($4))>0
 ORDER BY linked DESC,t.title,t.id LIMIT 25 OFFSET $5`, m.ws, in.ID, n.Kind, term, in.Offset, uuid.NullUUID{UUID: m.project, Valid: !m.owner && n.Kind == "project"})
	}
	if in.ID == uuid.Nil || n.Target == uuid.Nil {
		return nil, badMemory
	}
	sql := `INSERT INTO notebook_links(workspace_id,note_id,kind,target) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`
	if in.Action == "unlink_record" {
		sql = `DELETE FROM notebook_links WHERE workspace_id=$1 AND note_id=$2 AND kind=$3 AND target=$4`
	} else if in.Action != "link_record" {
		return nil, badMemory
	}
	_, err := m.tx.Exec(m.ctx, sql, m.ws, in.ID, n.Kind, n.Target)
	return map[string]any{"ID": in.ID, "Kind": n.Kind, "Target": n.Target, "Status": in.Action}, err
}
