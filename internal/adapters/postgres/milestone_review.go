package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"slices"
	"strings"
)

// Expected and observed steps are generic. Roles, devices and content
// comparisons come from the original scenario, not a global test policy.
type GoalScenario struct {
	Criterion   string   `json:"criterion"`
	Environment string   `json:"environment"`
	Version     string   `json:"version"`
	Expected    []string `json:"expected"`
	Observed    []string `json:"observed"`
	Evidence    string   `json:"evidence"`
	Passed      bool     `json:"passed"`
}
type GoalReview struct {
	ResultID       uuid.UUID                    `json:"result_id"`
	Manifest       string                       `json:"manifest"`
	Goal           string                       `json:"goal"`
	Entry          string                       `json:"entry"`
	Scenarios      []GoalScenario               `json:"scenarios"`
	Groups         map[string]map[string]string `json:"groups,omitempty"`
	Issue          string                       `json:"issue,omitempty"`
	Ticket         uuid.UUID                    `json:"ticket_id"`
	Resolution     string                       `json:"resolution,omitempty"`
	Runtime        string                       `json:"runtime,omitempty"`
	Summary        string                       `json:"summary"`
	Evidence       map[string]string            `json:"evidence"`
	Status         string                       `json:"status"`
	Responsibility string                       `json:"responsibility"`
}

func (v GoalReview) validate(p MilestoneProgress, req Requirements) error {
	if !p.Ready || len(p.DeliveryGaps) > 0 || p.Goal == "" || p.Goal != v.Goal || v.Issue != "" || strings.TrimSpace(v.Entry) == "" || len(v.Scenarios) == 0 {
		return DeliveryGap("verify actual goal, scenarios, delivery and entry point")
	}
	if old := p.Review; old != nil && old.Issue != "" {
		if old.Issue == "release" && v.Runtime == "" {
			return DeliveryGap("pending release: verify running version")
		}
		if old.Issue == "ticket" {
			return DeliveryGap("repair original ticket and submit a new version")
		}
		if strings.TrimSpace(v.Resolution) == "" {
			return DeliveryGap("record the missing scenario or integration repair")
		}
	}
	passed := map[string]bool{}
	for _, s := range v.Scenarios {
		if !s.Passed || strings.TrimSpace(s.Environment) == "" || strings.TrimSpace(s.Version) == "" || strings.TrimSpace(s.Evidence) == "" || len(s.Expected) == 0 || !slices.Equal(s.Expected, s.Observed) {
			return DeliveryGap("unconfirmed user scenario: " + s.Criterion)
		}
		for _, step := range s.Expected {
			if strings.TrimSpace(step) == "" {
				return ErrInvalidCommand
			}
		}
		if len(p.Deliveries) > 0 {
			found := false
			for _, d := range p.Deliveries {
				if s.Version == d.Result {
					found = true
				}
			}
			if !found && s.Version != v.Runtime {
				return DeliveryGap("verify scenario on the delivered version")
			}
		}
		passed[s.Criterion] = true
	}
	for _, ac := range req.Ticket.Definition.Acceptance {
		if ac.Required && (!passed[ac.ID] || strings.TrimSpace(v.Evidence[ac.ID]) == "") {
			return DeliveryGap("missing scenario for " + ac.ID)
		}
	}
	return nil
}

func (q *Queries) readReview(ctx context.Context, a RemoteContextParams, p *MilestoneProgress) error {
	rows, err := q.db.Query(ctx, "SELECT body FROM milestone_reviews WHERE workspace_id=$1 AND project_id=$2 AND milestone_id=$3 ORDER BY seq DESC", a.WorkspaceID, a.ProjectID, a.ID)
	if err != nil {
		return err
	}
	history, err := pgx.CollectRows(rows, pgx.RowTo[GoalReview])
	if err != nil {
		return err
	}
	p.History = history
	var report []byte
	var review GoalReview
	err = q.db.QueryRow(ctx, `SELECT body,report FROM milestone_reviews WHERE workspace_id=$1 AND project_id=$2 AND milestone_id=$3 AND version=$4 AND (manifest=$5 OR ($6 AND report IS NOT NULL)) ORDER BY seq DESC LIMIT 1`, a.WorkspaceID, a.ProjectID, a.ID, p.Version, p.Manifest, p.State == "done").Scan(&review, &report)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if len(report) > 0 {
		var saved MilestoneProgress
		if err = json.Unmarshal(report, &saved); err != nil {
			return err
		}
		*p = saved
		p.History = history
	}
	p.Review = &review
	if review.Issue == "ticket" {
		p.Ready = false
		for i := range p.Items {
			if p.Items[i].Ticket == review.Ticket {
				p.Items[i].Status = "repair"
				p.Items[i].Responsibility = "contributor"
				p.Gaps = append(p.Gaps, p.Items[i].Key+":repair")
			}
		}
	}
	return nil
}

