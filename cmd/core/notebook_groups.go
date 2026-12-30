package main

import (
	"encoding/json"
	"github.com/google/uuid"
	"strings"
	"time"
)

func (m *workSession) notebookList(in memoryCommand) (any, error) {
	groups, err := m.jsonRows(`SELECT id AS "ID",name AS "Name",revision AS "Revision",layout AS "View" FROM notebook_groups WHERE workspace_id=$1 ORDER BY position`, m.ws)
	if err != nil {
		return nil, err
	}
	zone := in.Notebook.Zone
	if zone == "" {
		zone = "UTC"
	}
	if len(zone) > 100 {
		return nil, badMemory
	}
	data, err := m.jsonRows(liveNotebook+`SELECT v.id AS "ID",v.title AS "Title",v.body AS "Body",v.saved_at AS "SavedAt",v.disabled AS "Disabled",
 v.revision AS "Revision",v.category AS "Category",v.origin AS "Origin",v.context_hint AS "Context",
 ARRAY(SELECT group_id FROM notebook_members WHERE workspace_id=$1 AND note_id=v.id ORDER BY group_id) AS "Groups"
 ,coalesce(d.day::text,'') AS "Day",coalesce(d.day,(v.saved_at AT TIME ZONE $6)::date)::text AS "ReadingDay"
 ,CASE WHEN s.kind IS NOT NULL THEN json_build_object('Kind',s.kind,'Target',s.target,'Revision',s.revision,'Project',s.project_id,
 'Available',CASE WHEN s.kind='idea' THEN EXISTS(SELECT FROM ideas WHERE workspace_id=$1 AND id=s.target AND data->>'status'<>'Archived')
 ELSE EXISTS(SELECT FROM retrospectives r JOIN projects p ON (p.workspace_id,p.id)=(r.workspace_id,r.project_id)
 WHERE r.workspace_id=$1 AND r.project_id=s.project_id AND r.id=s.target AND r.revision=s.revision AND NOT p.archived) END) END AS "Source"
 FROM latest v LEFT JOIN notebook_sources s ON s.workspace_id=$1 AND s.note_id=v.id AND ($8::boolean OR s.kind='idea' OR s.project_id=$9)
 LEFT JOIN notebook_days d ON d.workspace_id=$1 AND d.note_id=v.id WHERE disabled=$2 AND (strpos(lower(title),lower($3))>0 OR strpos(lower(body),lower($3))>0)
 AND ($4::uuid IS NULL OR EXISTS (SELECT FROM notebook_members WHERE workspace_id=$1 AND group_id=$4 AND note_id=v.id))
 ORDER BY CASE WHEN coalesce((SELECT layout FROM notebook_groups WHERE workspace_id=$1 AND id=$4),$7)='date' THEN coalesce(d.day,(v.saved_at AT TIME ZONE $6)::date) END DESC,v.saved_at DESC,v.id LIMIT 26 OFFSET $5`, m.ws, in.Disabled, strings.TrimSpace(in.Query), uuid.NullUUID{UUID: in.Notebook.Group, Valid: in.Notebook.Group != uuid.Nil}, in.Offset, zone, in.Notebook.View, m.owner, m.project)
	if err != nil {
		return nil, err
	}
	var rows []json.RawMessage
	if err = json.Unmarshal(data, &rows); err != nil {
		return nil, err
	}
	return map[string]any{"Groups": groups, "Items": rows[:min(25, len(rows))], "More": len(rows) > 25}, nil
}

