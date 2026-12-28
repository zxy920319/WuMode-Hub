package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
)

const duplicateRequirement a.Fault = "requirement_already_started"

type labelChange struct {
	ticket  uuid.UUID
	version int64
	initial bool
	added   []string
}

func labelDelta(e BoardEdit, old []string) *labelChange {
	d := labelChange{ticket: e.ID, version: e.Version + 1, initial: e.Create}
	for _, v := range e.Tags {
		if !slices.Contains(old, v) && !slices.Contains(d.added, v) {
			d.added = append(d.added, v)
		}
	}
	if len(d.added) == 0 {
		return nil
	}
	return &d
}

type ruleMatch struct {
	ID, Revision uuid.UUID
	Plan         a.Snapshot
}

// Matching, admission and the durable wait commit with the actual board receipt.
// No delivery worker, model, or timeline scan is needed to recover an event.
func (q *Queries) matchLabels(ctx context.Context, cmd Command, receipt uuid.UUID, d labelChange, parent uuid.UUID) error {
	w, p := cmd.WorkspaceID, cmd.ProjectID
	matches, err := QueryRows(ctx, q.db, pgx.RowToStructByPos[ruleMatch], `SELECT d.id,d.active,v.snapshot FROM automation_definitions d JOIN automation_revisions v
 ON (v.workspace_id,v.definition_id,v.id)=(d.workspace_id,d.id,d.active)
 WHERE d.workspace_id=$1 AND v.snapshot->'projects'->($2::uuid::text)->>'on_label'=ANY($3::text[])
 AND (NOT $4 OR coalesce((v.snapshot->'projects'->($2::uuid::text)->>'on_create')::boolean,false))
 ORDER BY d.id FOR UPDATE OF d`, w, p, d.added, d.initial)
	if err != nil || len(matches) == 0 {
		return err
	}
	root := receipt
	var path []uuid.UUID
	origin := "web"
	if cmd.SessionID != nil {
		origin = "remote"
	}
	if parent != uuid.Nil {
		origin = "automation"
		err = q.db.QueryRow(ctx, `SELECT coalesce(m.root_id,r.id),coalesce(m.path,ARRAY[r.definition_id])
 FROM automation_runs r LEFT JOIN automation_matches m ON (m.workspace_id,m.project_id,m.run_id)=(r.workspace_id,r.project_id,r.id)
 WHERE r.workspace_id=$1 AND r.project_id=$2 AND r.id=$3`, w, p, parent).Scan(&root, &path)
		if err != nil {
			return err
		}
	}
	for _, m := range matches {
		mapping := m.Plan.Projects[p.String()]
		var count, rate int
		err = q.db.QueryRow(ctx, `SELECT (SELECT count(*) FROM automation_matches WHERE workspace_id=$1 AND project_id=$2 AND root_id=$3 AND run_id IS NOT NULL),
 (SELECT count(*) FROM automation_matches WHERE workspace_id=$1 AND project_id=$2 AND definition_id=$4 AND created_at>clock_timestamp()-interval '1 minute' AND run_id IS NOT NULL)`, w, p, root, m.ID).Scan(&count, &rate)
		if err != nil {
			return err
		}
		reason := "matched"
		var run *uuid.UUID
		switch {
		case slices.Contains(path, m.ID):
			reason = "cycle"
		case len(path) >= 8:
			reason = "depth_limit"
		case count >= 16:
			reason = "fanout_limit"
		case rate >= 60:
			reason = "rate_limit"
		default:
			// Use the frozen project mapping, never an interactive override.
			params := a.Parameters{Label: m.Plan.DefaultLabel, Source: "default"}
			if mapping.Label != "" {
				params = a.Parameters{Label: mapping.Label, Source: "project"}
			}
			x := runner{ctx: ctx, q: q, RunAccess: RunAccess{Workspace: w, Project: p, Actor: cmd.ActorID}, plan: m.Plan,
				run: a.Run{ID: uuid.New(), Ticket: d.ticket, Definition: m.ID, Revision: m.Revision, Actor: cmd.ActorID}}
			err = x.insert(params, "waiting_grant")
			switch {
			case errors.Is(err, duplicateRequirement):
				reason = string(duplicateRequirement)
			case errors.Is(err, pgx.ErrNoRows):
				reason = "target_unavailable"
			case err != nil:
				return err
			default:
				run = &x.run.ID
				if err = x.event("", "label_trigger", nil, map[string]any{"receipt_id": receipt, "root_id": root, "parent_run": parent, "label": mapping.OnLabel, "initial": d.initial, "origin": origin, "version": d.version}); err != nil {
					return err
				}
				if err = x.route(); err != nil {
					return err
				}
				if err = x.saveProgress(); err != nil {
					return err
				}
			}
		}
		_, err = q.db.Exec(ctx, `INSERT INTO automation_matches(workspace_id,project_id,ticket_id,receipt_id,actor_id,version,label,origin,definition_id,revision_id,root_id,parent_run,path,decision,run_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,nullif($12::uuid,'00000000-0000-0000-0000-000000000000'),$13,$14,$15)`,
			w, p, d.ticket, receipt, cmd.ActorID, d.version, mapping.OnLabel, origin, m.ID, m.Revision, root, parent, append(path, m.ID), reason, run)
		if err != nil {
			return err
		}
	}
	return nil
}

func (x *runner) saveProgress() error {
	_, err := x.q.db.Exec(x.ctx, "UPDATE automation_runs SET progress=$4 WHERE workspace_id=$1 AND project_id=$2 AND id=$3", x.Workspace, x.Project, x.run.ID, x.run.Progress)
	return err
}

func (q *Queries) TicketMatches(ctx context.Context, w, p, t uuid.UUID, offset int) (json.RawMessage, error) {
	var raw json.RawMessage
	err := q.db.QueryRow(ctx, `SELECT coalesce(json_agg(e),'[]') FROM (SELECT m.* FROM automation_matches m JOIN projects p ON (p.workspace_id,p.id)=(m.workspace_id,m.project_id)
 WHERE m.workspace_id=$1 AND m.project_id=$2 AND m.ticket_id=$3 AND NOT p.archived ORDER BY m.created_at DESC,m.receipt_id,m.definition_id LIMIT 50 OFFSET $4) e`, w, p, t, offset).Scan(&raw)
	return raw, err
}
