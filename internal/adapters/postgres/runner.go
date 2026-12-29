package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	f "github.com/zxy920319/WuMode-Hub/internal/core/fulfillment"
)

type RunTarget struct {
	Workspace, Project, Worker                                 uuid.UUID
	Product, Environment, Release, Version, Repository, Branch string
	RepositoryID                                               int64
}
type Probe struct {
	SHA, Digest                         string
	Healthy, Resource, Persisted, Empty bool
}
type Driver func(context.Context, string, f.Release) (Probe, error)

var ErrUnverified = errors.New("release not verified")

func (t RunTarget) matches(l DeliveryLedger) bool {
	r := l.Releases[t.Release]
	return r.Preview != nil && r.Decision == "approved" && r.Product == t.Product && t.Version == r.Version && t.Environment == r.Target.Environment && r.Target.Repository == t.RepositoryID && r.Target.FullName == t.Repository && t.Branch == r.Target.Branch && t.Worker != uuid.Nil && l.ProjectStage != Archived && l.Repository != nil && l.Repository.ID == t.RepositoryID && l.Repository.FullName == t.Repository && l.Repository.Target == t.Branch
}

// Use one dedicated connection for the advisory lock. No transaction stays
// open across an external operation. Losing the connection releases the lock;
// the durable intent forces the next invocation down the read-only probe path.
func RunRelease(ctx context.Context, pool *pgxpool.Pool, t RunTarget, drive Driver) error {
	if drive == nil {
		return ErrInvalidCommand
	}
	lease, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	conn := lease.Hijack()
	defer conn.Close(context.Background())
	var locked bool
	if err = conn.QueryRow(ctx, "SELECT pg_try_advisory_lock(hashtextextended($1,0))", "release:"+t.Workspace.String()+":"+t.Project.String()).Scan(&locked); err != nil || !locked {
		return ErrUnverified
	}
	w, p := t.Workspace, t.Project
	l, err := New(conn).DeliveryView(ctx, w, p)
	if err != nil || !t.matches(l) {
		return ErrInvalidCommand
	}
	r := l.Releases[t.Release]
	if r.Phase == "delivered" {
		return nil
	}
	if !r.Active() {
		return ErrUnverified
	}
	record := func(stage, evidence, next string, digest string) error {
		return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			q := New(tx)
			if err := q.LockTicketProject(ctx, w, p, true); err != nil {
				return err
			}
			view, err := q.DeliveryView(ctx, w, p)
			if err != nil || !t.matches(view) || view.Releases[t.Release].Phase != r.Phase {
				return ErrInvalidCommand
			}
			if stage == "activate" || stage == "build" {
				if err = view.checkPreview(f.Change{Action: "decision", Product: t.Product, Release: t.Release}); err != nil {
					return err
				}
			}
			c := f.Change{Action: "runner", Product: r.Product, Environment: t.Environment, Version: t.Version, Release: t.Release, Stage: stage, Evidence: evidence, Next: next}
			if digest != "" {
				c.Artifacts = []string{digest}
			}
			if stage == "delivered" {
				c.Commits = r.Commits
			}
			now := time.Now().UTC()
			if err = view.Apply(c, false, now); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, "INSERT INTO fulfillment_events(workspace_id,project_id,revision,actor_id,recorded_at,change) VALUES($1,$2,$3,$4,$5,$6)", w, p, view.Revision+1, t.Worker, now, c)
			if err == nil {
				r = view.Releases[t.Release]
			}
			return err
		})
	}
	failed := func(stage, reason, next string) error {
		if r.Phase != stage {
			if err := record(stage, reason, next, ""); err != nil {
				return err
			}
		}
		return ErrUnverified
	}
	healthy := func(v Probe) bool { return v.Healthy && v.Resource && v.Persisted && f.Digest(v.Digest) }
	baseline := func(v Probe) bool {
		return r.Previous == "" && v.Empty && v.SHA == "" && v.Digest == "" || r.Previous != "" && v.SHA == r.Previous && healthy(v)
	}
	reconcile := func() error {
		v, err := drive(ctx, "probe", r)
		if err == nil && healthy(v) && v.SHA == r.Version && v.Digest == r.Digest && (r.Phase == "activate" || r.Phase == "verify" || r.Phase == "unknown") {
			return record("delivered", "verified SHA, artifact, health, resource and persisted configuration", "", "")
		}
		if err == nil && baseline(v) {
			if (r.Phase == "activate" || r.Phase == "verify" || r.Phase == "unknown") && r.Previous != "" {
				return failed("rollback", "prior version verified", "核对旧版本并重新准备")
			}
			return failed("failed", "baseline unchanged after interruption", "重新准备并授权")
		}
		return failed("unknown", "runtime not confirmed", "只读核对，再运行同一批次")
	}
	if r.Phase != "" {
		return reconcile()
	}
	// A missing driver or mismatched git history must leave approval unconsumed.
	v, err := drive(ctx, "preflight", r)
	if err != nil || !baseline(v) {
		return ErrUnverified
	}
	if err = record("build", "authorized scope and baseline checked", "", ""); err != nil {
		return err
	}
	for _, next := range []string{"test", "backup", "transfer", "activate", "verify"} {
		phase := r.Phase
		v, err = drive(ctx, phase, r)
		if err != nil || phase == "build" && !f.Digest(v.Digest) {
			if phase == "activate" {
				return reconcile()
			}
			return failed("failed", phase+" failed", "核对执行环境，重新准备并授权")
		}
		if next == "activate" {
			check, e := drive(ctx, "preflight", r)
			if e != nil || !baseline(check) {
				return failed("unknown", "baseline or git range changed", "请先重新核对目标")
			}
		}
		digest := ""
		if phase == "build" {
			digest = v.Digest
		}
		if err = record(next, phase+" passed", "", digest); err != nil {
			return err
		}
	}
	return reconcile()
}
