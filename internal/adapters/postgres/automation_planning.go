package postgres

import (
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
	ec "github.com/zxy920319/WuMode-Hub/internal/core/executioncontext"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Keep document bodies in their immutable source. Only step retrieval resolves
// the approved instruction, never audit/history or the device receipt.
type planningSource struct {
	Ticket struct {
		Title      string
		Task       int64 `json:"task_version"`
		Definition struct {
			Goal        string
			Description string
			Scope       []string
			Excluded    []string `json:"out_of_scope"`
			Acceptance  []ec.Criterion
		}
	}
	Instruction struct {
		ID           uuid.UUID
		Revision     int64
		Body, SHA256 string
	}
	Specs []struct {
		ID     uuid.UUID
		SHA256 string
	}
	Ancestors []struct {
		ID         uuid.UUID `json:"ticket_id"`
		Definition json.RawMessage
	}
	Dependencies []struct {
		ID         uuid.UUID `json:"ticket_id"`
		State      string
		Completion string `json:"completion_id"`
		Summary    string
		Result     string `json:"result_commit"`
	}
}

func (x *runner) source(id uuid.UUID) (planningSource, error) {
	var s planningSource
	var raw string
	err := x.q.db.QueryRow(x.ctx, "SELECT canonical_json FROM context_snapshots WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3 AND id=$4", x.Workspace, x.Project, x.run.Ticket, id).Scan(&raw)
	if err == nil {
		err = json.Unmarshal([]byte(raw), &s)
	}
	return s, err
}

func (s planningSource) fields() map[string]any {
	d := s.Ticket.Definition
	return map[string]any{"title": s.Ticket.Title, "goal": d.Goal, "description": d.Description, "scope": d.Scope, "out_of_scope": d.Excluded, "acceptance": d.Acceptance, "instruction": s.Instruction.SHA256, "specs": s.Specs, "ancestors": s.Ancestors, "dependencies": s.Dependencies}
}

func (x *runner) planningInput() (json.RawMessage, json.RawMessage, error) {
	p := x.run.Progress
	src, err := x.source(p.Snapshot)
	if err != nil {
		return nil, nil, err
	}
	instruction := src.Instruction
	if instruction.Revision != 0 && instruction.Body == "" {
		err = x.q.db.QueryRow(x.ctx, `SELECT body FROM document_revisions WHERE workspace_id=$1 AND project_id=$2 AND document_id=$3 AND revision=$4 AND body_sha256=$5`, x.Workspace, x.Project, instruction.ID, instruction.Revision, instruction.SHA256).Scan(&instruction.Body)
		if err != nil {
			return nil, nil, err
		}
	}
	d := src.Ticket.Definition
	input := map[string]any{"goal": d.Goal, "scope": d.Scope, "out_of_scope": d.Excluded, "acceptance": d.Acceptance, "instructions": instruction.Body, "parent_id": p.Planning.Parent, "children": p.Planning.Children}
	if p.Supplement != "" {
		input["supplement"] = p.Supplement
	}
	var schema json.RawMessage
	if x.plan.Steps[p.Position].Kind == "plan" {
		input["analysis"] = p.Planning.Analysis
		input["candidates"] = p.Planning.Candidates
		schema = a.PlanSchema
	}
	data, err := json.Marshal(input)
	if len(data) > 256<<10 {
		return nil, nil, a.Fault("planning_input_limit")
	}
	return data, schema, err
}

func (x *runner) parentAllowed() error {
	var ok bool
	err := x.q.db.QueryRow(x.ctx, BoardView+`SELECT EXISTS(SELECT FROM ticket_work w
 WHERE w.workspace_id=$1 AND w.project_id=$2 AND w.id=$3 AND w.state IN ('todo','backlog','in_progress') AND w.session_id IS NULL
 AND EXISTS(SELECT FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived)
 AND NOT EXISTS(WITH RECURSIVE line(id) AS (SELECT $3::uuid UNION SELECT parent_ticket_id FROM board_links l JOIN line a ON a.id=l.ticket_id)
 SELECT FROM line LEFT JOIN ticket_work t ON t.id=line.id AND t.workspace_id=$1 AND t.project_id=$2
 LEFT JOIN legacy_records lr ON lr.workspace_id=$1 AND lr.collection='tickets' AND lr.source_id=line.id::text
 WHERE t.id IS NULL OR EXISTS(SELECT FROM edits WHERE ticket_id=t.id AND ticket->>'board_archive'='true') OR t.state IN ('done','cancelled') OR coalesce((lr.record->>'archived')::boolean,false)))`, x.Workspace, x.Project, x.run.Ticket).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return a.Fault("parent_unavailable")
	}
	return nil
}

