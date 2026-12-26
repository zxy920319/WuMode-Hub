package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
)

// RunAccess is constructed by a trusted adapter. Check must lock and
// reauthorize the current principal for this revision, including on replay.
type RunAccess struct {
	Workspace, Project, Actor uuid.UUID
	Session                   *uuid.UUID
	Device, DeviceLease       uuid.UUID
	Lease                     time.Duration
	Check                     func(context.Context, *Queries, a.Run, string) error
}

type runner struct {
	queueNext bool
	RunAccess
	q    *Queries
	ctx  context.Context
	run  a.Run
	plan a.Snapshot
}

func RunAutomation(ctx context.Context, pool *pgxpool.Pool, access RunAccess, key uuid.UUID, in a.Request) (a.Receipt, error) {
	var out a.Receipt
	if key == uuid.Nil || access.Check == nil || access.Lease <= 0 {
		return out, ErrInvalidCommand
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return out, err
	}
	hash, err := requestDigest(raw)
	if err != nil {
		return out, err
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		x := runner{RunAccess: access, ctx: ctx, q: New(tx)}
		// Match board lock ordering, then serialize a run and all its effects.
		if err := x.q.LockTicketProject(ctx, x.Workspace, x.Project, true); err != nil {
			return err
		}
		var previous []byte
		var id uuid.UUID
		err := tx.QueryRow(ctx, `SELECT digest,run_id,receipt FROM automation_commands
 WHERE workspace_id=$1 AND project_id=$2 AND actor_id=$3 AND session_id IS NOT DISTINCT FROM $4::uuid AND operation=$5 AND request_id=$6`, x.Workspace, x.Project, x.Actor, x.Session, in.Action, key).Scan(&previous, &id, &out)
		if err == nil {
			if err = x.load(id, in.Action); err != nil {
				return err
			}
			if !bytes.Equal(previous, hash[:]) {
				return a.Conflict
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if in.Action == "invoke" {
			if err = x.start(in); err != nil {
				return err
			}
		} else {
			if err = x.load(in.Run, in.Action); err != nil {
				return err
			}
			if err = x.change(in); err != nil {
				return err
			}
		}
		if in.Action != "invoke" && x.run.Progress.Status == "running" && x.Session == nil && x.Device == uuid.Nil {
			// A controller can release a step but never impersonate its executor.
			if x.run.Session != nil {
				x.run.Progress.Status = "ready_ai"
				x.run.Progress.Wait = "caller_next"
			} else if x.run.Progress.Grant > 0 {
				x.run.Progress.Status = "waiting_device"
				x.run.Progress.Wait = "next_step"
			} else {
				return a.Denied
			}
		}
		if x.run.Progress.Status == "running" {
			if err = x.advance(); err != nil {
				return err
			}
		}
		r := x.run
		_, err = tx.Exec(ctx, "UPDATE automation_runs SET progress=$4 WHERE workspace_id=$1 AND project_id=$2 AND id=$3", x.Workspace, x.Project, r.ID, r.Progress)
		if err != nil {
			return err
		}
		out = a.Receipt{ID: r.ID, Status: r.Progress.Status, Cursor: r.Progress.Cursor}
		_, err = tx.Exec(ctx, `INSERT INTO automation_commands(workspace_id,project_id,actor_id,session_id,request_id,operation,digest,run_id,receipt)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, x.Workspace, x.Project, x.Actor, x.Session, key, in.Action, hash[:], r.ID, out)
		return err
	})
	if err != nil {
		return a.Receipt{}, err
	}
	return out, nil
}

func (x *runner) start(in a.Request) error {
	if in.Ticket == uuid.Nil || in.Definition == uuid.Nil || in.Run != uuid.Nil || in.Submission != nil {
		return ErrInvalidCommand
	}
	r := &x.run
	*r = a.Run{ID: uuid.New(), Ticket: in.Ticket, Definition: in.Definition, Actor: x.Actor, Session: x.Session}
	err := x.q.db.QueryRow(x.ctx, `SELECT d.active,v.snapshot FROM automation_definitions d JOIN automation_revisions v
 ON (v.workspace_id,v.definition_id,v.id)=(d.workspace_id,d.id,d.active)
 WHERE d.workspace_id=$1 AND d.id=$2 FOR SHARE OF d`, x.Workspace, r.Definition).Scan(&r.Revision, &x.plan)
	if err != nil {
		return err
	}
	if err = x.Check(x.ctx, x.q, *r, "invoke"); err != nil {
		return err
	}
	params, err := x.plan.Resolve(x.Project, in.Label)
	if err != nil {
		return a.Denied
	}
	return x.insert(params, "running")
}
func (x *runner) insert(params a.Parameters, status string) error {
	r := &x.run
	r.Progress = a.Progress{Status: status, Generation: 1, Parameters: params}
	if _, err := x.input(true); err != nil {
		return err
	}
	var requirement int64
	if err := x.q.db.QueryRow(x.ctx, BoardView+"SELECT coalesce((SELECT (ticket->>'automation_requirement')::bigint FROM edits WHERE ticket_id=$3),1)", x.Workspace, x.Project, r.Ticket).Scan(&requirement); err != nil {
		return err
	}
	tag, err := x.q.db.Exec(x.ctx, `INSERT INTO automation_runs(workspace_id,project_id,id,ticket_id,definition_id,revision_id,actor_id,session_id,progress,requirement,exclusive_group)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,nullif($11,'')) ON CONFLICT DO NOTHING`, x.Workspace, x.Project, r.ID, r.Ticket, r.Definition, r.Revision, r.Actor, r.Session, r.Progress, requirement, x.plan.Exclusive)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return duplicateRequirement
	}
	if status != "running" {
		return nil
	}
	return x.event("", "invoke", nil, params)
}

func (x *runner) load(id uuid.UUID, action string) error {
	r := &x.run
	r.ID = id
	err := x.q.db.QueryRow(x.ctx, `SELECT r.ticket_id,r.definition_id,r.revision_id,r.actor_id,r.session_id,r.progress,v.snapshot FROM automation_runs r
 JOIN automation_revisions v ON (v.workspace_id,v.definition_id,v.id)=(r.workspace_id,r.definition_id,r.revision_id)
 WHERE r.workspace_id=$1 AND r.project_id=$2 AND r.id=$3 FOR UPDATE OF r`, x.Workspace, x.Project, id).Scan(&r.Ticket, &r.Definition, &r.Revision, &r.Actor, &r.Session, &r.Progress, &x.plan)
	if err != nil {
		return err
	}
	return x.Check(x.ctx, x.q, *r, action)
}

func (x *runner) event(step, kind string, effect *uuid.UUID, detail any) error {
	x.run.Progress.Cursor++
	if detail == nil {
		detail = struct{}{}
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = x.q.db.Exec(x.ctx, `INSERT INTO automation_events(workspace_id,project_id,run_id,seq,step_id,event,actor_id,effect_id,detail)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, x.Workspace, x.Project, x.run.ID, x.run.Progress.Cursor, step, kind, x.Actor, effect, raw)
	return err
}

func (x *runner) change(in a.Request) error {
	p := &x.run.Progress
	if p.Status == "cancelled" || p.Status == "succeeded" || p.Status == "plan_ready" {
		return a.Stale
	}
	if p.Notice != nil {
		if in.Action != "cancel" || in.Cursor != p.Cursor || strings.TrimSpace(in.Reason) == "" || len(in.Reason) > 512 {
			return a.Conflict
		}
		p.Status, p.Wait = "cancelled", ""
		p.Generation++
		return x.event("", "cancel", nil, in.Reason)
	}
	if p.Batch != nil && p.Position < 6 {
		return x.batchCommand(in)
	}
	if in.Action == "submit" {
		if p.Status != "waiting_ai" || p.Assignment == nil || in.Submission == nil || (x.Session == nil && x.Device == uuid.Nil) {
			return a.Stale
		}
		who := x.executor()
		if code := p.Assignment.Check(time.Now(), who, *in.Submission); code != "" {
			return a.Fault(code)
		}
		if x.plan.Planning() {
			if p.Position == 6 {
				return x.submitSummary(in.Submission.Output)
			}
			return x.submitPlanning(in.Submission.Output)
		}
		value, field := a.Analyze(in.Submission.Output)
		if field != "" {
			return a.Fault("invalid_output." + field)
		}
		if _, err := x.input(false); err != nil {
			return err
		}
		if !time.Now().Before(p.Assignment.Expires) {
			return a.Stale
		}
		if err := x.event(p.Assignment.ID, "analyzed", nil, map[string]any{"ready": *value.Ready, "attempt": p.Attempt, "missing_count": len(value.Missing)}); err != nil {
			return err
		}
		p.Assignment = nil
		if !*value.Ready {
			p.Status = "needs_input"
			return nil
		}
		p.Position++
		p.Status = "running"
		return nil
	}
	if in.Action == "next" {
		if p.Status == "ready_ai" && x.Session != nil {
			p.Status = "running"
			p.Wait = ""
			return nil
		}
		if p.Status != "waiting_ai" || p.Assignment == nil {
			return a.Stale
		}
		if time.Now().Before(p.Assignment.Expires) {
			return nil
		}
		if err := x.event(p.Assignment.ID, "expired", nil, p.Attempt); err != nil {
			return err
		}
		p.Assignment = nil
		p.Generation++
		p.Status = "running"
		return nil
	}
	if in.Cursor != p.Cursor || strings.TrimSpace(in.Reason) == "" || len(in.Reason) > 512 {
		return a.Conflict
	}
	switch in.Action {
	case "supplement":
		if p.Status != "needs_input" || p.Planning == nil || p.Wait != "missing_fields" {
			return a.Conflict
		}
		p.Supplement = in.Reason
		if err := x.event("", "supplement", nil, map[string]any{"input_revision": p.Input}); err != nil {
			return err
		}
		return x.retryPlanning("supplement supplied")
	case "pause":
		if p.Status != "waiting_ai" && p.Status != "waiting_device" && p.Status != "ready_ai" {
			return a.Conflict
		}
		p.Status = "paused"
	case "cancel":
		p.Status = "cancelled"
	case "resume", "retry":
		if in.Action == "resume" && p.Status != "paused" || in.Action == "retry" && p.Status != "needs_input" && p.Status != "waiting_ai" {
			return a.Conflict
		}
		if x.plan.Planning() && p.Position < 6 && in.Action == "retry" {
			return x.retryPlanning(in.Reason)
		}
		if x.run.Session == nil && p.Grant == 0 {
			return a.Denied
		}
		// Never rewind committed effects.
		if _, err := x.input(in.Action == "retry"); err != nil {
			return err
		}
		p.Status = "running"
	default:
		return ErrInvalidCommand
	}
	p.Assignment = nil
	p.Generation++
	return x.event("", in.Action, nil, in.Reason)
}

// The v1 vocabulary has at most 32 local operations, with no external I/O.
// Drain synchronously to a durable wait or terminal state. There is no gap
// between an effect and a later wake-up that could strand a runnable step.
func (x *runner) advance() error {
	p := &x.run.Progress
	for p.Position < len(x.plan.Steps) {
		s := x.plan.Steps[p.Position]
		if err := x.Check(x.ctx, x.q, x.run, s.Kind); err != nil {
			return err
		}
		switch s.Kind {
		case "create":
			return x.batchStep()
		case "load":
			if _, err := x.input(true); err != nil {
				return err
			}
			if x.plan.Planning() {
				if err := x.loadPlanning(s.ID); err != nil {
					return err
				}
				if p.Status != "running" {
					return nil
				}
			}
			if err := x.event(s.ID, "loaded", nil, p.Input); err != nil {
				return err
			}
		case "lookup":
			if err := x.lookup(s.ID); err != nil {
				return err
			}
		case "analyze", "plan", "summary":
			if x.queueNext {
				p.Status = "waiting_device"
				p.Generation++
				p.Wait = "next_step"
				return x.event(s.ID, "queued", nil, p.Generation)
			}
			if x.Session == nil && x.Device == uuid.Nil {
				return a.Denied
			}
			if x.Device != uuid.Nil && p.Attempt >= 8 {
				p.Status = "paused"
				p.Wait = "attempt_limit"
				return x.event(s.ID, "attempt_limit", nil, p.Attempt)
			}
			if _, err := x.input(false); err != nil {
				return err
			}
			p.Attempt++
			p.Assignment = &a.Assignment{Step: a.Step{Run: x.run.ID, ID: s.ID, Attempt: p.Attempt, Lease: uuid.New(), Generation: p.Generation, Input: p.Input}, Holder: x.executor(), Expires: time.Now().UTC().Add(x.Lease)}
			p.Status = "waiting_ai"
			p.DeviceLease = x.DeviceLease
			p.Wait = ""
			return x.event(s.ID, "assigned", nil, p.Assignment)
		case "label":
			// Only ready=true can advance past an analysis in protocol v1.
			if strings.HasPrefix(s.When, "!") {
				if err := x.event(s.ID, "skipped", nil, s.When); err != nil {
					return err
				}
			} else if err := x.label(s.ID); err != nil {
				return err
			}
		default:
			return ErrInvalidCommand
		}
		p.Position++
	}
	p.Status = "succeeded"
	return x.event("", "succeeded", nil, nil)
}

func ReadAutomation(ctx context.Context, pool *pgxpool.Pool, access RunAccess, id uuid.UUID, after int64, inputs bool) (a.View, error) {
	var view a.View
	if access.Check == nil || after < 0 {
		return view, ErrInvalidCommand
	}
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		x := runner{RunAccess: access, ctx: ctx, q: New(tx)}
		if err := x.q.LockTicketProject(ctx, x.Workspace, x.Project, false); err != nil {
			return err
		}
		if err := x.load(id, "get"); err != nil {
			return err
		}
		view.Run = x.run
		view.Steps = x.plan.Steps
		if view.Progress.Grant != 0 && (view.Progress.Status == "waiting_device" || view.Progress.Status == "waiting_ai") {
			var reason string
			err := tx.QueryRow(ctx, `SELECT CASE
 WHEN NOT g.enabled OR g.until_at<=clock_timestamp() OR g.version<>$5 THEN 'renew_grant'
 WHEN d.revoked_at IS NOT NULL OR d.expires_at IS NULL OR d.expires_at<=clock_timestamp() THEN 'device_offline'
 WHEN d.automation_provider<>'local' OR d.model<>g.policy->>'model' THEN 'device_incompatible'
 WHEN $6::uuid<>'00000000-0000-0000-0000-000000000000' AND d.lease_id<>$6 THEN 'device_restarted'
 ELSE '' END FROM automation_grants g JOIN assistant_devices d USING(workspace_id,project_id,device_id)
 WHERE g.workspace_id=$1 AND g.project_id=$2 AND g.definition_id=$3 AND g.revision_id=$4`, access.Workspace, access.Project, x.run.Definition, x.run.Revision, view.Progress.Grant, view.Progress.DeviceLease).Scan(&reason)
			if err != nil {
				return err
			}
			if reason == "" && view.Progress.Assignment != nil && !time.Now().Before(view.Progress.Assignment.Expires) {
				reason = "step_expired"
			}
			if reason != "" {
				view.Progress.Wait = reason
			}
		}
		view.Describe(true, false)
		rows, err := tx.Query(ctx, `SELECT seq,step_id,event,actor_id,effect_id,detail,recorded_at FROM automation_events
 WHERE workspace_id=$1 AND project_id=$2 AND run_id=$3 AND seq>$4 ORDER BY seq LIMIT 200`, access.Workspace, access.Project, id, after)
		if err != nil {
			return err
		}
		view.Events, err = pgx.CollectRows(rows, pgx.RowToStructByPos[a.Event])
		if err != nil {
			return err
		}
		if inputs && x.run.Progress.Assignment != nil {
			if err = x.Check(ctx, x.q, x.run, x.plan.Steps[x.run.Progress.Position].Kind); err != nil {
				return err
			}
			assignment := x.run.Progress.Assignment
			if x.Session == nil || assignment.Holder.ID != *x.Session {
				return a.Denied
			}
			if !time.Now().Before(assignment.Expires) {
				return a.Stale
			}
			if x.run.Progress.Position == 6 && x.plan.Notifies() {
				view.Prompt = x.plan.Sources[assignment.ID].Prompts
				view.Context = x.run.Progress.Batch.SummaryInput()
				view.OutputSchema = a.SummarySchema
				view.Title, view.Description = "", ""
				view.Progress.Planning, view.Progress.Batch, view.Events = nil, nil, nil
				view.Progress.Supplement = ""
				return nil
			}
			card, err := x.input(false)
			if err != nil {
				return err
			}
			view.Prompt = x.plan.Sources[assignment.ID].Prompts
			view.OutputSchema = json.RawMessage(`{"type":"object","required":["ready","missing","reason"],"additionalProperties":false,"properties":{"ready":{"type":"boolean"},"missing":{"type":"array","maxItems":32,"items":{"type":"string","minLength":1}},"reason":{"type":"string","minLength":1}}}`)
			view.Title, view.Description = card.Title, card.Description
			if x.plan.Planning() {
				data, schema, err := x.planningInput()
				if err != nil {
					return err
				}
				view.Context = data
				if schema != nil {
					view.OutputSchema = schema
				}
			}
		}
		return nil
	})
	if err != nil {
		return a.View{}, err
	}
	return view, nil
}
