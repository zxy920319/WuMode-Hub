package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
	"slices"
	"time"
)

type DeviceCall struct {
	Workspace, Project, Device, Instance, Lease, Key uuid.UUID
	Generation                                       int64
	Action                                           string
	Request                                          a.Request
}

type DeviceReply struct {
	QueuedNotice uuid.UUID       `json:"-"`
	Context      json.RawMessage `json:"context,omitempty"`
	OutputSchema json.RawMessage `json:"output_schema,omitempty"`
	Idle         bool            `json:"idle,omitempty"`
	Accepted     bool            `json:"accepted,omitempty"`
	Status       string          `json:"status,omitempty"`
	Assignment   *a.Assignment   `json:"assignment,omitempty"`
	Prompt       []a.Prompt      `json:"prompts,omitempty"`
	Title        string          `json:"title,omitempty"`
	Description  string          `json:"description,omitempty"`
}

// The caller must authenticate and lock the paired device in this transaction.
// Device presence alone cannot authorize either access to data or a write.
func (q *Queries) DeviceStep(ctx context.Context, c DeviceCall) (DeviceReply, error) {
	var out DeviceReply
	w, p, d := c.Workspace, c.Project, c.Device
	if c.Key == uuid.Nil || c.Lease == uuid.Nil || c.Instance == uuid.Nil {
		return out, ErrInvalidCommand
	}
	if err := q.LockTicketProject(ctx, w, p, true); err != nil {
		return out, err
	}
	var model string
	var policy AutomationGrant
	x := runner{q: q, ctx: ctx, RunAccess: RunAccess{Workspace: w, Project: p, Device: d, DeviceLease: c.Lease, Lease: 45 * time.Second}}
	if err := x.bindDevice(c, &policy, &model); err != nil {
		return out, err
	}
	req := c.Request
	raw, err := json.Marshal(req)
	if err != nil {
		return out, err
	}
	digest, err := requestDigest(raw)
	if err != nil {
		return out, err
	}
	// A reconnect may have a new device lease. It can observe a committed
	// receipt, but cannot reuse an unfinished step from an older registration.
	var id uuid.UUID
	var same bool
	var generation, grant int64
	var op string
	err = q.db.QueryRow(ctx, `SELECT run_id,digest=$5,op,generation,grant_version FROM automation_device_receipts WHERE workspace_id=$1 AND project_id=$2 AND device_id=$3 AND request_id=$4`, w, p, d, c.Key, digest[:]).Scan(&id, &same, &op, &generation, &grant)
	replay := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	if replay {
		if err = x.load(id, "get"); err != nil {
			return out, err
		}
		if grant != x.run.Progress.Grant {
			return out, a.Denied
		}
		if c.Action == "reconcile" {
			if op != "submit" || id != req.Run {
				return out, a.Conflict
			}
			return DeviceReply{Accepted: true, Status: x.run.Progress.Status}, nil
		}
		if op != c.Action || !same {
			return out, a.Conflict
		}
		if op == "submit" {
			return DeviceReply{Accepted: true, Status: x.run.Progress.Status}, nil
		}
	} else if c.Action == "claim" {
		err = q.db.QueryRow(ctx, `SELECT r.id FROM automation_runs r JOIN automation_grants g ON (g.workspace_id,g.project_id,g.definition_id,g.revision_id)=(r.workspace_id,r.project_id,r.definition_id,r.revision_id)
 WHERE r.workspace_id=$1 AND r.project_id=$2 AND r.session_id IS NULL AND g.device_id=$3 AND g.enabled AND g.until_at>clock_timestamp()
 AND g.version=(r.progress->>'grant_version')::bigint AND g.policy->>'model'=$4 AND (r.progress->>'status'='waiting_device'
 OR (r.progress->>'status'='waiting_ai' AND ((r.progress->'assignment'->>'expires_at')::timestamptz<=clock_timestamp() OR r.progress->>'device_lease'<>$5::uuid::text)))
 ORDER BY r.created_at,r.id LIMIT 1 FOR UPDATE OF r`, w, p, d, model, c.Lease).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			// Recover a committed intent after a process exit, without ever
			// repeating an uncertain send or blocking ordinary prompt jobs.
			err = q.db.QueryRow(ctx, `SELECT r.id FROM automation_runs r JOIN automation_grants g USING(workspace_id,project_id,definition_id,revision_id)
 WHERE r.workspace_id=$1 AND r.project_id=$2 AND r.session_id IS NULL AND g.device_id=$3 AND g.enabled AND g.until_at>clock_timestamp()
 AND g.version=(r.progress->>'grant_version')::bigint AND g.policy->>'model'=$4 AND r.progress->>'status'='queued'
 ORDER BY r.created_at,r.id LIMIT 1`, w, p, d, model).Scan(&out.QueuedNotice)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return out, err
			}
			out.Idle = true
			return out, nil
		}
		if err != nil {
			return out, err
		}
		if err = x.load(id, "claim"); err != nil {
			return out, err
		}
	} else {
		if req.Run == uuid.Nil {
			return out, ErrInvalidCommand
		}
		if err = x.load(req.Run, c.Action); err != nil {
			return out, err
		}
	}
	pr := &x.run.Progress
	if !replay {
		switch c.Action {
		case "claim":
			if pr.Assignment != nil {
				if err = x.event(pr.Assignment.ID, "lease_lost", nil, pr.Generation); err != nil {
					return out, err
				}
				pr.Assignment = nil
				pr.Generation++
			}
			if pr.Batch != nil && pr.Position < 6 {
				if err = x.batchStep(); err != nil {
					return out, err
				}
				break
			}
			_, err = x.input(false)
			if err == nil && x.plan.Planning() {
				err = x.parentAllowed()
			}
			if errors.Is(err, a.Changed) || errors.Is(err, pgx.ErrNoRows) || errors.Is(err, a.Fault("parent_unavailable")) {
				pr.Status = "needs_input"
				pr.Wait = "target_changed"
				if err = x.event("", "target_changed", nil, pr.Input); err != nil {
					return out, err
				}
			} else if err != nil {
				return out, err
			} else {
				pr.Status = "running"
			}
		case "reconcile":
			if pr.Assignment == nil || pr.DeviceLease != c.Lease || !time.Now().Before(pr.Assignment.Expires) {
				return out, a.Stale
			}
			return DeviceReply{Status: pr.Status, Assignment: pr.Assignment}, nil
		case "renew", "submit":
			if pr.DeviceLease != c.Lease || pr.Assignment == nil || req.Submission == nil || req.Action != c.Action {
				return out, a.Stale
			}
			if code := pr.Assignment.Check(time.Now(), x.executor(), *req.Submission); code != "" {
				return out, a.Fault(code)
			}
			if c.Action == "renew" {
				if _, err = x.input(false); err != nil {
					return out, err
				}
				pr.Assignment.Expires = time.Now().UTC().Add(x.Lease)
				if err = x.event(pr.Assignment.ID, "renewed", nil, pr.Assignment.Expires); err != nil {
					return out, err
				}
			} else if err = x.change(req); err != nil {
				return out, err
			}
		default:
			return out, ErrInvalidCommand
		}
		if pr.Status == "running" {
			// Only claim may issue a new assignment. After a successful submit the
			// next AI step goes back to the same device queue.
			x.queueNext = c.Action == "submit"
			if err = x.advance(); err != nil {
				return out, err
			}
		}
		if err = x.Check(ctx, q, x.run, "commit"); err != nil {
			return out, err
		}
		if err = x.saveProgress(); err != nil {
			return out, err
		}
		_, err = q.db.Exec(ctx, `INSERT INTO automation_device_receipts(workspace_id,project_id,device_id,request_id,run_id,digest,op,generation,grant_version) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, w, p, d, c.Key, x.run.ID, digest[:], c.Action, pr.Generation, pr.Grant)
		if err != nil {
			return out, err
		}
	} else if generation != pr.Generation {
		return out, a.Stale
	}
	out.Status = pr.Status
	if c.Action == "submit" {
		out.Accepted = true
		return out, nil
	}
	if pr.Assignment == nil {
		if replay {
			return out, a.Stale
		}
		out.Idle = true
		return out, nil
	}
	if pr.DeviceLease != c.Lease || !time.Now().Before(pr.Assignment.Expires) {
		return out, a.Stale
	}
	out.Assignment = pr.Assignment
	if c.Action == "claim" {
		if pr.Position == 6 && x.plan.Notifies() {
			out.Prompt = x.plan.Sources[pr.Assignment.ID].Prompts
			out.Context = pr.Batch.SummaryInput()
			out.OutputSchema = a.SummarySchema
			return out, nil
		}
		card, err := x.input(false)
		if err != nil {
			return DeviceReply{}, err
		}
		out.Prompt = x.plan.Sources[pr.Assignment.ID].Prompts
		out.Title = card.Title
		if x.plan.Planning() {
			out.Context, out.OutputSchema, err = x.planningInput()
			if err != nil {
				return DeviceReply{}, err
			}
		}
		if slices.Contains(policy.Fields, "description") {
			out.Description = card.Description
		}
	}
	return out, nil
}
func (x *runner) bindDevice(c DeviceCall, policy *AutomationGrant, current *string) error {
	ctx, q, w, p, d := x.ctx, x.q, c.Workspace, c.Project, c.Device
	var model string
	live := func() error {
		err := q.db.QueryRow(ctx, `SELECT model FROM assistant_devices WHERE workspace_id=$1 AND project_id=$2 AND device_id=$3 AND instance_id=$4 AND generation=$5 AND lease_id=$6 AND expires_at>clock_timestamp() AND revoked_at IS NULL AND automation_provider='local' AND model<>'' FOR SHARE`, w, p, d, c.Instance, c.Generation, c.Lease).Scan(&model)
		if errors.Is(err, pgx.ErrNoRows) {
			return a.Denied
		}
		return err
	}
	if err := live(); err != nil {
		return err
	}
	x.Check = func(_ context.Context, _ *Queries, r a.Run, op string) error {
		if err := live(); err != nil {
			return err
		}
		if r.Session != nil || r.Progress.Device != d || r.Progress.Grant == 0 {
			return a.Denied
		}
		err := q.db.QueryRow(ctx, `SELECT g.policy,g.writer FROM automation_grants g JOIN actors a ON a.workspace_id=g.workspace_id AND a.id=g.writer AND NOT a.disabled
 WHERE g.workspace_id=$1 AND g.project_id=$2 AND g.device_id=$3 AND g.definition_id=$4 AND g.revision_id=$5 AND g.version=$6 AND g.enabled AND g.until_at>clock_timestamp() FOR SHARE OF g,a`, w, p, d, r.Definition, r.Revision, r.Progress.Grant).Scan(policy, &x.Actor)
		if errors.Is(err, pgx.ErrNoRows) {
			return a.Denied
		}
		if err != nil {
			return err
		}
		if policy.Model != model || policy.Device != d || !policy.permits(x.plan) {
			return a.Denied
		}
		return nil
	}

	*current = model
	return nil
}
