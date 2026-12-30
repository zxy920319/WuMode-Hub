package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"strings"
)

type resultCacheKey struct{}
type resultCache map[uuid.UUID]*MilestoneResultView

// Cache only within one read. A nil entry guards cycles in imported data.
func cachedRead(ctx context.Context) context.Context {
	if ctx.Value(resultCacheKey{}) != nil {
		return ctx
	}
	return context.WithValue(ctx, resultCacheKey{}, resultCache{})
}
func (q *Queries) currentResult(ctx context.Context, a RemoteContextParams) (MilestoneResultView, error) {
	cache := ctx.Value(resultCacheKey{}).(resultCache)
	if v, ok := cache[a.ID]; ok {
		if v == nil {
			return MilestoneResultView{}, ErrInvalidCommand
		}
		return *v, nil
	}
	cache[a.ID] = nil
	v, err := q.MilestoneResults(ctx, a)
	if err == nil {
		cache[a.ID] = &v
	}
	return v, err
}

func (q *Queries) milestoneDependencies(ctx context.Context, a RemoteContextParams, row *RemoteContextRow) error {
	var c struct {
		Milestone    MilestoneScope
		Ready        bool
		Dependencies []map[string]any
		Ticket       struct {
			Definition struct {
				Gates map[string]string `json:"dependency_gates"`
			}
		}
	}
	if err := json.Unmarshal([]byte(row.CanonicalJson), &c); err != nil {
		return err
	}
	if len(c.Dependencies) == 0 {
		return nil
	}
	ctx = cachedRead(ctx)
	for _, dep := range c.Dependencies {
		id, _ := dep["ticket_id"].(string)
		key, err := uuid.Parse(id)
		if err != nil {
			return ErrInvalidCommand
		}
		done := dep["state"] == "done" && dep["completion_id"] != nil
		gate := c.Ticket.Definition.Gates[id]
		if gate != "" {
			book, err := q.Fulfillment(ctx, a.WorkspaceID, a.ProjectID)
			if err != nil {
				return err
			}
			plan := book.Plans[id]
			if done && plan.Verified && plan.MergeVersion != dep["result_commit"] {
				// Local completion is immutable. Only the matching final receipt
				// can promote this dependency from its feature SHA to main.
				for i := len(book.History) - 1; i >= 0; i-- {
					change := book.History[i].Change
					if change.Action != "verified" || len(change.Tickets) != 1 || change.Tickets[0] != id {
						continue
					}
					var proof VerifiedDelivery
					if json.Unmarshal([]byte(change.Evidence), &proof) == nil && proof.MilestoneResult == dep["completion_id"] && proof.Target == "main" && proof.Result == plan.MergeVersion {
						dep["result_commit"] = proof.Result
					}
					break
				}
			}
			valid := done && plan.Verified && !plan.Abandoned && plan.MergeVersion != "" && plan.MergeVersion == dep["result_commit"]
			if gate == "deployed" {
				count := 0
				for _, u := range plan.Units {
					if !u.Required {
						continue
					}
					count++
					valid = valid && u.Stage == "delivered" && u.Exception == "" && u.Evidence != "" && u.Version != ""
				}
				valid = valid && count > 0
			}
			dep["requires"] = gate
			c.Ready = c.Ready && valid
			continue
		}
		if done {
			continue
		}
		upstream := a
		upstream.ID = key
		if dep["state"] == "done" {
			version, err := q.closedPredecessor(ctx, upstream, c.Milestone.ID)
			if err != nil {
				return err
			}
			if version != 0 {
				dep["availability"], dep["verified"], dep["closure_version"] = "closed_unverified", false, version
				continue
			}
			c.Ready = false
			continue
		}
		v, err := q.currentResult(ctx, upstream)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		r := v.Current
		if r == nil || r.Milestone != c.Milestone.ID {
			c.Ready = false
			continue
		}
		dep["implementation_id"], dep["availability"], dep["summary"] = r.ID, v.Status, r.Summary
		if i := v.Integration; i != nil {
			dep["result_commit"], dep["source_commit"], dep["target_branch"] = i.After, i.Source, i.Repo.Branch
		} else if r.ResultCommit != "" {
			c.Ready = false
		}
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(row.CanonicalJson), &fields); err != nil {
		return err
	}
	fields["ready"], _ = json.Marshal(c.Ready)
	fields["dependencies"], _ = json.Marshal(c.Dependencies)
	data, err := json.Marshal(fields)
	row.CanonicalJson = string(data)
	return err
}

