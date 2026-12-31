package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

// BoardEdits returns explicit owner and authorized planning writes. Reading a context also creates
// snapshots, so latest-by-time alone cannot authorize an edit. Receipts bind
// the authenticated command to its immutable result in the same transaction.
const editVersions = `SELECT DISTINCT ON (ticket_id) ticket_id,ticket FROM (SELECT s.ticket_id, s.canonical_json::json->'ticket' AS ticket
 FROM command_receipts cr JOIN context_snapshots s
 ON s.workspace_id=cr.workspace_id AND s.project_id=cr.project_id AND s.id::text=cr.etag
 JOIN actors a ON a.workspace_id=cr.workspace_id AND a.id=cr.actor_id
 WHERE cr.workspace_id=$1 AND cr.project_id=$2 AND `
const authorizedEdit = `(
 ((a.role='owner' OR s.canonical_json::json->'edit_record'->>'automation_writer'=cr.actor_id::text) AND cr.session_id IS NULL AND cr.operation='POST /app/board/edit/'||s.ticket_id::text)
 OR (cr.session_id IS NOT NULL AND cr.operation='POST /remote/v1/manage/task/'||s.ticket_id::text))
 UNION ALL SELECT ticket_id,ticket FROM ticket_transfers WHERE workspace_id=$1 AND destination=$2
 ) versions WHERE `
const newestEdit = ` ORDER BY ticket_id,(ticket->>'task_version')::bigint DESC`
const BoardEdits = editVersions + authorizedEdit + `EXISTS (SELECT FROM ticket_work active WHERE active.workspace_id=$1 AND active.project_id=$2 AND active.id=versions.ticket_id)` + newestEdit

// Home candidates are already restricted to active rows in this project.
const HomeEdits = editVersions + `s.ticket_id IN (SELECT id FROM candidates) AND ` + authorizedEdit +
	`ticket_id IN (SELECT id FROM candidates)` + newestEdit

// BoardLinks overlays explicit moves on the immutable import.
const BoardLinks = `SELECT workspace_id,project_id,ticket_id,parent_ticket_id FROM board_parent_edges l
 WHERE workspace_id=$1 AND project_id=$2 AND NOT EXISTS(SELECT FROM edits e WHERE e.ticket_id=l.ticket_id AND e.ticket->'board_parent' IS NOT NULL)
 UNION ALL SELECT $1::uuid,$2::uuid,ticket_id,(ticket->>'board_parent')::uuid FROM edits WHERE ticket->>'board_parent' IS NOT NULL`
const BoardView = `WITH edits AS (` + BoardEdits + `), board_links AS (` + BoardLinks + `) `

// TicketView restricts edits to the active ticket $3. Use BoardView for
// descendants, ancestor walks and reverse dependencies.
const TicketView = `WITH candidates AS (SELECT id FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id=$3), edits AS (` + HomeEdits + `) `
const ticketParent = TicketView + `, board_links AS (` + BoardLinks + `) `

// BoardEditable controls combined edits and transfers. Parent-only moves use a separate guard.
// Content revisions do not move, assign, reopen or finish a ticket.
// BoardStateVersion follows content-only revisions back to the manual event.
// Use w.row_version for optimistic concurrency and acceptance decisions.
const BoardStateVersion = `coalesce((SELECT (ev.ticket->>'board_state_version')::bigint FROM edits ev WHERE ev.ticket_id=w.id AND (ev.ticket->>'board_row_version')::bigint=w.row_version),w.row_version)`

// Preserve immutable group evidence across pure moves.
const BoardResultVersion = `coalesce((SELECT (ev.ticket->>'board_result_version')::bigint FROM edits ev WHERE ev.ticket_id=w.id AND (ev.ticket->>'board_row_version')::bigint=w.row_version),w.row_version)`

const BoardContentEditable = "(r.source_id IS NOT NULL OR c.id IS NOT NULL)"

const BoardEditable = `w.state IN ('todo','backlog') AND w.session_id IS NULL
 AND (r.source_id IS NOT NULL OR c.id IS NOT NULL) AND NOT coalesce((r.record->>'archived')::boolean,false)

 AND NOT EXISTS(SELECT FROM executions x WHERE x.workspace_id=w.workspace_id AND x.project_id=w.project_id AND x.ticket_id=w.id)
 AND NOT EXISTS(
 WITH RECURSIVE parents(id) AS (
 SELECT parent_ticket_id FROM board_links WHERE workspace_id=w.workspace_id AND project_id=w.project_id AND ticket_id=w.id
 UNION
 SELECT l.parent_ticket_id FROM parents a JOIN board_links l ON l.workspace_id=w.workspace_id AND l.project_id=w.project_id AND l.ticket_id=a.id)
 SELECT FROM parents a JOIN ticket_work parent ON parent.workspace_id=w.workspace_id AND parent.project_id=w.project_id AND parent.id=a.id
 LEFT JOIN workspace_evidence lr ON lr.workspace_id=w.workspace_id AND lr.collection='tickets' AND lr.source_id=a.id::text
 WHERE EXISTS(SELECT FROM edits WHERE ticket_id=parent.id AND ticket->>'board_archive'='true') OR parent.state IN ('cancelled','done') OR coalesce((lr.record->>'archived')::boolean,false))`