// Match title terms, including adjacent Han characters. Never search another
// project, include archived rows, or return descriptions from candidates.
func terms(title string) []string {
	var result []string
	for _, word := range strings.FieldsFunc(strings.ToLower(title), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		result = append(result, word)
		runes := []rune(word)
		for i := 1; i < len(runes) && len(result) < 32; i++ {
			if unicode.Is(unicode.Han, runes[i-1]) {
				result = append(result, string(runes[i-1:i+1]))
			}
		}
		if len(result) >= 32 {
			break
		}
	}
	return result
}

func (x *runner) related(title string, children bool) ([]a.Candidate, error) {
	limit := 20
	if children {
		limit = 101
	}
	rows, err := x.q.db.Query(x.ctx, BoardView+`, visible AS (
 SELECT w.id,coalesce(e.ticket->>'title',c.title,r.record->>'title') title,w.state,
 EXISTS(SELECT FROM board_links l WHERE l.ticket_id=w.id AND l.parent_ticket_id=$3) child
 FROM ticket_work w LEFT JOIN edits e ON e.ticket_id=w.id
 LEFT JOIN owner_captures c ON (c.workspace_id,c.project_id,c.id)=(w.workspace_id,w.project_id,w.id)
 LEFT JOIN legacy_records r ON r.workspace_id=w.workspace_id AND r.collection='tickets' AND r.source_id=w.id::text AND r.record->>'project_id'=w.project_id::text
 WHERE w.workspace_id=$1 AND w.project_id=$2 AND w.id<>$3
 AND coalesce((e.ticket->>'board_archive')::boolean,false)=false AND NOT coalesce((r.record->>'archived')::boolean,false)
 ), ranked AS (SELECT *, (SELECT count(*) FROM unnest($4::text[]) term WHERE strpos(lower(title),term)>0) score FROM visible WHERE title IS NOT NULL AND child=$5)
 SELECT id,title,state FROM ranked WHERE $5 OR score>0 ORDER BY score DESC,id LIMIT $6`, x.Workspace, x.Project, x.run.Ticket, terms(title), children, limit)
	if err != nil {
		return nil, err
	}
	result, err := pgx.CollectRows(rows, pgx.RowToStructByPos[a.Candidate])
	if len(result) > 100 {
		return nil, a.Fault("planning_children_limit")
	}
	return result, err
}
func (x *runner) loadPlanning(step string) error {
	p := &x.run.Progress
	if err := x.parentAllowed(); err != nil {
		return err
	}
	s, err := x.source(p.Snapshot)
	if err != nil {
		return err
	}
	children, err := x.related(s.Ticket.Title, true)
	if err != nil {
		return err
	}
	p.Planning = &a.Planning{TaskVersion: s.Ticket.Task, InstructionRevision: s.Instruction.Revision, Children: children}
	if n := len(s.Ancestors); n > 0 {
		p.Planning.Parent = &s.Ancestors[n-1].ID
	}
	return x.event(step, "planning_snapshot", nil, map[string]any{"snapshot_id": p.Snapshot, "row_version": p.Input, "task_version": s.Ticket.Task, "parent": p.Planning.Parent, "children": len(children), "instruction_revision": s.Instruction.Revision})
}
func (x *runner) lookup(step string) error {
	p := &x.run.Progress
	src, err := x.source(p.Snapshot)
	if err != nil {
		return err
	}
	p.Planning.Candidates, err = x.related(src.Ticket.Title, false)
	if err != nil {
		return err
	}
	return x.event(step, "lookup", nil, p.Planning.Candidates)
}

