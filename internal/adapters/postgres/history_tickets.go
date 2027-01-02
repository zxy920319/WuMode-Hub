package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"reflect"
	"slices"
	"strings"
)

// Reuse the board's effective edit rules. Restrict candidates before resolving
// snapshots, including for large boards with a small verification batch.
const ticketFacts = `WITH candidates AS (
 SELECT id FROM ticket_work WHERE workspace_id=$1 AND project_id=$2
 AND ($3::uuid[] IS NULL OR id=ANY($3)) AND ($4::text='' OR state::text=$4)
` + projection
const projection = `), edits AS (` + HomeEdits + `), board_links AS (` + BoardLinks + `), facts AS (
 SELECT w.id,n.ticket_key AS key,w.row_version AS version,w.state::text AS state,
 coalesce(ed.ticket->>'title',r.record->>'title',c.title,'') AS title,
 coalesce(ed.ticket->>'type',r.record->>'type',c.task_type,'general') AS type,
 coalesce((ed.ticket->>'board_archive')::boolean,false) OR coalesce((r.record->>'archived')::boolean,false) AS archived,
 l.parent_ticket_id AS parent_id,
 coalesce(ed.ticket,r.record)::jsonb AS t
 FROM candidates a
 JOIN ticket_work w ON w.workspace_id=$1 AND w.project_id=$2 AND w.id=a.id
 JOIN ticket_numbers n ON n.workspace_id=$1 AND n.project_id=$2 AND n.ticket_id=w.id
 LEFT JOIN edits ed ON ed.ticket_id=w.id
 LEFT JOIN board_links l ON l.ticket_id=w.id
 LEFT JOIN owner_captures c ON (c.workspace_id,c.project_id,c.id)=(w.workspace_id,w.project_id,w.id)
 LEFT JOIN workspace_evidence r ON r.workspace_id=$1 AND r.collection='tickets' AND r.source_id=w.id::text AND r.record->>'project_id'=$2::uuid::text
)`

const verifySQL = ticketFacts + `
 SELECT id,jsonb_build_object('key',key,'version',version,'state',state,'title',title,
 'parent_id',parent_id,'type',type,'archived',archived,
 'tags',t->'tags','priority',t->>'priority','prepared',t->'prepared',
 'work_branch',t->>'work_branch','target_branch',t->>'target_branch',
 'goal',d->>'goal','goal_source',d->'goal_source','description',d->>'description',
 'scope',d->'scope','out_of_scope',d->'out_of_scope','resource_scopes',d->'resource_scopes',
 'resources',d->>'board_references','tools',d->>'board_tools',
 'spec_ids',d->'spec_ids','depends_on_ids',d->'depends_on_ids','dependency_gates',d->'dependency_gates',
 'acceptance',d->'acceptance')
 FROM facts CROSS JOIN LATERAL (SELECT t->'definition' AS d) def`

type ticketExpectation struct {
	ID       uuid.UUID      `json:"id"`
	Expected map[string]any `json:"expected"`
}
type verification struct {
	ID      uuid.UUID `json:"id"`
	Key     string    `json:"key,omitempty"`
	Version int64     `json:"version,omitempty"`
	Status  string    `json:"status"`
	Fields  []string  `json:"fields,omitempty"`
}