type MilestoneItem struct {
	InnerManifest  string                `json:"inner_manifest,omitempty"`
	Inner          map[int64]Publication `json:"inner,omitempty"`
	Ticket         uuid.UUID             `json:"ticket_id"`
	Key            string                `json:"key"`
	Title          string                `json:"title"`
	Type           string                `json:"type"`
	State          string                `json:"state"`
	Version        int64                 `json:"version"`
	Status         string                `json:"status"`
	Responsibility string                `json:"responsibility"`
	Result         *MilestoneResult      `json:"result,omitempty"`
	Integration    *IntegrationCheck     `json:"integration,omitempty"`
}
type MilestoneProgress struct {
	History      []GoalReview          `json:"review_history,omitempty"`
	Review       *GoalReview           `json:"review,omitempty"`
	Parent       uuid.UUID             `json:"parent_id"`
	Manifest     string                `json:"manifest"`
	Deliveries   map[int64]Publication `json:"deliveries"`
	DeliveryGaps []string              `json:"delivery_gaps"`
	ID           uuid.UUID             `json:"milestone_id"`
	Goal         string                `json:"goal"`
	GoalSource   uuid.UUID             `json:"goal_source"`
	Snapshot     uuid.UUID             `json:"snapshot_id"`
	Version      int64                 `json:"row_version"`
	State        string                `json:"state"`
	Total        int                   `json:"total"`
	Implemented  int                   `json:"implemented"`
	Ready        bool                  `json:"ready_for_validation"`
	Gaps         []string              `json:"gaps"`
	Items        []MilestoneItem       `json:"items"`
	Groups       []uuid.UUID           `json:"groups"`
	Baseline     int64                 `json:"baseline_revision"`
}

// Descend ordinary groups in post-order. An inner milestone contributes
// one result to its parent, never all its descendants a second time.
var scopeRows = strings.Replace(BoardView, "WITH edits", "WITH RECURSIVE edits", 1) + `, nodes AS (
 SELECT w.id,w.state,w.row_version,l.parent_ticket_id,coalesce(n.ticket_key,w.id::text) label,
 coalesce(ed.ticket->>'type',r.record->>'type',cap.task_type,'general') kind,
 coalesce(ed.ticket->>'title',r.record->>'title',cap.title,'') title
 FROM ticket_work w JOIN board_links l ON (l.workspace_id,l.project_id,l.ticket_id)=(w.workspace_id,w.project_id,w.id)
 LEFT JOIN edits ed ON ed.ticket_id=w.id
 LEFT JOIN ticket_numbers n ON (n.workspace_id,n.project_id,n.ticket_id)=(w.workspace_id,w.project_id,w.id)
 LEFT JOIN owner_captures cap ON (cap.workspace_id,cap.project_id,cap.id)=(w.workspace_id,w.project_id,w.id)
 LEFT JOIN legacy_records r ON r.workspace_id=$1 AND r.collection='tickets' AND r.source_id=w.id::text AND r.record->>'project_id'=$2::uuid::text
 WHERE w.workspace_id=$1 AND w.project_id=$2
), tree AS (
 SELECT n.*,1 depth FROM nodes n WHERE parent_ticket_id=$3
 UNION ALL SELECT n.*,t.depth+1 FROM tree t JOIN nodes n ON n.parent_ticket_id=t.id WHERE t.kind<>'milestone' AND t.state<>'cancelled'
)
SELECT id,label,title,kind,state,row_version,kind<>'milestone' AND EXISTS(SELECT FROM nodes c WHERE c.parent_ticket_id=t.id),
 EXISTS(SELECT FROM outstanding_defects WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=t.id)
 FROM tree t WHERE state<>'cancelled' ORDER BY depth DESC,id`