type BoardPlan struct {
	DependencyGates                   map[string]string      `json:",omitempty"`
	Checks                            map[string]CheckTarget `json:",omitempty"`
	Scope, OutOfScope, ResourceScopes []string
	Type, WorkBranch, TargetBranch    string
	Resources, Tools                  string `json:",omitempty"`
	Criteria                          []string
	Specs, Dependencies               []uuid.UUID
	Prepared                          bool
}
type ReopenImpact struct {
	ID      uuid.UUID
	Version int64
	Title   string
}
type ReopenRequired struct {
	Ancestors []ReopenImpact
	Preview   string `json:",omitempty"`
}

func (*ReopenRequired) Error() string { return "owner confirmation required" }

type BoardEdit struct {
	// Server-only provenance. A board request cannot supply this value.
	automationWriter uuid.UUID
	Reopen           map[uuid.UUID]int64 `json:",omitempty"`

	Placement                    *Placement `json:",omitempty"`
	Archived                     *bool      `json:",omitempty"`
	Plan                         *BoardPlan `json:",omitempty"`
	ID, Project, Request         uuid.UUID
	Version                      int64
	Title, Description, Priority string
	Goal, GoalSource             *string `json:",omitempty"`
	Tags                         []string
	Create                       bool       `json:",omitempty"`
	Move                         bool       `json:",omitempty"`
	Parent                       *uuid.UUID `json:",omitempty"`
	Rank                         *int64     `json:",omitempty"`
	State                        string     `json:",omitempty"`
	Due                          *string    `json:",omitempty"`
}

// Parent-only requests must not carry content or lifecycle changes.
func (e BoardEdit) moveOnly() bool {
	return e.Move && !e.Create && e.Placement == nil && e.Plan == nil && e.Archived == nil && e.Rank == nil && e.Due == nil &&
		e.State == "" && e.Title == "" && e.Goal == nil && e.GoalSource == nil && e.Description == "" && e.Priority == "" && e.Tags == nil
}

func (e BoardEdit) archiveOnly() bool {
	return e.Archived != nil && !e.Create && !e.Move && e.Parent == nil && e.Placement == nil && e.Plan == nil && e.Rank == nil && e.Due == nil && len(e.Reopen) == 0 && e.State == "" && e.Title == "" && e.Goal == nil && e.GoalSource == nil && e.Description == "" && e.Priority == "" && e.Tags == nil
}

// A conversion must not require the caller to reproduce a plan, including
// owner-only checks, just to change the grouping of an existing card.
func (e BoardEdit) typeOnly() bool {
	return e.Plan != nil && e.Plan.Type != "" && !e.Create && e.Title == "" && e.Tags == nil &&
		e.Goal == nil && e.GoalSource == nil && e.Description == "" && e.Priority == "" &&
		!e.Move && e.Parent == nil && e.Placement == nil && e.Archived == nil && e.Rank == nil &&
		e.Due == nil && e.State == "" && len(e.Reopen) == 0 &&
		reflect.DeepEqual(*e.Plan, BoardPlan{Type: e.Plan.Type})
}

// Keep the original kind alongside immutable branch and delivery constraints.
// The reverse operation can only restore that kind.
func convertMilestone(ticket map[string]json.RawMessage, next string) error {
	var current string
	if json.Unmarshal(ticket["type"], &current) != nil {
		return ErrInvalidCommand
	}
	switch {
	case next == "milestone" && (current == "general" || current == "code"):
		ticket["milestone_origin"] = ticket["type"]
		if current == "code" {
			ticket["completion_gate"] = json.RawMessage(`"merged"`)
		} else if ticket["completion_gate"] == nil {
			ticket["completion_gate"] = json.RawMessage(`"work_completed"`)
		}
	case current == "milestone":
		origin := "general"
		if raw := ticket["milestone_origin"]; raw != nil && json.Unmarshal(raw, &origin) != nil {
			return ErrInvalidCommand
		}
		if next != origin {
			return ErrInvalidCommand
		}
		delete(ticket, "milestone_origin")
	default:
		return ErrInvalidCommand
	}
	ticket["type"], _ = json.Marshal(next)
	return nil
}

