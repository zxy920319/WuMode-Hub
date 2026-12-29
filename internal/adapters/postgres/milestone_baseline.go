package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
	"github.com/zxy920319/WuMode-Hub/internal/milestonegit"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Only milestone trees need the new relation. Historical parent backfill
// replays ordinary contexts against schemas predating milestone_baselines.
func (q *Queries) inheritMilestoneBranch(ctx context.Context, t RemoteContextParams, current *RemoteContextRow) error {
	var r Requirements
	if err := json.Unmarshal([]byte(current.CanonicalJson), &r); err != nil {
		return err
	}
	if r.Milestone == nil || r.Ticket.Type != "code" || r.Ticket.Target != "" {
		return nil
	}
	// A submitted child may remain in_progress after releasing its run.
	// Only a live execution pins the original target.
	var branch string
	err := q.db.QueryRow(ctx, `SELECT coalesce(
	 (SELECT workspace_report->>'target_branch' FROM executions
	  WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3 AND state='active' ORDER BY started_at DESC LIMIT 1),
	 (SELECT body->>'branch' FROM milestone_baselines
	  WHERE workspace_id=$1 AND project_id=$2 AND milestone_id=$4 ORDER BY revision DESC LIMIT 1),'')`,
		t.WorkspaceID, t.ProjectID, t.ID, r.Milestone.ID).Scan(&branch)
	if err != nil {
		return err
	}
	if branch == "" {
		return nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(current.CanonicalJson), &fields); err != nil {
		return err
	}
	fields["inherited_target"], _ = json.Marshal(branch)
	data, err := json.Marshal(fields)
	current.CanonicalJson = string(data)
	return err
}

type MilestoneBaseline struct {
	milestonegit.Repository
	Additional      []milestonegit.Repository `json:"additional,omitempty"`
	Requirements    string                    `json:"requirements"`
	Contract        string                    `json:"contract"`
	Verification    string                    `json:"verification"`
	Environment     string                    `json:"environment"`
	Gaps            []string                  `json:"gaps"`
	MilestoneID     uuid.UUID                 `json:"milestone_id"`
	TaskVersion     int64                     `json:"task_version"`
	BindingRevision uint64                    `json:"binding_revision,omitempty"`
}

type MilestoneScope struct {
	GoalSource    uuid.UUID `json:"goal_source"`
	GoalAvailable bool      `json:"goal_available"`
	ID            uuid.UUID `json:"ticket_id"`
	Parent        uuid.UUID `json:"parent_id"`
	Version       int64     `json:"task_version"`
}

func (q *Queries) MilestoneBaseline(ctx context.Context, w, p, id uuid.UUID) (MilestoneBaseline, int64, error) {
	var b MilestoneBaseline
	var revision int64
	err := q.db.QueryRow(ctx, `SELECT body,revision FROM milestone_baselines WHERE workspace_id=$1 AND project_id=$2 AND milestone_id=$3 ORDER BY revision DESC LIMIT 1`, w, p, id).Scan(&b, &revision)
	return b, revision, err
}

func (q *Queries) ReadMilestoneBaseline(ctx context.Context, w, p, id uuid.UUID) (json.RawMessage, int64, error) {
	current, err := q.LiveContext(ctx, RemoteContextParams{WorkspaceID: w, ProjectID: p, ID: id})
	if err != nil {
		return nil, 0, err
	}
	var r Requirements
	if err = json.Unmarshal([]byte(current.CanonicalJson), &r); err != nil {
		return nil, 0, err
	}
	if r.Milestone == nil {
		return nil, 0, pgx.ErrNoRows
	}
	b, v, err := q.MilestoneBaseline(ctx, w, p, r.Milestone.ID)
	if err != nil {
		return nil, 0, err
	}
	raw, err := json.Marshal(b)
	return raw, v, err
}

// ManageProject holds the project lock. Only the addressed milestone can append
// a revision. Children resolve their nearest owner through live context.
func (q *Queries) setMilestoneBaseline(ctx context.Context, c Command, in remote.Request) (Reply, []Message, error) {
	w, p, id := c.WorkspaceID, c.ProjectID, in.Object
	current, err := q.LiveContext(ctx, RemoteContextParams{WorkspaceID: w, ProjectID: p, ID: id})
	if err != nil {
		return Reply{}, nil, err
	}
	if current.SnapshotID != in.Snapshot || current.State == "done" {
		return Reply{}, nil, pgx.ErrNoRows
	}
	var r Requirements
	var b MilestoneBaseline
	if json.Unmarshal([]byte(current.CanonicalJson), &r) != nil || r.Milestone == nil || r.Milestone.ID != id || json.Unmarshal(in.Task, &b) != nil || b.Gaps == nil {
		return Reply{}, nil, ErrInvalidCommand
	}
	for _, field := range []string{b.Requirements, b.Contract, b.Verification, b.Environment} {
		if strings.TrimSpace(field) == "" {
			return Reply{}, nil, ErrInvalidCommand
		}
	}
	b.MilestoneID, b.TaskVersion, b.BindingRevision = id, r.Milestone.Version, 0
	if b.Repository != (milestonegit.Repository{}) || len(b.Additional) > 0 {
		if err = q.validateRepositories(ctx, w, p, r.Milestone.Parent, &b); err != nil {
			return Reply{}, nil, err
		}
	}
	var v int64
	err = q.db.QueryRow(ctx, `INSERT INTO milestone_baselines(workspace_id,project_id,milestone_id,revision,snapshot_id,session_id,body)
 SELECT $1,$2,$3,$4::bigint+1,$5,$6,$7 WHERE $4=coalesce((SELECT max(revision) FROM milestone_baselines WHERE workspace_id=$1 AND project_id=$2 AND milestone_id=$3),0) RETURNING revision`, w, p, id, in.Version, in.Snapshot, *c.SessionID, b).Scan(&v)
	if err != nil {
		return Reply{}, nil, err
	}
	data, err := json.Marshal(b)
	if err != nil {
		return Reply{}, nil, err
	}
	raw, err := json.Marshal(remote.Response{Session: *c.SessionID, Version: v, State: in.Kind, Context: data})
	return Reply{Status: 200, Body: raw}, nil, err
}