func strictTicketInput(raw json.RawMessage, target any) bool {
	if len(raw) == 0 || raw[0] != '{' {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	return dec.Decode(target) == nil
}

func missingValue(k string) any {
	switch k {
	case "parent_id", "goal_source":
		return nil
	case "prepared", "archived":
		return false
	case "tags", "scope", "out_of_scope", "resource_scopes", "spec_ids", "depends_on_ids", "acceptance":
		return []any{}
	case "dependency_gates":
		return map[string]any{}
	default:
		return ""
	}
}

// Short criteria were submitted as required text. A relaxed requirement
// cannot verify merely because the visible words stayed the same.
func criteriaMatch(actual, expected any) bool {
	a, ok := actual.([]any)
	e, valid := expected.([]any)
	if !ok || !valid || len(a) != len(e) {
		return false
	}
	for i, item := range e {
		row, ok := a[i].(map[string]any)
		if !ok {
			return false
		}
		switch v := item.(type) {
		case string:
			if row["text"] != v || row["required"] != true {
				return false
			}
		case map[string]any:
			if _, ok := v["text"].(string); !ok {
				return false
			}
			if _, ok := v["required"].(bool); !ok {
				return false
			}
			for k, x := range v {
				val, present := row[k]
				if !present || !reflect.DeepEqual(val, x) {
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}

func compareFields(want, got map[string]any) []string {
	var fields []string
	for key, value := range want {
		actual, ok := got[key]
		if !ok {
			fields = append(fields, key)
			continue
		}
		if actual == nil {
			actual = missingValue(key)
		}
		if key == "acceptance" {
			if !criteriaMatch(actual, value) {
				fields = append(fields, key)
			}
			continue
		}
		if !reflect.DeepEqual(actual, value) {
			fields = append(fields, key)
		}
	}
	slices.Sort(fields)
	return fields
}

func (q *Queries) verifyTickets(ctx context.Context, w uuid.UUID, in remote.Request) (json.RawMessage, error) {
	var f struct {
		Items []ticketExpectation `json:"items"`
	}
	if !strictTicketInput(in.Task, &f) || len(f.Items) == 0 || len(f.Items) > 100 {
		return nil, ErrHistoryPage
	}
	ids := make([]uuid.UUID, len(f.Items))
	for j, item := range f.Items {
		if item.ID == uuid.Nil || len(item.Expected) == 0 || len(item.Expected) > 32 {
			return nil, ErrHistoryPage
		}
		ids[j] = item.ID
	}
	rows, err := q.db.Query(ctx, verifySQL, w, in.Project, ids, "")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := make(map[uuid.UUID]map[string]any, len(ids))
	for rows.Next() {
		var id uuid.UUID
		var b []byte
		if err := rows.Scan(&id, &b); err != nil {
			return nil, err
		}
		var value map[string]any
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber()
		if err := d.Decode(&value); err != nil {
			return nil, err
		}
		found[id] = value
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	results := make([]verification, len(ids))
	for i, x := range f.Items {
		row := verification{ID: x.ID, Status: "unavailable"}
		if got, ok := found[x.ID]; ok {
			row.Key, _ = got["key"].(string)
			version, _ := got["version"].(json.Number)
			row.Version, err = version.Int64()
			if err != nil {
				return nil, err
			}
			row.Status = "match"
			row.Fields = compareFields(x.Expected, got)
			if len(row.Fields) > 0 {
				row.Status = "different"
			}
		}
		results[i] = row
	}
	return json.Marshal(map[string]any{"project": in.Project, "items": results})
}

type ticketFilter struct {
	State  string     `json:"state"`
	Query  string     `json:"query"`
	Titles []string   `json:"titles"`
	Parent *uuid.UUID `json:"parent_id"`
	Limit  int        `json:"limit"`
	Cursor string     `json:"cursor"`
}

const listSQL = ticketFacts + `, matches AS (
 SELECT id,key,version,state,title,parent_id,archived,coalesce(nullif(t#>'{definition,depends_on_ids}','null'::jsonb),'[]'::jsonb) AS depends_on_ids
 FROM facts WHERE ($5::text='' OR strpos(lower(title),lower($5))>0 OR strpos(lower(key),lower($5))>0)
 AND ($6::uuid IS NULL OR parent_id=$6)
 AND ($7::text[] IS NULL OR title=ANY($7))
), page AS (SELECT * FROM matches WHERE id>$8 ORDER BY id LIMIT $9)
 SELECT coalesce((SELECT json_agg(page ORDER BY id) FROM page),'[]'),
 (SELECT encode(sha256(convert_to(coalesce(string_agg(id::text||':'||version::text,',' ORDER BY id),''),'UTF8')),'hex') FROM matches)`

type ticketPosition struct {
	Scope [32]byte
	After uuid.UUID
}

func (q *Queries) TicketHistory(ctx context.Context, w, sid uuid.UUID, in remote.Request) (json.RawMessage, error) {
	if in.Object != uuid.Nil || in.Ticket != uuid.Nil || in.Key != uuid.Nil || in.BeforeRevision != 0 || in.ExactRevision != 0 || in.AfterSession != nil {
		return nil, ErrHistoryPage
	}
	if in.HistoryPage == "brief" {
		return q.batchBrief(ctx, w, in)
	}
	if in.HistoryPage == "verify" {
		return q.verifyTickets(ctx, w, in)
	}
	f := ticketFilter{Limit: 50}
	if !strictTicketInput(in.Task, &f) || f.Limit < 1 || f.Limit > 100 || len(f.Query) > 512 || strings.ContainsRune(f.Query, 0) || len(f.Cursor) > 1024 || len(f.Titles) > 100 || f.Titles != nil && len(f.Titles) == 0 {
		return nil, ErrHistoryPage
	}
	for _, title := range f.Titles {
		if strings.TrimSpace(title) == "" || len(title) > 1024 || strings.ContainsRune(title, 0) {
			return nil, ErrHistoryPage
		}
	}
	if !slices.Contains([]string{"", "todo", "backlog", "in_progress", "blocked", "done", "cancelled"}, f.State) {
		return nil, ErrHistoryPage
	}
	cursor := f.Cursor
	f.Cursor = ""
	var pos ticketPosition
	if cursor != "" {
		b, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(b, &pos) != nil || pos.After == uuid.Nil {
			return nil, ErrHistoryPage
		}
	}
	var raw json.RawMessage
	var fingerprint string
	err := q.db.QueryRow(ctx, listSQL, w, in.Project, nil, f.State, f.Query, f.Parent, f.Titles, pos.After, f.Limit+1).Scan(&raw, &fingerprint)
	if err != nil {
		return nil, err
	}
	var page []json.RawMessage
	if err = json.Unmarshal(raw, &page); err != nil {
		return nil, err
	}
	scope, _ := json.Marshal([]any{w, in.Project, sid, f, fingerprint, pos.After})
	if cursor != "" && pos.Scope != sha256.Sum256(scope) {
		return nil, ErrHistoryPage
	}
	next := ""
	if len(page) > f.Limit {
		page = page[:f.Limit]
		var last struct{ ID uuid.UUID }
		if err = json.Unmarshal(page[len(page)-1], &last); err != nil {
			return nil, err
		}
		pos.After = last.ID
		scope, _ = json.Marshal([]any{w, in.Project, sid, f, fingerprint, pos.After})
		pos.Scope = sha256.Sum256(scope)
		b, _ := json.Marshal(pos)
		next = base64.RawURLEncoding.EncodeToString(b)
	}
	return json.Marshal(map[string]any{"project": in.Project, "items": page, "next_cursor": next})
}

const batchBriefSQL = `WITH candidates AS (
 SELECT ticket_id AS id FROM ticket_numbers WHERE workspace_id=$1 AND project_id=$2 AND ticket_key=ANY($3::text[])
` + projection + `, visible AS (
 SELECT id,key,state,title,parent_id,coalesce(t,(SELECT canonical_json::jsonb->'ticket' FROM context_snapshots
 WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=f.id ORDER BY created_at DESC,id DESC LIMIT 1)) AS ticket
 FROM facts f)
 SELECT json_build_object('project',$2::uuid,'items',json_agg(
 CASE WHEN v.ticket IS NULL THEN json_build_object('key',k)
 ELSE json_build_object('key',k,'state',v.state,'ticket',
 json_build_object('id',v.id,'project_id',$2::uuid,'title',coalesce(v.ticket->>'title',v.title),'board_parent',v.parent_id,
 'task_version',v.ticket->'task_version','definition',json_build_object(
 'description',d->'description','goal',d->'goal','scope',d->'scope','out_of_scope',d->'out_of_scope',
 'acceptance',(SELECT jsonb_agg(jsonb_build_object('id',a->'id','text',a->'text','required',a->'required') ORDER BY ord)
 FROM jsonb_array_elements(nullif(d->'acceptance','null'::jsonb)) WITH ORDINALITY AS ac(a,ord)),
 'depends_on_ids',d->'depends_on_ids','spec_ids',d->'spec_ids'))) END ORDER BY n))
 FROM unnest($3::text[]) WITH ORDINALITY AS req(k,n) LEFT JOIN visible v ON v.key=req.k
 CROSS JOIN LATERAL (SELECT v.ticket->'definition' AS d) def`

func (q *Queries) batchBrief(ctx context.Context, w uuid.UUID, in remote.Request) (json.RawMessage, error) {
	var f struct {
		Keys []string `json:"keys"`
	}
	if !strictTicketInput(in.Task, &f) || len(f.Keys) < 1 || len(f.Keys) > 100 {
		return nil, ErrHistoryPage
	}
	for _, k := range f.Keys {
		if len(k) > 128 || strings.TrimSpace(k) == "" || strings.ContainsRune(k, 0) {
			return nil, ErrHistoryPage
		}
	}
	var raw json.RawMessage
	err := q.db.QueryRow(ctx, batchBriefSQL, w, in.Project, f.Keys).Scan(&raw)
	return raw, err
}