func (e BoardEdit) Valid() bool {
	if e.ID == uuid.Nil || e.Project == uuid.Nil || e.Request == uuid.Nil || e.Version < 1 {
		return false
	}
	if e.archiveOnly() || e.typeOnly() {
		return true
	}
	if e.moveOnly() {
		return (e.Parent == nil && len(e.Reopen) == 0) || (e.Parent != nil && *e.Parent != uuid.Nil && *e.Parent != e.ID)
	}
	if p := e.Placement; p != nil && (p.Lane != "" || p.SourceLane != "") {
		return validLane(p.Lane) && validLane(p.SourceLane) && !e.Create && !e.Move && e.Archived == nil && e.Plan == nil && e.Parent == nil && e.Rank == nil && e.State == "" && e.Due == nil && e.Title == "" && e.Goal == nil && e.GoalSource == nil && e.Description == "" && e.Priority == "" && len(e.Tags) == 0
	}
	if strings.TrimSpace(e.Title) == "" || utf8.RuneCountInString(e.Title) > 200 || strings.ContainsAny(e.Title, "\x00\n\r") || (e.Goal != nil && strings.ContainsRune(*e.Goal, 0)) || strings.ContainsRune(e.Description, 0) || e.Tags == nil || len(e.Tags) > 20 {
		return false
	}
	if e.Rank != nil && (*e.Rank > 1000000 || *e.Rank < -1000000) {
		return false
	}
	if e.Due != nil && *e.Due != "" {
		if _, err := time.Parse("2006-01-02", *e.Due); err != nil {
			return false
		}
	}
	if e.State != "" && e.State != "todo" && e.State != "backlog" && e.State != "cancelled" {
		return false
	}
	if e.Parent != nil && (!e.Move || *e.Parent == e.ID || *e.Parent == uuid.Nil) {
		return false
	}
	switch e.Priority {
	case "", "P0", "P1", "P2", "P3":
	default:
		return false
	}
	seen := map[string]bool{}
	for _, v := range e.Tags {
		if strings.TrimSpace(v) == "" || strings.ContainsAny(v, "\x00\r\n") || utf8.RuneCountInString(v) > 50 || seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}

// ApplyBoardEdit runs inside ExecuteOnce. Neither historical definitions nor
// capture titles used for idempotent creation are updated.
func (q *Queries) ApplyBoardEdit(ctx context.Context, w uuid.UUID, e BoardEdit) (Reply, []Message, error) {
	return q.applyBoardEdit(ctx, w, e, true, true)
}

func (q *Queries) applyBoardEdit(ctx context.Context, w uuid.UUID, e BoardEdit, allowReopen, owner bool) (Reply, []Message, error) {
	if e.Placement != nil && (e.Placement.Lane != "" || e.Placement.SourceLane != "") {
		return Reply{}, nil, ErrInvalidCommand
	}
	var previousParent *uuid.UUID
	var imported bool
	var captureType string
	{
		var locked uuid.UUID
		if err := q.db.QueryRow(ctx, "SELECT id FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived FOR UPDATE", w, e.Project).Scan(&locked); err != nil {
			return Reply{}, nil, err
		}
		if e.moveOnly() {
			// An unchanged parent must never trigger a reopen.
			err := q.db.QueryRow(ctx, ticketParent+`SELECT t.id,l.parent_ticket_id FROM ticket_work t
 LEFT JOIN board_links l ON l.ticket_id=t.id
 WHERE t.workspace_id=$1 AND t.project_id=$2 AND t.id=$3 AND t.row_version=$4
 AND l.parent_ticket_id IS DISTINCT FROM $5::uuid
 AND NOT EXISTS(SELECT FROM edits WHERE ticket_id=t.id AND ticket->>'board_archive'='true')
 FOR UPDATE OF t`, w, e.Project, e.ID, e.Version, e.Parent).Scan(&locked, &previousParent)
			if err != nil {
				return Reply{}, nil, err
			}
		} else if e.Move && !e.Create {
			var fixed bool
			if err := q.db.QueryRow(ctx, ticketParent+`SELECT EXISTS(SELECT FROM board_links l JOIN ticket_work t ON (t.workspace_id,t.project_id,t.id)=(l.workspace_id,l.project_id,l.parent_ticket_id) WHERE l.ticket_id=$3 AND (t.session_id IS NOT NULL OR t.state IN ('done','cancelled')))`, w, e.Project, e.ID).Scan(&fixed); err != nil {
				return Reply{}, nil, err
			}
			if fixed {
				return Reply{}, nil, pgx.ErrNoRows
			}
		}
		if e.Parent != nil {
			if e.moveOnly() || e.Create && e.State != "cancelled" && (e.Archived == nil || !*e.Archived) {
				impact, err := q.lockReopenChain(ctx, w, e, e.Parent)
				if err != nil {
					return Reply{}, nil, err
				}
				for _, item := range impact.Ancestors {
					if !allowReopen || e.Reopen[item.ID] != item.Version {
						return Reply{}, nil, impact
					}
				}
				if len(e.Reopen) != len(impact.Ancestors) {
					if len(impact.Ancestors) > 0 {
						return Reply{}, nil, impact
					}
					return Reply{}, nil, pgx.ErrNoRows
				}
				if err := q.reopenAncestors(ctx, w, e.Project, impact); err != nil {
					return Reply{}, nil, err
				}
			}
			err := q.db.QueryRow(ctx, BoardView+`
 SELECT w.id FROM ticket_work w LEFT JOIN workspace_evidence r ON r.workspace_id=w.workspace_id AND r.collection='tickets' AND r.source_id=w.id::text
 WHERE w.workspace_id=$1 AND w.project_id=$2 AND w.id=$3 AND w.state IN ('todo','backlog','in_progress')
 AND w.session_id IS NULL AND NOT EXISTS(SELECT FROM edits WHERE ticket_id=w.id AND ticket->>'board_archive'='true') AND NOT coalesce((r.record->>'archived')::boolean,false)
 AND NOT EXISTS(WITH RECURSIVE line(id) AS (SELECT $3::uuid UNION SELECT parent_ticket_id FROM board_links l JOIN line a ON a.id=l.ticket_id)
 SELECT FROM line JOIN ticket_work t ON t.id=line.id AND t.workspace_id=$1 AND t.project_id=$2
 LEFT JOIN workspace_evidence lr ON lr.workspace_id=$1 AND lr.collection='tickets' AND lr.source_id=t.id::text
 WHERE t.id=$4 OR EXISTS(SELECT FROM edits WHERE ticket_id=t.id AND ticket->>'board_archive'='true') OR t.state IN ('done','cancelled') OR coalesce((lr.record->>'archived')::boolean,false))
 FOR UPDATE OF w`, w, e.Project, *e.Parent, e.ID).Scan(&locked)
			if err != nil {
				return Reply{}, nil, err
			}
		}
	}
	contentOnly := !e.Create && !e.Move && e.Placement == nil && e.State == "" && e.Archived == nil && e.Rank == nil
	predicate := BoardEditable
	if e.archiveOnly() {
		predicate = BoardContentEditable + " AND w.state IN ('done','cancelled') AND NOT coalesce((r.record->>'archived')::boolean,false)"
	} else if e.moveOnly() {
		predicate = BoardContentEditable + " AND NOT coalesce((r.record->>'archived')::boolean,false)"
	} else if contentOnly {
		predicate = BoardContentEditable
	}
	if (e.Move && !e.moveOnly()) || e.Placement != nil || (e.Archived != nil && *e.Archived && !e.archiveOnly()) {
		predicate += ` AND NOT EXISTS(SELECT FROM board_links child WHERE child.workspace_id=w.workspace_id AND child.project_id=w.project_id AND child.parent_ticket_id=w.id)`
	}
	if e.State == "cancelled" {
		// Moving a subtree can leave active work below a cancelled child.
		// Check the full tree without changing any descendant or its history.
		predicate += ` AND NOT EXISTS(
 WITH RECURSIVE descendants(id) AS (
 SELECT ticket_id FROM board_links WHERE parent_ticket_id=w.id
 UNION
 SELECT l.ticket_id FROM board_links l JOIN descendants d ON l.parent_ticket_id=d.id)
 SELECT FROM descendants d LEFT JOIN ticket_work t
 ON t.workspace_id=w.workspace_id AND t.project_id=w.project_id AND t.id=d.id
 WHERE t.state IS DISTINCT FROM 'cancelled')`
	}
	if e.State == "todo" {
		predicate = strings.Replace(predicate, "w.state IN ('todo','backlog')", "(w.state IN ('todo','backlog') OR (w.state='cancelled' AND EXISTS(SELECT FROM edits WHERE ticket_id=w.id AND ticket->>'board_state'='cancelled')))", 1)
	}
	var oldTags []string
	var priorDue, state, previousTitle string
	var structural bool
	err := q.db.QueryRow(ctx, BoardView+`SELECT r.source_id IS NOT NULL, coalesce(c.task_type,'general'),coalesce(to_char(w.due_date,'YYYY-MM-DD'),''),w.state,coalesce(c.title,r.record->>'title',''),coalesce(nullif((SELECT ticket->'tags' FROM edits WHERE ticket_id=w.id)::text,'null')::jsonb,nullif((r.record->'tags')::text,'null')::jsonb,'[]'::jsonb),(`+BoardEditable+`) FROM ticket_work w
 JOIN projects p ON p.workspace_id=w.workspace_id AND p.id=w.project_id
 LEFT JOIN workspace_evidence r ON r.workspace_id=w.workspace_id AND r.collection='tickets' AND r.source_id=w.id::text AND r.record->>'project_id'=w.project_id::text
 LEFT JOIN owner_captures c ON (c.workspace_id,c.project_id,c.id)=(w.workspace_id,w.project_id,w.id)
 WHERE w.workspace_id=$1 AND w.project_id=$2 AND w.id=$3 AND w.row_version=$4
 AND NOT p.archived AND `+predicate+`
 FOR SHARE OF p FOR UPDATE OF w`, w, e.Project, e.ID, e.Version).Scan(&imported, &captureType, &priorDue, &state, &previousTitle, &oldTags, &structural)
	if err != nil {
		return Reply{}, nil, err
	}
	if e.Placement != nil {
		return q.place(ctx, w, e)
	}
	base := map[string]json.RawMessage{}
	arg := RemoteContextParams{WorkspaceID: w, ProjectID: e.Project, ID: e.ID}
	current, err := q.LiveContext(ctx, arg)
	if err == nil {
		if err = json.Unmarshal([]byte(current.CanonicalJson), &base); err != nil {
			return Reply{}, nil, err
		}
	} else if !imported && errors.Is(err, pgx.ErrNoRows) {
		// A quick capture has no execution requirements. Editing does not make it ready.
		base["ready"] = json.RawMessage("false")
		base["ticket"], _ = json.Marshal(map[string]any{"id": e.ID, "project_id": e.Project, "type": captureType})
	} else {
		return Reply{}, nil, err
	}
	ticket := map[string]json.RawMessage{}
	if err = json.Unmarshal(base["ticket"], &ticket); err != nil || ticket == nil {
		return Reply{}, nil, ErrInvalidCommand
	}
	// Cancellation is validated above against the editable task and its entire
	// subtree. It has no delivery, even when archived in the same request.
	if e.Archived != nil && *e.Archived && state != "cancelled" && e.State != "cancelled" {
		code := string(ticket["type"]) == "\"code\"" || string(ticket["completion_gate"]) == "\"merged\""
		if err = q.CheckDelivery(ctx, w, e.Project, e.ID, code, true); err != nil {
			return Reply{}, nil, err
		}
		if code && state != "done" {
			return Reply{}, nil, DeliveryGap("complete after verified PR merge to main")
		}
	}
	definition := map[string]json.RawMessage{}
	if raw := ticket["definition"]; len(raw) > 0 && string(raw) != "null" {
		if err = json.Unmarshal(raw, &definition); err != nil {
			return Reply{}, nil, err
		}
	}
	var version int64
	if v := ticket["task_version"]; len(v) > 0 && string(v) != "null" {
		if err = json.Unmarshal(v, &version); err != nil {
			return Reply{}, nil, err
		}
	}
	typeOnly := e.typeOnly()
	if plan := e.Plan; plan != nil && !typeOnly {
		if strings.ContainsRune(plan.Resources+plan.Tools, 0) || len(plan.Criteria) > 100 || len(plan.Specs) > 50 || len(plan.Dependencies) > 100 || plan.Prepared && (len(plan.Criteria) == 0 || strings.TrimSpace(e.Description) == "") {
			return Reply{}, nil, ErrInvalidCommand
		}
		var previous []map[string]any
		if raw := definition["acceptance"]; raw != nil && json.Unmarshal(raw, &previous) != nil {
			return Reply{}, nil, ErrInvalidCommand
		}
		used := map[any]bool{}
		for _, a := range previous {
			if id, ok := a["id"].(string); ok {
				used[id] = true
			}
		}
		acceptance := []map[string]any{}
		bound := map[string]bool{}
		for i, text := range plan.Criteria {
			if strings.TrimSpace(text) == "" || strings.ContainsRune(text, 0) {
				return Reply{}, nil, ErrInvalidCommand
			}
			var item map[string]any
			for j, a := range previous {
				if a != nil && a["text"] == text {
					item = a
					previous[j] = nil
					break
				}
			}
			if item == nil {
				id := fmt.Sprintf("AC-%d", i+1)
				for n := i + 2; used[id]; n++ {
					id = fmt.Sprintf("AC-%d", n)
				}
				used[id] = true
				item = map[string]any{"id": id, "text": text, "required": true}
			}
			if check, ok := plan.Checks[text]; ok {
				if bound[text] || !check.valid() || item["verification"] == "human" {
					return Reply{}, nil, ErrInvalidCommand
				}
				if old := item["check"]; old != nil && !owner {
					raw, _ := json.Marshal(old)
					var prior CheckTarget
					if json.Unmarshal(raw, &prior) != nil || prior != check {
						return Reply{}, nil, ErrInvalidCommand
					}
				}
				bound[text] = true
				item["check"] = check
				item["verification"] = check.Method
			}
			acceptance = append(acceptance, item)
		}
		if len(bound) != len(plan.Checks) {
			return Reply{}, nil, ErrInvalidCommand
		}
		for _, a := range previous {
			if a != nil && (a["check"] != nil && !owner || (a["verification"] == "human" || a["verification"] == "mixed") && a["required"] == true) {
				return Reply{}, nil, ErrInvalidCommand
			}
		}
		for key, items := range map[string][]string{"scope": plan.Scope, "out_of_scope": plan.OutOfScope, "resource_scopes": plan.ResourceScopes} {
			if items != nil {
				definition[key], _ = json.Marshal(items)
			}
		}
		// Omission preserves existing links. An explicit [] clears them.
		for key, ids := range map[string]*[]uuid.UUID{"spec_ids": &plan.Specs, "depends_on_ids": &plan.Dependencies} {
			if raw := definition[key]; *ids == nil && len(raw) > 0 && json.Unmarshal(raw, ids) != nil {
				return Reply{}, nil, ErrInvalidCommand
			}
			if *ids == nil {
				*ids = []uuid.UUID{}
			}
			definition[key], _ = json.Marshal(*ids)
		}
		if plan.DependencyGates != nil {
			for id, gate := range plan.DependencyGates {
				dep, err := uuid.Parse(id)
				if err != nil || dep.String() != id || !slices.Contains(plan.Dependencies, dep) || (gate != "merged" && gate != "deployed") {
					return Reply{}, nil, ErrInvalidCommand
				}
			}
			definition["dependency_gates"], _ = json.Marshal(plan.DependencyGates)
		}
		kind := plan.Type
		if kind == "" {
			kind = captureType
			if raw := ticket["type"]; raw != nil && json.Unmarshal(raw, &kind) != nil {
				return Reply{}, nil, ErrInvalidCommand
			}
		}
		if kind != "general" && kind != "code" && kind != "milestone" {
			return Reply{}, nil, ErrInvalidCommand
		}
		if !structural && contentOnly {
			old := struct {
				Type   string
				Branch string `json:"work_branch"`
				Target string `json:"target_branch"`
			}{Type: captureType}
			if json.Unmarshal(base["ticket"], &old) != nil {
				return Reply{}, nil, ErrInvalidCommand
			}
			if old.Type == "" {
				old.Type = captureType
			}
			if kind != old.Type || plan.WorkBranch != old.Branch || plan.TargetBranch != old.Target {
				return Reply{}, nil, pgx.ErrNoRows
			}
		}
		if !e.Create && (kind == "milestone") != (string(ticket["type"]) == `"milestone"`) {
			// Existing cards use the narrow conversion operation below.
			return Reply{}, nil, ErrInvalidCommand
		}
		ticket["type"], _ = json.Marshal(kind)
		if kind == "milestone" {
			if plan.WorkBranch != "" || plan.TargetBranch != "" {
				return Reply{}, nil, ErrInvalidCommand
			}
		} else {
			delete(ticket, "work_branch")
			delete(ticket, "target_branch")
			if kind == "code" {
				if (plan.Prepared || plan.WorkBranch != "") && !repository.ValidBranch(plan.WorkBranch) || plan.TargetBranch != "" && (!repository.ValidBranch(plan.TargetBranch) || plan.TargetBranch == plan.WorkBranch) {
					return Reply{}, nil, ErrInvalidCommand
				}
				ticket["work_branch"], _ = json.Marshal(plan.WorkBranch)
				ticket["target_branch"], _ = json.Marshal(plan.TargetBranch)
			}
		}
		var valid bool
		err = q.db.QueryRow(ctx, `
 SELECT (SELECT count(*) FROM documents WHERE workspace_id=$1 AND project_id=$2 AND id=ANY($3::uuid[]) AND kind='spec' AND published IS NOT NULL AND NOT archived)=cardinality($3)
 AND (SELECT count(*) FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id=ANY($4::uuid[]) AND state<>'cancelled')=cardinality($4)
 AND NOT ($5=ANY($4::uuid[]))
 AND (NOT $6 OR (EXISTS(SELECT FROM documents WHERE workspace_id=$1 AND project_id=$2 AND kind='instruction' AND published IS NOT NULL AND NOT archived) AND ($7 IN ('general','milestone') OR EXISTS(SELECT FROM effective_repositories WHERE workspace_id=$1 AND project_id=$2 AND binding_revision IS NOT NULL AND coalesce(nullif($9,''),integration_branch)<>$8))))`, w, e.Project, plan.Specs, plan.Dependencies, e.ID, plan.Prepared, kind, plan.WorkBranch, plan.TargetBranch).Scan(&valid)
		if err != nil {
			return Reply{}, nil, err
		}
		if !valid {
			return Reply{}, nil, ErrInvalidCommand
		}
		definition["board_references"], _ = json.Marshal(plan.Resources)
		definition["board_tools"], _ = json.Marshal(plan.Tools)
		definition["acceptance"], _ = json.Marshal(acceptance)
		ticket["prepared"], _ = json.Marshal(plan.Prepared)
		if (kind != "milestone" || e.Create) && (structural || e.Create) && (!imported || ticket["completion_gate"] == nil) {
			ticket["completion_gate"] = json.RawMessage(`"work_completed"`)
		}
		if kind == "code" && (structural || e.Create) {
			ticket["completion_gate"] = json.RawMessage(`"merged"`)
		}
	}
	if typeOnly {
		if !structural {
			return Reply{}, nil, pgx.ErrNoRows
		}
		active, err := q.activeDescendants(ctx, w, e.Project, e.ID)
		if err != nil {
			return Reply{}, nil, err
		}
		if active {
			return Reply{}, nil, pgx.ErrNoRows
		}
		if err := convertMilestone(ticket, e.Plan.Type); err != nil {
			return Reply{}, nil, err
		}
	}
	if e.Archived != nil {
		ticket["board_archive"], _ = json.Marshal(*e.Archived)
	}
	if e.Move {
		ticket["board_parent"], _ = json.Marshal(e.Parent)
	}
	// Every changed wait edge touches this ticket. Only reject cycles through
	// it, so unrelated legacy cycles don't prevent repairs elsewhere.
	if e.Move || e.Plan != nil {
		var cycle bool
		err = q.db.QueryRow(ctx, BoardView+`, edges(src,dst) AS (
 SELECT parent_ticket_id,ticket_id FROM board_links WHERE NOT ($4 AND ticket_id=$3)
 UNION ALL SELECT $5::uuid,$3::uuid WHERE $4 AND $5 IS NOT NULL
 UNION ALL SELECT $3,json_array_elements_text(nullif(nullif($6::text,''),'null')::json)::uuid
 UNION ALL SELECT t.id,json_array_elements_text(nullif(coalesce(ed.ticket->'definition'->'depends_on_ids',r.record->'definition'->'depends_on_ids')::text,'null')::json)::uuid
 FROM ticket_work t LEFT JOIN edits ed ON ed.ticket_id=t.id
 LEFT JOIN workspace_evidence r ON r.workspace_id=$1 AND r.collection='tickets' AND r.source_id=t.id::text
 WHERE t.workspace_id=$1 AND t.project_id=$2 AND t.id<>$3
 )
 SELECT EXISTS(WITH RECURSIVE reachable(id) AS (
 SELECT dst FROM edges WHERE src=$3 UNION SELECT dst FROM reachable JOIN edges ON src=id)
 SELECT FROM reachable WHERE id=$3)`, w, e.Project, e.ID, e.Move, e.Parent, string(definition["depends_on_ids"])).Scan(&cycle)
		if err != nil {
			return Reply{}, nil, err
		}
		if cycle {
			return Reply{}, nil, ErrInvalidCommand
		}
	}
	if e.Rank != nil {
		ticket["board_rank"], _ = json.Marshal(e.Rank)
		if _, err = q.db.Exec(ctx, "UPDATE board_positions SET position=$4 WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3", w, e.Project, e.ID, *e.Rank); err != nil {
			return Reply{}, nil, err
		}
	}
	if e.State != "" {
		ticket["board_state"], _ = json.Marshal(e.State)
	}

	if !e.moveOnly() && !e.archiveOnly() && !typeOnly {
		if e.GoalSource != nil {
			if *e.GoalSource == "" {
				delete(definition, "goal_source")
				delete(definition, "goal_source_key")
			} else {
				source, parseErr := uuid.Parse(*e.GoalSource)
				if parseErr != nil || source == e.ID {
					return Reply{}, nil, ErrInvalidCommand
				}
				var key string
				err = q.db.QueryRow(ctx, BoardView+`SELECT n.ticket_key FROM ticket_numbers n
    JOIN edits x ON x.ticket_id=n.ticket_id
    WHERE n.workspace_id=$1 AND n.project_id=$2 AND n.ticket_id=$3
    AND coalesce(x.ticket->'definition'->>'goal','')<>'' AND x.ticket->>'board_archive' IS DISTINCT FROM 'true'
    AND n.ticket_id IN (WITH RECURSIVE lineage(id) AS (
     SELECT CASE WHEN $4::boolean THEN $5::uuid ELSE (SELECT parent_ticket_id FROM board_links WHERE ticket_id=$6) END
     UNION SELECT l.parent_ticket_id FROM lineage a JOIN board_links l ON l.ticket_id=a.id
    ) SELECT id FROM lineage)`, w, e.Project, source, e.Move, e.Parent, e.ID).Scan(&key)
				if err != nil {
					return Reply{}, nil, err
				}
				definition["goal_source"], _ = json.Marshal(source)
				definition["goal_source_key"], _ = json.Marshal(key)
			}
		}
		if e.Goal != nil {
			if goal := strings.TrimSpace(*e.Goal); goal != "" {
				definition["goal"], _ = json.Marshal(goal)
			} else {
				delete(definition, "goal")
			}
		}
		definition["description"], _ = json.Marshal(e.Description)
		ticket["definition"], _ = json.Marshal(definition)
		ticket["title"], _ = json.Marshal(strings.TrimSpace(e.Title))
		ticket["priority"], _ = json.Marshal(e.Priority)
		ticket["tags"], _ = json.Marshal(e.Tags)
	} else if ticket["title"] == nil {
		ticket["title"], _ = json.Marshal(previousTitle)
	}
	ticket["task_version"], _ = json.Marshal(version + 1)
	before := map[string]any{}
	if err = json.Unmarshal(base["ticket"], &before); err != nil {
		return Reply{}, nil, err
	}
	if !e.Create && before["title"] == nil {
		before["title"] = previousTitle
	}
	// Keep the version of the last lifecycle event across consecutive edits.
	origin := e.Version
	if contentOnly || e.moveOnly() || e.archiveOnly() {
		var row, prior int64
		if json.Unmarshal(ticket["board_row_version"], &row) == nil && row == e.Version && json.Unmarshal(ticket["board_state_version"], &prior) == nil && prior > 0 {
			origin = prior
		}
		// Neither a move nor archiving changes the accepted result.
		if (e.moveOnly() || e.archiveOnly()) && state == "done" {
			var result int64
			if row != e.Version || json.Unmarshal(ticket["board_result_version"], &result) != nil || result <= 0 {
				result = e.Version
			}
			ticket["board_result_version"], _ = json.Marshal(result)
		} else {
			delete(ticket, "board_result_version")
		}
		ticket["board_row_version"], _ = json.Marshal(e.Version + 1)
		ticket["board_state_version"], _ = json.Marshal(origin)
	}
	delete(base, "goal_reference")
	delete(base, "milestone")
	base["ticket"], _ = json.Marshal(ticket)
	after := map[string]any{}
	if err = json.Unmarshal(base["ticket"], &after); err != nil {
		return Reply{}, nil, err
	}
	changed := []string{}
	for k := range before {
		if _, ok := after[k]; !ok {
			after[k] = nil
		}
	}
	for k, v := range after {
		if k == "board_result_version" || k == "board_row_version" || k == "board_state_version" || k == "task_version" {
			continue
		}
		if k == "definition" {
			prev, _ := before[k].(map[string]any)
			fields, _ := v.(map[string]any)
			for _, field := range []string{"goal", "goal_source", "goal_source_key"} {
				if prev[field] != nil && fields[field] == nil {
					changed = append(changed, field)
				}
			}
			for field, value := range fields {
				if !reflect.DeepEqual(value, prev[field]) {
					changed = append(changed, field)
				}
			}
		} else if !reflect.DeepEqual(v, before[k]) {
			changed = append(changed, k)
		}
	}
	if e.Due != nil && priorDue != *e.Due {
		changed = append(changed, "due_date")
	}
	sort.Strings(changed)
	nextDue := priorDue
	if e.Due != nil {
		nextDue = *e.Due
	}
	record := map[string]any{
		"from": e.Version, "to": e.Version + 1, "state": state, "fields": changed,
		"previous_due": priorDue, "due": nextDue, "previous_title": before["title"],
		"previous_snapshot": current.SnapshotID,
	}
	if e.moveOnly() {
		record["previous_parent"], record["parent"] = previousParent, e.Parent
		record["fields"] = []string{"board_parent"}
	}
	// Keep a separate monotone requirement version across tag and presentation edits.
	for _, field := range changed {
		switch field {
		case "title", "description", "goal", "scope", "acceptance", "depends_on_ids", "dependency_gates", "spec_ids", "out_of_scope", "board_parent", "goal_source", "type":
			ticket["automation_requirement"], _ = json.Marshal(e.Version + 1)
		}
	}
	base["ticket"], _ = json.Marshal(ticket)
	if e.automationWriter != uuid.Nil {
		record["automation_writer"] = e.automationWriter
	}
	base["edit_record"], _ = json.Marshal(record)
	raw, err := json.Marshal(base)
	if err == nil && len(raw) > snapshotBudget {
		var reduced string
		reduced, err = compactPublications(string(raw))
		raw = []byte(reduced)
	}
	if err != nil || len(raw) > snapshotBudget {
		return Reply{}, nil, ErrInvalidCommand
	}
	id := uuid.New()
	_, err = q.db.Exec(ctx, `INSERT INTO context_snapshots(workspace_id,project_id,ticket_id,id,canonical_json,digest)
 VALUES($1,$2,$3,$4,$5,encode(sha256(convert_to($5,'UTF8')),'hex'))`, w, e.Project, e.ID, id, string(raw))
	if err != nil {
		return Reply{}, nil, err
	}
	_, err = q.db.Exec(ctx, "UPDATE ticket_work SET row_version=row_version+1,due_date=CASE WHEN $5::text IS NULL THEN due_date ELSE nullif($5::text,'')::date END,state=coalesce(nullif($4,''),state) WHERE workspace_id=$1 AND project_id=$2 AND id=$3", w, e.Project, e.ID, e.State, e.Due)
	return Reply{Status: 204, ETag: id.String(), delta: labelDelta(e, oldTags)}, nil, err
}

func (q *Queries) CaptureBoardTask(ctx context.Context, w, actor uuid.UUID, e BoardEdit) error {
	tag, err := q.db.Exec(ctx, `INSERT INTO ticket_work(workspace_id,project_id,id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, w, e.Project, e.ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	_, err = q.db.Exec(ctx, `INSERT INTO owner_captures(workspace_id,project_id,id,owner_id,title,task_type) SELECT $1,$2,$3,$4,$5,default_ticket_type FROM projects WHERE workspace_id=$1 AND id=$2`, w, e.Project, e.ID, actor, strings.TrimSpace(e.Title))
	return err
}

// Lock the proposed parent chain for a new link, or the current chain for
// a lane change. Even open intermediate cards can lead to closed ancestors.
func (q *Queries) lockReopenChain(ctx context.Context, w uuid.UUID, e BoardEdit, parent *uuid.UUID) (*ReopenRequired, error) {
	rows, err := q.db.Query(ctx, BoardView+`, chain AS (WITH RECURSIVE a(id) AS (
 SELECT coalesce($3::uuid,(SELECT parent_ticket_id FROM board_links WHERE ticket_id=$4)) UNION SELECT parent_ticket_id FROM board_links JOIN a ON ticket_id=a.id)
 SELECT id FROM a)
 SELECT t.id,t.row_version,t.state,coalesce(ed.ticket->>'title',r.record->>'title',c.title,t.id::text)
 FROM ticket_work t LEFT JOIN edits ed ON ed.ticket_id=t.id
 LEFT JOIN owner_captures c ON (c.workspace_id,c.project_id,c.id)=(t.workspace_id,t.project_id,t.id)
 LEFT JOIN workspace_evidence r ON r.workspace_id=$1 AND r.collection='tickets' AND r.source_id=t.id::text
 WHERE t.workspace_id=$1 AND t.project_id=$2 AND t.id IN(SELECT id FROM chain)
 ORDER BY t.id FOR UPDATE OF t`, w, e.Project, parent, e.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	impact := &ReopenRequired{}
	for rows.Next() {
		var item ReopenImpact
		var state string
		if err := rows.Scan(&item.ID, &item.Version, &state, &item.Title); err != nil {
			return nil, err
		}
		if item.ID == e.ID {
			return nil, pgx.ErrNoRows
		}
		if state == "done" {
			impact.Ancestors = append(impact.Ancestors, item)
		}
	}
	return impact, rows.Err()
}

func (q *Queries) reopenAncestors(ctx context.Context, w, p uuid.UUID, impact *ReopenRequired) error {
	if len(impact.Ancestors) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(impact.Ancestors))
	for _, item := range impact.Ancestors {
		ids = append(ids, item.ID)
	}
	tag, err := q.db.Exec(ctx, `UPDATE ticket_work SET state='in_progress',row_version=row_version+1,session_id=NULL
 WHERE workspace_id=$1 AND project_id=$2 AND id=ANY($3) AND state='done'`, w, p, ids)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(ids)) {
		return pgx.ErrNoRows
	}
	return nil
}