// runMemory serializes mutations for this workspace. Position swaps are atomic.
func (m *workSession) groups(in memoryCommand) (any, error) {
	n := in.Notebook
	if in.Action == "notebook_list" {
		return m.notebookList(in)
	}
	if in.Action == "set_day" {
		return m.setDay(in)
	}
	if n.Group == uuid.Nil {
		return nil, badMemory
	}
	name := strings.TrimSpace(n.Name)
	if in.Action == "make_group" || in.Action == "rename_group" {
		if name == "" || len([]rune(name)) > 100 || strings.ContainsRune(name, 0) {
			return nil, badMemory
		}
	}
	result := map[string]any{"Status": in.Action, "Group": n.Group}
	if in.Action == "make_group" {
		_, err := m.tx.Exec(m.ctx, `INSERT INTO notebook_groups(workspace_id,id,name,position) SELECT $1,$2,$3,coalesce(max(position),0)+1 FROM notebook_groups WHERE workspace_id=$1`, m.ws, n.Group, name)
		return result, err
	}
	var pos, rev int64
	err := m.tx.QueryRow(m.ctx, `SELECT position,revision FROM notebook_groups WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, m.ws, n.Group).Scan(&pos, &rev)
	if err != nil {
		return nil, err
	}
	if rev != n.Revision {
		return nil, conflictMemory
	}
	switch in.Action {
	case "set_view":
		if n.View != "cards" && n.View != "list" && n.View != "date" {
			return nil, badMemory
		}
		_, err = m.tx.Exec(m.ctx, `UPDATE notebook_groups SET layout=$3,revision=revision+1 WHERE workspace_id=$1 AND id=$2`, m.ws, n.Group, n.View)
	case "rename_group":
		_, err = m.tx.Exec(m.ctx, `UPDATE notebook_groups SET name=$3,revision=revision+1 WHERE workspace_id=$1 AND id=$2`, m.ws, n.Group, name)
	case "remove_group":
		_, err = m.tx.Exec(m.ctx, `DELETE FROM notebook_groups WHERE workspace_id=$1 AND id=$2`, m.ws, n.Group)
	case "move_group":
		if n.Direction != 1 && n.Direction != -1 {
			return nil, badMemory
		}
		var other int64
		err = m.tx.QueryRow(m.ctx, `SELECT position FROM notebook_groups WHERE workspace_id=$1 AND (position-$2)*$3>0 ORDER BY abs(position-$2) LIMIT 1`, m.ws, pos, n.Direction).Scan(&other)
		if err == nil {
			_, err = m.tx.Exec(m.ctx, `UPDATE notebook_groups SET position=CASE WHEN position=$2 THEN $3 ELSE $2 END,revision=revision+1 WHERE workspace_id=$1 AND position IN($2,$3)`, m.ws, pos, other)
		}
	case "join_group", "leave_group":
		if _, err = m.version(m.ctx, in.ID, 0); err != nil {
			return nil, err
		}
		query := `INSERT INTO notebook_members(workspace_id,group_id,note_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`
		if in.Action == "leave_group" {
			query = `DELETE FROM notebook_members WHERE workspace_id=$1 AND group_id=$2 AND note_id=$3`
		}
		_, err = m.tx.Exec(m.ctx, query, m.ws, n.Group, in.ID)
	default:
		return nil, badMemory
	}
	return result, err
}

func (m *workSession) setDay(in memoryCommand) (any, error) {
	n := in.Notebook
	if _, err := m.version(m.ctx, in.ID, 0); err != nil {
		return nil, err
	}
	if n.Day != "" {
		if _, err := time.Parse(time.DateOnly, n.Day); err != nil || strings.HasPrefix(n.Day, "0000") {
			return nil, badMemory
		}
	}
	var prev string
	if err := m.tx.QueryRow(m.ctx, `SELECT coalesce((SELECT day::text FROM notebook_days WHERE workspace_id=$1 AND note_id=$2),'')`, m.ws, in.ID).Scan(&prev); err != nil {
		return nil, err
	}
	if prev != n.Previous {
		return nil, conflictMemory
	}
	var err error
	if n.Day == "" {
		_, err = m.tx.Exec(m.ctx, `DELETE FROM notebook_days WHERE workspace_id=$1 AND note_id=$2`, m.ws, in.ID)
	} else {
		_, err = m.tx.Exec(m.ctx, `INSERT INTO notebook_days VALUES($1,$2,$3::text::date) ON CONFLICT(workspace_id,note_id) DO UPDATE SET day=excluded.day`, m.ws, in.ID, n.Day)
	}
	return map[string]any{"Status": in.Action, "ID": in.ID}, err
}