func (q *Queries) MilestoneProgress(ctx context.Context, a RemoteContextParams) (MilestoneProgress, error) {
	p := MilestoneProgress{Gaps: []string{}, Items: []MilestoneItem{}, Groups: []uuid.UUID{}}
	live, err := q.resolveContext(ctx, a, false)
	if err != nil && !(errors.Is(err, pgx.ErrNoRows) && live.CanonicalJson != "") {
		return p, err
	}
	var req Requirements
	if json.Unmarshal([]byte(live.CanonicalJson), &req) != nil || req.Milestone == nil {
		return p, ErrInvalidCommand
	}
	if req.Milestone.ID != a.ID {
		a.ID = req.Milestone.ID
		return q.MilestoneProgress(ctx, a)
	}
	p.ID, p.Snapshot, p.Version, p.State = a.ID, live.SnapshotID, live.RowVersion, live.State
	p.GoalSource = req.Milestone.GoalSource
	if p.GoalSource == a.ID {
		p.Goal = req.Ticket.Definition.Goal
	} else if req.Milestone.GoalAvailable {
		var c struct {
			Ancestors []struct {
				ID         uuid.UUID `json:"ticket_id"`
				Definition struct{ Goal string }
			}
		}
		if err = json.Unmarshal([]byte(live.CanonicalJson), &c); err != nil {
			return p, err
		}
		for _, x := range c.Ancestors {
			if x.ID == p.GoalSource {
				p.Goal = x.Definition.Goal
			}
		}
	}
	if strings.TrimSpace(p.Goal) == "" {
		p.Gaps = append(p.Gaps, "missing_goal")
	}
	p.Parent = req.Milestone.Parent
	var baseline MilestoneBaseline
	baseline, p.Baseline, err = q.MilestoneBaseline(ctx, a.WorkspaceID, a.ProjectID, a.ID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return p, err
	}
	rows, err := q.db.Query(ctx, scopeRows, a.WorkspaceID, a.ProjectID, a.ID)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var x MilestoneItem
		var group, defect bool
		if err = rows.Scan(&x.Ticket, &x.Key, &x.Title, &x.Type, &x.State, &x.Version, &group, &defect); err != nil {
			return p, err
		}
		if group {
			p.Groups = append(p.Groups, x.Ticket)
			if defect {
				p.Gaps = append(p.Gaps, x.Key+":defect")
			}
			continue
		}
		if defect {
			x.Status = "repair"
		}
		p.Items = append(p.Items, x)
	}
	if err = rows.Err(); err != nil {
		return p, err
	}
	ctx = cachedRead(ctx)
	p.Total = len(p.Items)
	if p.Total == 0 {
		p.Gaps = append(p.Gaps, "missing_results")
	}
	for i := range p.Items {
		x := &p.Items[i]
		x.Responsibility = "contributor"
		switch {
		case x.Status == "repair":
		case x.State == "done":
			if x.Type != "milestone" {
				child := a
				child.ID = x.Ticket
				view, err := q.currentResult(ctx, child)
				if err != nil {
					return p, err
				}
				if view.Completed {
					if view.Current == nil || view.Current.Milestone != a.ID || x.Type == "code" && view.Integration == nil {
						x.Status = "repair"
						break
					}
					x.Result, x.Integration = view.Current, view.Integration
				}
			}
			x.Status = "completed"
			x.Responsibility = "milestone"
			p.Implemented++
			continue
		case x.Type == "milestone":
			child := a
			child.ID = x.Ticket
			inner, err := q.MilestoneProgress(ctx, child)
			if err != nil {
				return p, err
			}
			if inner.Review != nil && inner.Review.Status == "validated" && inner.Ready && len(inner.DeliveryGaps) == 0 {
				x.Status, x.Responsibility, x.Inner, x.InnerManifest = "validated", "milestone", inner.Deliveries, inner.Manifest
				p.Implemented++
				continue
			}
			x.Status = "inner_validation"
			x.Responsibility = "milestone"
		default:
			x.Status = "missing"
			child := a
			child.ID = x.Ticket
			view, err := q.currentResult(ctx, child)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return p, err
			}
			if r := view.Current; r != nil && r.Milestone == a.ID {
				x.Result, x.Integration, x.Status, x.Responsibility = r, view.Integration, view.Status, "milestone"
				p.Implemented++
				if x.Status != "pending_integration" {
					continue
				}
			} else if len(view.History) > 0 {
				x.Status = "repair"
			}
		}
		p.Gaps = append(p.Gaps, x.Key+":"+x.Status)
	}
	p.Ready = len(p.Gaps) == 0 && (p.State == "in_progress" || p.State == "todo")
	if err = q.publicationStatus(ctx, a, &p, live.CanonicalJson, baseline); err != nil {
		return p, err
	}
	if err = q.readReview(ctx, a, &p); err != nil {
		return p, err
	}
	return p, nil
}

// A relayed owner closure can satisfy an ordering dependency across scopes.
// It is not a completion, a passing test, or evidence for a delivery gate.
func (q *Queries) closedPredecessor(ctx context.Context, a RemoteContextParams, scope uuid.UUID) (int64, error) {
	var version int64
	err := q.db.QueryRow(ctx, `SELECT t.row_version FROM ticket_work t
 JOIN owner_board_moves m ON (m.workspace_id,m.project_id,m.ticket_id,m.version,m.state)=(t.workspace_id,t.project_id,t.id,t.row_version,t.state)
 WHERE t.workspace_id=$1 AND t.project_id=$2 AND t.id=$3 AND t.state='done'
 AND NOT EXISTS(SELECT FROM outstanding_defects WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3)
 AND EXISTS(SELECT FROM command_receipts cr WHERE cr.workspace_id=$1 AND cr.project_id=$2 AND cr.actor_id=m.actor_id
 AND cr.operation='POST /remote/v1/manage/force_close/'||$3::uuid::text
 AND convert_from(cr.response,'UTF8')::json->>'row_version'=t.row_version::text)`, a.WorkspaceID, a.ProjectID, a.ID).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	// Fetch the definition without recursively resolving its dependencies.
	var canonical, milestone *string
	err = q.db.QueryRow(ctx, importedContext, a.WorkspaceID, a.ProjectID, a.ID).Scan(nil, nil, &canonical, nil, &milestone)
	if err != nil {
		return 0, err
	}
	var parent MilestoneScope
	var req Requirements
	if canonical == nil || milestone == nil || json.Unmarshal([]byte(*milestone), &parent) != nil || parent.ID == uuid.Nil || parent.ID == scope || json.Unmarshal([]byte(*canonical), &req) != nil {
		return 0, nil
	}
	for _, ac := range req.Ticket.Definition.Acceptance {
		if ac.Required && (needsOwner(ac.Verification) || ac.Check != nil && ac.Check.Method != "automated") {
			return 0, nil
		}
	}
	if err = q.CheckDelivery(ctx, a.WorkspaceID, a.ProjectID, a.ID, req.Ticket.Type == "code", false); err != nil {
		var gap DeliveryGap
		if errors.As(err, &gap) {
			return 0, nil
		}
		return 0, err
	}
	return version, nil
}
