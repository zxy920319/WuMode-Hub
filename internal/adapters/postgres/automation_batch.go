package postgres

import (
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
)

// Freeze identities once, before the first business mutation. A device claim
// or an explicit caller next advances at most one row in the same transaction
// as its receipt, event and next durable wait. No model supplies object IDs.
func (x *runner) freezeBatch(plan a.Plan) error {
	p := &x.run.Progress
	mode := x.plan.Projects[x.Project.String()].Mode
	if mode == "suggest" {
		return nil
	}
	b := &a.Batch{Mode: mode, Approved: mode == "auto"}
	for _, v := range plan.Items {
		item := a.ItemResult{Key: uuid.New(), Ticket: uuid.New(), Status: "pending"}
		if v.DuplicateOf != nil {
			item.Ticket = *v.DuplicateOf
			item.Status = "skipped"
		}
		b.Items = append(b.Items, item)
	}
	p.Batch = b
	x.queueBatch()
	return x.event(x.plan.Steps[4].ID, "frozen", nil, b)
}
func (x *runner) queueBatch() {
	p := &x.run.Progress
	p.Status, p.Wait = "ready", "next_item"
	if !p.Batch.Approved {
		p.Status, p.Wait = "waiting_confirmation", "owner_confirmation"
	} else if x.run.Session == nil {
		p.Status, p.Wait = "waiting_device", "next_item"
	}
}

func (x *runner) batchCommand(in a.Request) error {
	p := &x.run.Progress
	if in.Cursor != p.Cursor {
		return a.Conflict
	}
	if in.Action == "next" {
		if x.Session == nil || p.Status != "ready" {
			return a.Stale
		}
		return x.batchStep()
	}
	if strings.TrimSpace(in.Reason) == "" || len(in.Reason) > 512 {
		return a.Conflict
	}
	switch in.Action {
	case "confirm":
		if x.Session != nil || x.Device != uuid.Nil || p.Status != "waiting_confirmation" || p.Batch.Mode != "confirm" {
			return a.Denied
		}
		var owner bool
		if err := x.q.db.QueryRow(x.ctx, "SELECT EXISTS(SELECT FROM actors WHERE workspace_id=$1 AND id=$2 AND role='owner' AND NOT disabled FOR SHARE)", x.Workspace, x.Actor).Scan(&owner); err != nil {
			return err
		}
		if !owner {
			return a.Denied
		}
		p.Batch.Approved = true
		x.queueBatch()
	case "pause":
		if p.Status == "paused" {
			return a.Conflict
		}
		p.Prior, p.Status = p.Status, "paused"
	case "resume":
		if p.Status != "paused" {
			return a.Conflict
		}
		p.Status, p.Prior = p.Prior, ""
	case "cancel":
		p.Status, p.Wait = "cancelled", ""
	case "retry":
		if p.Status != "needs_input" {
			return a.Conflict
		}
		committed := false
		for _, v := range p.Batch.Items {
			if v.Receipt != nil {
				committed = true
			}
		}
		if !committed && p.Wait == "requirements_changed" {
			p.Batch = nil
			return x.retryPlanning(in.Reason)
		}
		x.queueBatch()
	default:
		return a.Conflict
	}
	p.Generation++
	return x.event("", in.Action, nil, in.Reason)
}

func (x *runner) holdBatch(reason string, fields []string) error {
	p := &x.run.Progress
	p.Status, p.Wait = "needs_input", reason
	return x.event(x.plan.Steps[p.Position].ID, "reconcile_required", nil, map[string]any{"fields": fields, "items": p.Batch.Items})
}