func (q *Queries) saveReview(ctx context.Context, c Command, p MilestoneProgress, v GoalReview, closed bool) error {
	var report any
	if closed {
		p.Version++
		p.State = "done"
		p.Ready = false
		p.Review = nil
		p.History = nil
		for i := range p.Items {
			p.Items[i].State = "done"
			p.Items[i].Status = "completed"
		}
		report = p
	}
	_, err := q.db.Exec(ctx, `INSERT INTO milestone_reviews(workspace_id,project_id,milestone_id,manifest,version,session_id,body,report) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, c.WorkspaceID, c.ProjectID, p.ID, p.Manifest, p.Version, *c.SessionID, v, report)
	return err
}

func (q *Queries) ReviewMilestone(ctx context.Context, c Command, a RemoteContextParams, in remote.Request, req Requirements, verifyRuntime func(Publication, string) error) (Reply, []Message, error) {
	var v GoalReview
	if req.Milestone == nil || a.ID != req.Milestone.ID || in.Execution != uuid.Nil || len(in.Merges) != 0 || json.Unmarshal(in.Task, &v) != nil || strings.TrimSpace(in.Summary) == "" || len(in.Summary) > 2048 {
		return Reply{}, nil, ErrInvalidCommand
	}
	p, err := q.MilestoneProgress(ctx, a)
	if err != nil {
		return Reply{}, nil, err
	}
	if p.Manifest != v.Manifest || p.Snapshot != in.Snapshot || p.State == "done" {
		return Reply{}, nil, pgx.ErrNoRows
	}
	v.Evidence, v.Summary, v.Status, v.Responsibility = in.Evidence, in.Summary, "repair", "milestone"
	switch in.Kind {
	case "milestone_review":
		switch v.Issue {
		case "ticket":
			if !slices.ContainsFunc(p.Items, func(x MilestoneItem) bool { return x.Ticket == v.Ticket && (x.State != "done" || x.Result != nil) }) {
				return Reply{}, nil, ErrInvalidCommand
			}
			v.Responsibility = "contributor"
			for _, x := range p.Items {
				if x.Ticket == v.Ticket && x.Result != nil {
					v.ResultID = x.Result.ID
					if x.State == "done" {
						// Only a local child receipt in an open scope may be
						// returned. Never invalidate accepted ancestors implicitly.
						impact, err := q.lockReopenChain(ctx, c.WorkspaceID, BoardEdit{Project: c.ProjectID, ID: x.Ticket}, nil)
						if err != nil {
							return Reply{}, nil, err
						}
						if len(impact.Ancestors) > 0 {
							return Reply{}, nil, DeliveryGap("review closed ancestors before returning this child")
						}
						tag, err := q.db.Exec(ctx, `UPDATE ticket_work SET state='in_progress',row_version=row_version+1
 WHERE (workspace_id,project_id,id,row_version)=($1,$2,$3,$4) AND state='done' AND session_id IS NULL`, c.WorkspaceID, c.ProjectID, x.Ticket, x.Version)
						if err != nil {
							return Reply{}, nil, err
						}
						if tag.RowsAffected() != 1 {
							return Reply{}, nil, pgx.ErrNoRows
						}
					}
				}
			}
		case "contract", "omission":
		case "release":
			v.Status = "pending_release"
		case "addition":
			v.Status = "scope_decision"
			v.Responsibility = "owner"
		default:
			return Reply{}, nil, ErrInvalidCommand
		}
		err = q.saveReview(ctx, c, p, v, false)
	case "milestone_close":
		if err = v.validate(p, req); err != nil {
			return Reply{}, nil, err
		}
		if err = q.CheckOutcome(ctx, a, req, *c.SessionID, p.Snapshot, v.Evidence); err != nil {
			return Reply{}, nil, err
		}
		if err = q.checkRuntime(ctx, a, v); err != nil {
			return Reply{}, nil, err
		}
		if v.Runtime != "" && len(p.Deliveries) > 0 {
			b, _, err := q.MilestoneBaseline(ctx, a.WorkspaceID, a.ProjectID, p.ID)
			if err != nil {
				return Reply{}, nil, err
			}
			if err = verifyRuntime(p.Deliveries[b.GitHubID], v.Runtime); err != nil {
				return Reply{}, nil, err
			}
		}
		if p.Parent != uuid.Nil {
			v.Status = "validated"
			err = q.saveReview(ctx, c, p, v, false)
		} else {
			v.Status = "achieved"
			err = q.finalizeScope(ctx, c, p, v, p.Deliveries)
			if err == nil {
				p.Version++
				p.State = "done"
			}
		}
	default:
		return Reply{}, nil, ErrInvalidCommand
	}
	if err != nil {
		return Reply{}, nil, err
	}
	data, err := json.Marshal(v)
	if err != nil {
		return Reply{}, nil, err
	}
	raw, err := json.Marshal(remote.Response{Session: *c.SessionID, Version: p.Version, State: p.State, Context: data})
	return Reply{Status: 200, Body: raw}, nil, err
}

func (q *Queries) checkRuntime(ctx context.Context, a RemoteContextParams, v GoalReview) error {
	if err := q.CheckDelivery(ctx, a.WorkspaceID, a.ProjectID, a.ID, false, false); err != nil {
		return err
	}
	ledger, err := q.Fulfillment(ctx, a.WorkspaceID, a.ProjectID)
	if err != nil {
		return err
	}
	found := false
	for _, u := range ledger.Plans[a.ID.String()].Units {
		if len(u.Target.Sequence()) == 0 || !u.Required {
			continue
		}
		if v.Runtime == "" || u.Stage != "delivered" || u.Version != v.Runtime || u.Evidence == "" || u.Exception != "" {
			return DeliveryGap("pending release: verify actual running version")
		}
		found = true
	}
	if v.Runtime != "" && !found {
		return DeliveryGap("running version requires delivery evidence")
	}
	return nil
}