func (q *Queries) validateRepositories(ctx context.Context, w, p, parent uuid.UUID, b *MilestoneBaseline) error {
	binding, err := q.CurrentBinding(ctx, w, p)
	if errors.Is(err, repository.ErrUnbound) {
		return ErrInvalidCommand
	}
	if err != nil {
		return err
	}
	b.BindingRevision = binding.Revision
	if !b.Valid() || b.GitHubID != binding.Remote.ID || b.Repository.Repository != binding.Remote.FullName {
		return ErrInvalidCommand
	}
	targets := map[int64]string{b.GitHubID: "main"}
	if len(b.Additional) > 0 {
		ledger, err := q.Fulfillment(ctx, w, p)
		if err != nil {
			return err
		}
		plan := ledger.Plans[b.MilestoneID.String()]
		for _, repo := range b.Additional {
			if !repo.Valid() || targets[repo.GitHubID] != "" || plan.Abandoned {
				return ErrInvalidCommand
			}
			for _, u := range plan.Units {
				if u.Target.Repository == repo.GitHubID && u.Target.FullName == repo.Repository && u.Target.PublicPR == "" {
					targets[repo.GitHubID] = "main"
					break
				}
			}
			if targets[repo.GitHubID] == "" {
				return ErrInvalidCommand
			}
		}
	}
	if parent != uuid.Nil {
		outer, _, err := q.MilestoneBaseline(ctx, w, p, parent)
		if err != nil {
			return err
		}
		targets = map[int64]string{outer.GitHubID: outer.Branch}
		for _, extra := range outer.Additional {
			targets[extra.GitHubID] = extra.Branch
		}
	}
	for _, repo := range append([]milestonegit.Repository{b.Repository}, b.Additional...) {
		if targets[repo.GitHubID] != repo.TargetBranch {
			return ErrInvalidCommand
		}
		var occupied bool
		err = q.db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM milestone_baselines m, LATERAL jsonb_array_elements(jsonb_build_array(m.body)||coalesce(m.body->'additional','[]')) r
 WHERE m.workspace_id=$1 AND m.project_id=$2 AND m.milestone_id<>$3 AND (r->>'github_id')::bigint=$4 AND r->>'branch'=$5)`, w, p, b.MilestoneID, repo.GitHubID, repo.Branch).Scan(&occupied)
		if err != nil {
			return err
		}
		if occupied {
			return pgx.ErrNoRows
		}
	}
	return nil
}

func (q *Queries) CheckMilestoneCheckout(ctx context.Context, t RemoteContextParams, r Requirements, binding repository.Binding, raw json.RawMessage) error {
	var report struct {
		ID         uuid.UUID `json:"milestone_id"`
		Revision   int64     `json:"baseline_revision"`
		Protection string    `json:"protection"`
		RulesHash  string    `json:"rules_hash"`
		Head       string    `json:"integration_head"`
		Base       string    `json:"base_commit"`
		Target     string    `json:"target_branch"`
		Checkout   string    `json:"checkout"`
	}
	if json.Unmarshal(raw, &report) != nil {
		return ErrInvalidCommand
	}
	if _, err := q.db.Exec(ctx, "SELECT id FROM projects WHERE workspace_id=$1 AND id=$2 FOR UPDATE", t.WorkspaceID, t.ProjectID); err != nil {
		return err
	}
	b, v, err := q.MilestoneBaseline(ctx, t.WorkspaceID, t.ProjectID, r.Milestone.ID)
	if err != nil {
		return err
	}
	if b.GitHubID != binding.Remote.ID || b.BindingRevision != binding.Revision || b.TaskVersion != r.Milestone.Version ||
		report.ID != b.MilestoneID || report.Revision != v || report.Target != b.Branch || report.Protection != b.Protection || report.RulesHash != b.RulesHash || report.Base != report.Head {
		return ErrInvalidCommand
	}
	var occupied bool
	err = q.db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM executions WHERE workspace_id=$1 AND project_id=$2 AND ticket_id<>$3 AND state IN ('active','blocked')
 AND (workspace_report->>'branch'=$4 OR lower(replace(workspace_report->>'checkout',chr(92),'/'))=lower(replace($5,chr(92),'/'))))`, t.WorkspaceID, t.ProjectID, t.ID, r.Ticket.Branch, report.Checkout).Scan(&occupied)
	if err != nil {
		return err
	}
	if occupied {
		return pgx.ErrNoRows
	}
	return nil
}