// The planning shortlist is intentionally bounded. Resolve exact title
// collisions across the whole visible project again under the project lock.
func (x *runner) exactMatch(title string) (uuid.UUID, error) {
	var id uuid.UUID
	err := x.q.db.QueryRow(x.ctx, BoardView+`SELECT w.id FROM ticket_work w
 LEFT JOIN edits e ON e.ticket_id=w.id
 LEFT JOIN owner_captures c ON (c.workspace_id,c.project_id,c.id)=(w.workspace_id,w.project_id,w.id)
 LEFT JOIN workspace_evidence l ON l.workspace_id=w.workspace_id AND l.collection='tickets' AND l.source_id=w.id::text AND l.record->>'project_id'=w.project_id::text
 WHERE w.workspace_id=$1 AND w.project_id=$2 AND w.id<>$3
 AND NOT coalesce((e.ticket->>'board_archive')::boolean,false)
 AND NOT coalesce((l.record->>'archived')::boolean,false)
 AND lower(regexp_replace(btrim(coalesce(e.ticket->>'title',c.title,l.record->>'title')),'[[:space:]]+',' ','g'))=lower($4) ORDER BY w.id LIMIT 1`, x.Workspace, x.Project, x.run.Ticket, strings.Join(strings.Fields(title), " ")).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, nil
	}
	return id, err
}

func (x *runner) batchStep() error {
	p := &x.run.Progress
	b := p.Batch
	policy := x.plan.Projects[x.Project.String()]
	if b == nil || !b.Approved || policy.Mode != b.Mode || len(b.Items) > policy.MaxChildren || len(b.Items) != len(p.Planning.Plan.Items) || p.Position < 4 || p.Position > 5 {
		return a.Denied
	}
	s := x.plan.Steps[p.Position]
	if err := x.Check(x.ctx, x.q, x.run, s.Kind); err != nil {
		return err
	}
	fields, current, err := x.differences()
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, a.Fault("parent_unavailable")) {
		return x.holdBatch("parent_unavailable", nil)
	}
	if err != nil {
		return err
	}
	if len(fields) > 0 {
		return x.holdBatch("requirements_changed", fields)
	}
	if current.Input != p.Input {
		if err = x.event(s.ID, "unrelated_change", nil, map[string]any{"before": p.Input, "after": current.Input, "reason": "planning inputs unchanged"}); err != nil {
			return err
		}
	}
	p.Input, p.Snapshot = current.Input, current.Snapshot
	if err = x.q.AutomationLabel(x.ctx, x.Workspace, x.Project, p.Parameters.Label); err != nil {
		var invalid InvalidDefinition
		if errors.As(err, &invalid) {
			return x.holdBatch("missing_label", nil)
		}
		return err
	}
	if p.Position == 5 {
		if err = x.label(s.ID); err != nil {
			return err
		}
		p.Position++
		if x.plan.Notifies() {
			p.Status, p.Wait = "running", ""
			if x.Device != uuid.Nil {
				p.Status, p.Wait = "waiting_device", "next_step"
			}
			return nil
		}
		p.Status, p.Wait = "succeeded", ""
		return x.event("", "succeeded", nil, nil)
	}
	// Check the whole uncommitted suffix before writing any one row.
	for i, item := range b.Items {
		if item.Status != "pending" {
			continue
		}
		found, err := x.exactMatch(p.Planning.Plan.Items[i].Title)
		if err != nil {
			return err
		}
		if found != uuid.Nil {
			b.Items[i].Ticket, b.Items[i].Status = found, "skipped"
		}
	}
	for i := range b.Items {
		item := &b.Items[i]
		if item.Status != "pending" {
			continue
		}
		v := p.Planning.Plan.Items[i]
		e := BoardEdit{Project: x.Project, ID: item.Ticket, Version: 1, Create: true, Move: true, Parent: &x.run.Ticket, Request: item.Key, Title: v.Title, Description: v.Title, Tags: []string{}, Plan: &BoardPlan{Type: "general", Criteria: v.Acceptance}}
		if !e.Valid() {
			return a.Invalid
		}
		receipt, err := x.q.commitRunEdit(x.ctx, x.RunAccess, e, x.run.ID)
		if err != nil {
			return err
		}
		item.Status, item.Receipt = "created", &receipt
		if err = x.event(s.ID+"/"+item.Key.String(), "child_created", &receipt, item); err != nil {
			return err
		}
		break
	}
	complete := true
	for _, item := range b.Items {
		if item.Status == "pending" {
			complete = false
		}
	}
	if complete {
		if err = x.event(s.ID, "batch_created", nil, b.Items); err != nil {
			return err
		}
		p.Position++
	}
	x.queueBatch()
	return nil
}
