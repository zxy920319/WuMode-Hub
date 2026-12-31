package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
	"slices"
	"strings"
	"time"
)

var continuousUntil = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)

type AutomationGrant struct {
	Device     uuid.UUID `json:"device_id"`
	Provider   string    `json:"provider"`
	Model      string    `json:"model"`
	Fields     []string  `json:"fields"`
	Actions    []string  `json:"actions"`
	Continuous bool      `json:"continuous"`
	Until      time.Time `json:"until"`
	Enabled    *bool     `json:"enabled"`
	Transfer   bool      `json:"transfer"`
}

func (g AutomationGrant) permits(plan a.Snapshot) bool {
	if g.Provider != "local" || strings.TrimSpace(g.Model) == "" || len(g.Model) > 160 || !g.Until.After(time.Now()) || len(g.Actions) > 12 || len(g.Fields) > 12 {
		return false
	}
	for _, f := range g.Fields {
		switch f {
		case "title", "description", "prompt", "requirements", "relations", "instructions", "candidates", "outcomes":
		default:
			return false
		}
	}
	for _, action := range g.Actions {
		switch action {
		case "load", "analyze", "label", "lookup", "plan", "create", "summary", "notify":
		default:
			return false
		}
	}
	if plan.Notifies() && !slices.Contains(g.Fields, "outcomes") {
		return false
	}
	if plan.Planning() {
		for _, f := range []string{"description", "requirements", "relations", "instructions", "candidates"} {
			if !slices.Contains(g.Fields, f) {
				return false
			}
		}
	}
	for _, s := range plan.Steps {
		if !slices.Contains(g.Actions, s.Kind) {
			return false
		}
		if s.Kind == "analyze" && (!slices.Contains(g.Fields, "prompt") || !slices.Contains(g.Fields, "title")) {
			return false
		}
	}
	return true
}