func (x *runner) differences() (changes []string, current a.Progress, err error) {
	old := x.run.Progress
	fresh := *x
	if _, err = fresh.input(true); err != nil {
		return
	}
	if err = x.parentAllowed(); err != nil {
		return
	}
	current = fresh.run.Progress
	before, err := x.source(old.Snapshot)
	if err != nil {
		return
	}
	after, err := x.source(current.Snapshot)
	if err != nil {
		return
	}
	fields := after.fields()
	for k, v := range before.fields() {
		if !reflect.DeepEqual(v, fields[k]) {
			changes = append(changes, k)
		}
	}
	children, err := x.related(after.Ticket.Title, true)
	if err != nil {
		return
	}
	if old.Batch != nil {
		for i, item := range old.Batch.Items {
			if item.Status != "created" {
				continue
			}
			j := slices.IndexFunc(children, func(c a.Candidate) bool { return c.ID == item.Ticket && c.Title == old.Planning.Plan.Items[i].Title })
			if j < 0 {
				changes = append(changes, "created_child")
				break
			}
			children = slices.Delete(children, j, j+1)
		}
	}
	if !reflect.DeepEqual(children, old.Planning.Children) {
		changes = append(changes, "children")
	}
	if old.Position >= 3 {
		var found []a.Candidate
		found, err = x.related(after.Ticket.Title, false)
		if err != nil {
			return
		}
		if len(found) != 0 || len(old.Planning.Candidates) != 0 {
			if !reflect.DeepEqual(found, old.Planning.Candidates) {
				changes = append(changes, "candidates")
			}
		}
	}
	sort.Strings(changes)
	return
}

func (s planningSource) excerpt(changes []string) map[string]any {
	preview := map[string]any{}
	if slices.Contains(changes, "instruction") {
		preview["instruction_revision"] = s.Instruction.Revision
	}
	if slices.Contains(changes, "acceptance") {
		var lines []string
		for i, c := range s.Ticket.Definition.Acceptance {
			if i >= 10 {
				lines = append(lines, "…")
				break
			}
			text := []rune(c.Text)
			if len(text) > 160 {
				text = append(text[:160], '…')
			}
			lines = append(lines, string(text))
		}
		preview["acceptance"] = lines
	}
	return preview
}

func (x *runner) submitPlanning(output json.RawMessage) error {
	p := &x.run.Progress
	changes, current, err := x.differences()
	if err != nil && !errors.Is(err, pgx.ErrNoRows) && !errors.Is(err, a.Fault("parent_unavailable")) {
		return err
	}
	if !time.Now().Before(p.Assignment.Expires) {
		return a.Stale
	}
	step := p.Assignment.ID
	if err != nil {
		changes = []string{"parent_unavailable"}
	}
	if len(changes) > 0 {
		p.Status = "needs_input"
		p.Wait = "requirements_changed"
		p.Assignment = nil
		p.Generation++
		detail := map[string]any{"fields": changes, "before": p.Snapshot, "after": current.Snapshot, "before_row": p.Input, "after_row": current.Input}
		if err == nil {
			prev, e := x.source(p.Snapshot)
			if e != nil {
				return e
			}
			next, e := x.source(current.Snapshot)
			if e != nil {
				return e
			}
			detail["previous"], detail["current"] = prev.excerpt(changes), next.excerpt(changes)
		}
		return x.event(step, "recompute_required", nil, detail)
	}
	if p.Snapshot != current.Snapshot || p.Input != current.Input {
		if err = x.event(step, "unrelated_change", nil, map[string]any{"reason": "planning inputs unchanged", "before": p.Input, "after": current.Input}); err != nil {
			return err
		}
		p.Snapshot, p.Input = current.Snapshot, current.Input
		latest, e := x.source(p.Snapshot)
		if e != nil {
			return e
		}
		p.Planning.TaskVersion, p.Planning.InstructionRevision = latest.Ticket.Task, latest.Instruction.Revision
	}
	if x.plan.Steps[p.Position].Kind == "plan" {
		known := append([]a.Candidate{}, p.Planning.Children...)
		plan, field := a.ParsePlan(output, append(known, p.Planning.Candidates...))
		if field != "" {
			return a.Fault("invalid_output." + field)
		}
		if x.plan.Creates() && len(plan.Items) > x.plan.Projects[x.Project.String()].MaxChildren {
			return a.Fault("invalid_output.items")
		}
		p.Planning.Plan = &plan
		p.Status = "plan_ready"
		p.Assignment = nil
		p.Position++
		if err = x.event(step, "plan_ready", nil, map[string]any{"items": len(plan.Items), "snapshot_id": p.Snapshot}); err != nil {
			return err
		}
		if x.plan.Creates() {
			return x.freezeBatch(plan)
		}
		return nil
	}
	value, field := a.Analyze(output)
	if field != "" {
		return a.Fault("invalid_output." + field)
	}
	p.Planning.Analysis = &value
	p.Assignment = nil
	if *value.Ready {
		p.Position++
		p.Status = "running"
	} else {
		p.Status = "needs_input"
		p.Wait = "missing_fields"
	}
	return x.event(step, "analyzed", nil, map[string]any{"result": value, "attempt": p.Attempt, "snapshot_id": p.Snapshot})
}

