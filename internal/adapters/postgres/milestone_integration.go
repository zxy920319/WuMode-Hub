package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/milestonegit"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"strings"
)

// Rebuild the verification input under the same project lock on both passes.
// The provider call happens between transactions, never with a lock held.
type IntegrationCheck struct {
	milestonegit.Integration
	Repo       milestonegit.Repository `json:"repo"`
	Source     string                  `json:"source"`
	WorkBranch string                  `json:"work_branch"`
	Base       string                  `json:"base"`
}

func (q *Queries) IntegrateMilestone(ctx context.Context, c Command, in remote.Request, verify func(IntegrationCheck) error) (Reply, []Message, error) {
	a := RemoteContextParams{WorkspaceID: c.WorkspaceID, ProjectID: c.ProjectID, ID: in.Ticket}
	if err := q.LockTicketProject(ctx, c.WorkspaceID, c.ProjectID, true); err != nil {
		return Reply{}, nil, err
	}
	view, err := q.MilestoneResults(ctx, a)
	if err != nil {
		return Reply{}, nil, err
	}
	r := view.Current
	var i milestonegit.Integration
	if json.Unmarshal(in.Task, &i) != nil || i.PR < 0 || !handoffSHA.MatchString(i.Before) || !handoffSHA.MatchString(i.After) || i.Before == i.After {
		return Reply{}, nil, ErrInvalidCommand
	}
	if r == nil || r.ID != i.ResultID || r.Version != in.Version || in.Snapshot != r.Snapshot || r.ResultCommit == "" {
		return Reply{}, nil, pgx.ErrNoRows
	}
	b, rev, err := q.MilestoneBaseline(ctx, a.WorkspaceID, a.ProjectID, r.Milestone)
	if err != nil {
		return Reply{}, nil, err
	}
	binding, err := q.CurrentBinding(ctx, a.WorkspaceID, a.ProjectID)
	if err != nil {
		return Reply{}, nil, err
	}
	if i.Revision != rev || !b.Valid() || b.BindingRevision != binding.Revision || b.GitHubID != binding.Remote.ID || r.Repository != b.GitHubID || r.Target != b.Branch || !strings.EqualFold(b.Repository.Repository, binding.Remote.FullName) {
		return Reply{}, nil, DeliveryGap("review integration binding and baseline")
	}
	if b.Protection == "pr" && i.PR == 0 {
		return Reply{}, nil, DeliveryGap("protected integration branch requires a merged PR")
	}
	proof := IntegrationCheck{i, b.Repository, r.ResultCommit, r.Branch, r.BaseCommit}
	if prior := view.Integration; prior != nil {
		if *prior != proof {
			return Reply{}, nil, pgx.ErrNoRows
		}
	} else {
		if err = verify(proof); err != nil {
			return Reply{}, nil, err
		}
		_, err = q.db.Exec(ctx, `INSERT INTO milestone_integrations(workspace_id,project_id,result_id,revision,session_id,body) VALUES($1,$2,$3,$4,$5,$6)`, a.WorkspaceID, a.ProjectID, r.ID, rev, *c.SessionID, proof)
		if err != nil {
			return Reply{}, nil, err
		}
	}
	// Internal integration satisfies the default code gate. A separately
	// required delivery may still be pending; keep the verified integration.
	closed := view.Completed
	if !closed {
		err = q.completeHandoff(ctx, a, r, &proof)
		closed = err == nil
		var gap DeliveryGap
		if err != nil && !errors.As(err, &gap) {
			return Reply{}, nil, err
		}
	}
	body, err := json.Marshal(proof)
	if err != nil {
		return Reply{}, nil, err
	}
	state, version := "integrated", r.Version
	if closed {
		state, version = "done", r.Version+1
	}
	raw, err := json.Marshal(remote.Response{Session: *c.SessionID, Version: version, State: state, Context: body})
	return Reply{Status: 200, Body: raw}, nil, err
}