// One policy per project and immutable revision. Never union permissions.
func (q *Queries) SetGrant(ctx context.Context, cmd Command, in DefinitionRequest, g AutomationGrant) (Reply, []Message, error) {
	w, p := cmd.WorkspaceID, cmd.ProjectID
	var plan a.Snapshot
	if cmd.SessionID != nil || g.Enabled == nil || in.Version < 0 {
		return Reply{}, nil, ErrInvalidCommand
	}
	if err := q.LockTicketProject(ctx, w, p, true); err != nil {
		return Reply{}, nil, err
	}
	err := q.db.QueryRow(ctx, `SELECT snapshot FROM automation_revisions v JOIN actors a ON a.workspace_id=v.workspace_id AND a.id=$4 AND a.role='owner' AND NOT a.disabled
 WHERE v.workspace_id=$1 AND v.definition_id=$2 AND v.id=$3`, w, in.ID, in.Revision, cmd.ActorID).Scan(&plan)
	if err != nil {
		return Reply{}, nil, err
	}
	var writer, old uuid.UUID
	var version int64
	err = q.db.QueryRow(ctx, "SELECT version,writer,device_id FROM automation_grants WHERE workspace_id=$1 AND project_id=$2 AND definition_id=$3 AND revision_id=$4 FOR UPDATE", w, p, in.ID, in.Revision).Scan(&version, &writer, &old)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Reply{}, nil, err
	}
	if version != in.Version {
		return Reply{}, nil, pgx.ErrNoRows
	}
	if !*g.Enabled {
		if version == 0 || g.Device != old {
			return Reply{}, nil, ErrInvalidCommand
		}
		_, err = q.db.Exec(ctx, "UPDATE automation_grants SET version=version+1,enabled=false WHERE workspace_id=$1 AND project_id=$2 AND definition_id=$3 AND revision_id=$4", w, p, in.ID, in.Revision)
	} else {
		if g.Continuous {
			if !g.Until.IsZero() && !g.Until.Equal(continuousUntil) {
				return Reply{}, nil, ErrInvalidCommand
			}
			g.Until = continuousUntil
		}
		if plan.Projects[p.String()].OnLabel == "" || !g.permits(plan) || g.Device == uuid.Nil || old != uuid.Nil && old != g.Device && !g.Transfer {
			return Reply{}, nil, ErrInvalidCommand
		}
		if version == 0 {
			writer = uuid.New()
			if _, err = q.CreateActor(ctx, CreateActorParams{WorkspaceID: w, ID: writer, Role: "agent"}); err != nil {
				return Reply{}, nil, err
			}
		}
		err = q.db.QueryRow(ctx, `INSERT INTO automation_grants AS g(workspace_id,project_id,definition_id,revision_id,version,writer,owner_id,device_id,policy,enabled,until_at)
 SELECT $1,$2,$3,$4,1,$5,$6,$7,$8,true,$9 FROM assistant_devices WHERE workspace_id=$1 AND project_id=$2 AND device_id=$7 AND revoked_at IS NULL
 ON CONFLICT(workspace_id,project_id,definition_id,revision_id) DO UPDATE SET version=g.version+1,owner_id=excluded.owner_id,device_id=excluded.device_id,policy=excluded.policy,enabled=true,until_at=excluded.until_at RETURNING writer`, w, p, in.ID, in.Revision, writer, cmd.ActorID, g.Device, g, g.Until).Scan(&writer)
	}
	if err != nil {
		return Reply{}, nil, err
	}
	// A grant never silently releases an older backlog. Transfer is explicit.
	ids, err := QueryRows(ctx, q.db, pgx.RowTo[uuid.UUID], `SELECT r.id FROM automation_runs r JOIN automation_matches m ON (m.workspace_id,m.project_id,m.run_id)=(r.workspace_id,r.project_id,r.id)
 WHERE r.workspace_id=$1 AND r.project_id=$2 AND r.definition_id=$3 AND r.revision_id=$4 AND r.progress->>'status' NOT IN ('succeeded','cancelled','failed','plan_ready') FOR UPDATE OF r`, w, p, in.ID, in.Revision)
	if err != nil {
		return Reply{}, nil, err
	}
	for _, id := range ids {
		x := runner{q: q, ctx: ctx, RunAccess: RunAccess{Workspace: w, Project: p, Actor: cmd.ActorID, Check: func(context.Context, *Queries, a.Run, string) error { return nil }}}
		if err = x.load(id, "grant"); err != nil {
			return Reply{}, nil, err
		}
		pr := &x.run.Progress
		pr.Assignment = nil
		pr.DeviceLease = uuid.Nil
		pr.Generation++
		pr.Grant = 0
		reason := "grant_revoked"
		if *g.Enabled {
			reason = "transfer_required"
		}
		if pr.Status == "waiting_ai" || pr.Status == "waiting_device" || pr.Status == "waiting_grant" {
			pr.Status = "waiting_grant"
			pr.Wait = reason
		}
		if *g.Enabled && g.Transfer {
			reason = "transfer"
			if err = x.route(); err != nil {
				return Reply{}, nil, err
			}
		}
		if err = x.event("", reason, nil, map[string]any{"device_id": g.Device, "version": version + 1, "owner_id": cmd.ActorID}); err != nil {
			return Reply{}, nil, err
		}
		if err = x.saveProgress(); err != nil {
			return Reply{}, nil, err
		}
	}
	body, _ := json.Marshal(map[string]any{"version": version + 1, "writer": writer, "device_id": g.Device, "enabled": *g.Enabled, "affected": len(ids)})
	return Reply{Status: 200, Body: body}, nil, nil
}

func (x *runner) route() error {
	p := &x.run.Progress
	var grant int64
	var device, owner, writer uuid.UUID
	err := x.q.db.QueryRow(x.ctx, `SELECT version,device_id,owner_id,writer FROM automation_grants WHERE workspace_id=$1 AND project_id=$2 AND definition_id=$3 AND revision_id=$4 AND enabled AND until_at>clock_timestamp() FOR SHARE`, x.Workspace, x.Project, x.run.Definition, x.run.Revision).Scan(&grant, &device, &owner, &writer)
	if errors.Is(err, pgx.ErrNoRows) {
		p.Wait = "grant_required"
		return nil
	}
	if err != nil {
		return err
	}
	p.Grant, p.Device = grant, device
	if p.Status == "waiting_grant" {
		p.Status = "waiting_device"
		p.Wait = "awaiting_authorized_device"
	}
	return x.event("", "authorized", nil, map[string]any{"grant_version": grant, "owner_id": owner, "writer": writer, "device_id": device})
}

func (x *runner) executor() a.Executor {
	if x.Session != nil {
		return a.Executor{Kind: "caller", ID: *x.Session}
	}
	return a.Executor{Kind: "assistant", ID: x.Device}
}
