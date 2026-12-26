package postgres

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
)

func (x *runner) submitSummary(data json.RawMessage) error {
	p := &x.run.Progress
	if !x.plan.Notifies() || p.Batch == nil {
		return a.Denied
	}
	if err := x.Check(x.ctx, x.q, x.run, "notify"); err != nil {
		return err
	}
	n, err := p.Batch.Summarize(data, x.Project, x.plan.Projects[x.Project.String()].Channel)
	if err != nil {
		return err
	}
	if !time.Now().Before(p.Assignment.Expires) {
		return a.Stale
	}
	if err = x.event(p.Assignment.ID, "summary", nil, n.Summary); err != nil {
		return err
	}
	p.Assignment = nil
	p.Notice = n
	p.Position++
	p.Status, p.Wait = "queued", "notification_queued"
	return x.event(x.plan.Steps[7].ID, "queued", nil, n.Key)
}

// The receiver is selected from trusted configuration, never a request URL.
type NoticeReceiver interface {
	Allows(uuid.UUID, string) bool
	Exchange(context.Context, a.Notice, bool) (string, string)
}

// DeliverNotice commits the uncertain state BEFORE network I/O. Only the
// transaction changing queued to uncertain gets a one-time POST right.
// All later attempts, including crash recovery, are receipt lookups.
func DeliverNotice(ctx context.Context, pool *pgxpool.Pool, access RunAccess, device *DeviceCall, id uuid.UUID, receiver NoticeReceiver) (a.Receipt, error) {
	var out a.Receipt
	var payload a.Notice
	var send, exchange bool
	var state, receipt string
	phase := func(finish bool) error {
		return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			x := runner{q: New(tx), ctx: ctx, RunAccess: access}
			if err := x.q.LockTicketProject(ctx, x.Workspace, x.Project, true); err != nil {
				return err
			}
			if device != nil {
				if access.Workspace != device.Workspace || access.Project != device.Project {
					return a.Denied
				}
				var policy AutomationGrant
				var model string
				if err := x.bindDevice(*device, &policy, &model); err != nil {
					return err
				}
			}
			if x.Check == nil {
				return a.Denied
			}
			if err := x.load(id, "delivery"); err != nil {
				return err
			}
			p := &x.run.Progress
			n := p.Notice
			if n == nil || !x.plan.Notifies() || n.Channel != x.plan.Projects[x.Project.String()].Channel {
				return a.Conflict
			}
			out = a.Receipt{ID: id, Cursor: p.Cursor, Status: p.Status}
			if n.State == "confirmed" || p.Status == "cancelled" && n.State == "queued" {
				return nil
			}
			if receiver == nil || !receiver.Allows(x.Project, n.Channel) {
				return a.Fault("channel_unavailable")
			}
			if !finish {
				payload = *n
				exchange = true
				send = n.State == "queued"
				if !send {
					return nil
				}
				n.State = "uncertain"
				p.Status, p.Wait = "uncertain", "check_receipt"
			} else {
				if payload.Key != n.Key {
					return a.Conflict
				}
				if state != "confirmed" && state != "accepted" {
					return nil
				}
				if n.State == state {
					return nil
				}
				n.State, n.Receipt = state, receipt
				if p.Status != "cancelled" {
					p.Status, p.Wait = "accepted", "check_receipt"
					if state == "confirmed" {
						p.Status, p.Wait = "succeeded", ""
						p.Position = 8
					}
				}
			}
			if err := x.event(x.plan.Steps[7].ID, n.State, nil, map[string]any{"key": n.Key, "receipt": n.Receipt, "channel": n.Channel}); err != nil {
				return err
			}
			out.Cursor, out.Status = p.Cursor, p.Status
			return x.saveProgress()
		})
	}
	if err := phase(false); err != nil || !exchange {
		return out, err
	}
	state, receipt = receiver.Exchange(ctx, payload, send)
	if send && state != "confirmed" && state != "accepted" {
		state, receipt = receiver.Exchange(ctx, payload, false)
	}
	return out, phase(true)
}