// Re-evaluate only lookup and plan for a changed candidate set. All other
// planning inputs precede analysis. Never carry analysis into a new requirement.
func (x *runner) retryPlanning(reason string) error {
	p := &x.run.Progress
	if err := x.parentAllowed(); err != nil {
		return err
	}
	position := 0
	if p.Planning != nil && p.Position == 3 {
		fields, _, err := x.differences()
		if err != nil {
			return err
		}
		if len(fields) == 0 || len(fields) == 1 && fields[0] == "candidates" {
			position = 2
		}
	}
	if _, err := x.input(true); err != nil {
		return err
	}
	// Project lock serializes the move onto a corrected requirement with all
	// other admissions. Do not steal a newer event's exclusive slot.
	var conflict bool
	err := x.q.db.QueryRow(x.ctx, BoardView+`, req AS (SELECT coalesce((SELECT (ticket->>'automation_requirement')::bigint FROM edits WHERE ticket_id=$3),1) v)
 SELECT EXISTS(SELECT FROM automation_runs r,req WHERE r.workspace_id=$1 AND r.project_id=$2 AND r.ticket_id=$3 AND r.id<>$4 AND r.exclusive_group='breakdown' AND r.requirement=req.v AND r.progress->>'status' NOT IN ('cancelled','failed'))`, x.Workspace, x.Project, x.run.Ticket, x.run.ID).Scan(&conflict)
	if err != nil {
		return err
	}
	if conflict {
		return duplicateRequirement
	}
	_, err = x.q.db.Exec(x.ctx, BoardView+`UPDATE automation_runs SET requirement=coalesce((SELECT (ticket->>'automation_requirement')::bigint FROM edits WHERE ticket_id=$3),1) WHERE workspace_id=$1 AND project_id=$2 AND id=$4`, x.Workspace, x.Project, x.run.Ticket, x.run.ID)
	if err != nil {
		return err
	}
	p.Position = position
	p.Generation++
	p.Assignment = nil
	p.Wait = ""
	p.Status = "running"
	if x.run.Session == nil {
		if p.Grant == 0 {
			return a.Denied
		}
		var ok bool
		err = x.q.db.QueryRow(x.ctx, `SELECT EXISTS(SELECT FROM automation_grants g JOIN assistant_devices d USING(workspace_id,project_id,device_id) WHERE g.workspace_id=$1 AND g.project_id=$2 AND g.revision_id=$3 AND g.definition_id=$4 AND g.version=$5 AND g.enabled AND g.until_at>clock_timestamp() AND d.revoked_at IS NULL FOR SHARE OF g,d)`, x.Workspace, x.Project, x.run.Revision, x.run.Definition, p.Grant).Scan(&ok)
		if err != nil {
			return err
		}
		if !ok {
			return a.Denied
		}
		p.Status = "waiting_device"
		p.Wait = "awaiting_authorized_device"
		if position == 0 {
			p.Planning = nil
		}
	}
	return x.event("", "retry", nil, map[string]any{"reason": reason, "from": x.plan.Steps[position].ID})
}
