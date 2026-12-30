package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/core/fulfillment"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"strings"
	"time"
)

type DeliveryEvent struct {
	Actor   uuid.UUID
	Session *uuid.UUID
	At      time.Time
	Change  fulfillment.Change
}
type TemplateRepository struct {
	ID               int64
	FullName, Target string
	Revision         int64
}

func (q *Queries) templateRepository(ctx context.Context, w, p uuid.UUID) (*TemplateRepository, error) {
	l := &DeliveryLedger{}
	err := q.loadRepositories(ctx, w, ledgers{p: l}, []uuid.UUID{p})
	return l.Repository, err
}

func (q *Queries) loadRepositories(ctx context.Context, w uuid.UUID, books ledgers, ids []uuid.UUID) error {
	rows, err := q.db.Query(ctx, `SELECT e.project_id,b.github_id,b.full_name,e.integration_branch,b.revision
 FROM effective_repositories e JOIN repository_bindings b
 ON (b.workspace_id,b.project_id,b.revision)=(e.workspace_id,e.project_id,e.binding_revision)
 WHERE e.workspace_id=$1 AND e.project_id=ANY($2)`, w, ids)
	if err != nil {
		return err
	}
	var p uuid.UUID
	var repo TemplateRepository
	_, err = pgx.ForEachRow(rows, []any{&p, &repo.ID, &repo.FullName, &repo.Target, &repo.Revision}, func() error {
		current := repo
		books[p].Repository = &current
		books[p].PublicPRHint = publicPRHint
		return nil
	})
	return err
}

type DeliveryLedger struct {
	Inventory    []ReleaseTarget
	ProjectStage string
	ReviewStage  bool
	PublicPRHint string              `json:",omitempty"`
	Repository   *TemplateRepository `json:",omitempty"`
	fulfillment.Book
	History []DeliveryEvent
}

func (q *Queries) Fulfillment(ctx context.Context, w, p uuid.UUID) (DeliveryLedger, error) {
	books, err := q.ledgers(ctx, w, &p)
	if err != nil {
		return DeliveryLedger{}, err
	}
	return *books[p], nil
}
func (q *Queries) ChangeDelivery(ctx context.Context, cmd Command, v int64, data json.RawMessage) (Reply, []Message, error) {
	var c fulfillment.Change
	if json.Unmarshal(data, &c) != nil || c.Action == "verified" || c.Action == "runner" {
		return Reply{}, nil, ErrInvalidCommand
	}
	w, p := cmd.WorkspaceID, cmd.ProjectID
	if err := q.LockTicketProject(ctx, w, p, true); err != nil {
		return Reply{}, nil, err
	}
	l, err := q.Fulfillment(ctx, w, p)
	if err != nil {
		return Reply{}, nil, err
	}
	if l.ProjectStage == Archived {
		return Reply{}, nil, ErrInvalidCommand
	}
	if l.Revision != v {
		return Reply{}, nil, pgx.ErrNoRows
	}
	if c.Preview != nil || c.Action == "decision" && l.Releases[c.Release].Preview != nil && c.Stage == "approved" {
		if cmd.SessionID != nil {
			return Reply{}, nil, ErrInvalidCommand
		}
		// The project lock already protects this revision. A preview needs
		// the observed inventory, not inferred plans for unrelated tickets.
		if err = q.inventory(ctx, w, ledgers{p: &l}); err != nil {
			return Reply{}, nil, err
		}
		if err = l.checkPreview(c); err != nil {
			return Reply{}, nil, err
		}
	}
	if c.Action == "template" {
		var guard struct{ BindingRevision *int64 }
		if json.Unmarshal(data, &guard) != nil {
			return Reply{}, nil, ErrInvalidCommand
		}
		if guard.BindingRevision != nil {
			repo, err := q.templateRepository(ctx, w, p)
			if err != nil {
				return Reply{}, nil, err
			}
			var revision int64
			if repo != nil {
				revision = repo.Revision
			}
			if revision != *guard.BindingRevision {
				return Reply{}, nil, pgx.ErrNoRows
			}
		}
		for _, target := range c.Targets {
			if target.Repository != 0 || target.FullName != "" || target.Branch != "" {
				if target.Repository <= 0 || strings.Count(target.FullName, "/") != 1 || strings.TrimSpace(target.Branch) == "" {
					return Reply{}, nil, ErrInvalidCommand
				}
			}
		}
	}
	if c.Action == "restore" {
		c.Tickets = nil
		for id, plan := range l.Plans {
			if u, ok := plan.Units[c.Product]; ok && u.Target.Environment == c.Environment && u.Stage == "delivered" {
				c.Tickets = append(c.Tickets, id)
			}
		}
		if len(c.Tickets) == 0 {
			return Reply{}, nil, ErrInvalidCommand
		}
	}
	if c.Action == "decision" || c.Action == "result" {
		c.Tickets = l.Releases[c.Release].Tickets
	}
	if cmd.SessionID != nil && c.Action == "plan" {
		resolved := c
		resolved.Targets = map[string]fulfillment.Target{}
		for k, target := range c.Targets {
			if target.Kind == "" {
				target = l.Templates[k]
			}
			resolved.Targets[k] = target
		}
		for _, id := range c.Tickets {
			if !l.Plans[id].ProtectTargets(resolved, l.ProjectStage == InUse) {
				return Reply{}, nil, DeliveryGap("owner review required for delivery target changes")
			}
		}
	}
	seen := map[string]bool{}
	if c.CompletedMerges != nil && (c.Action != "agent_approve" || !l.delegatedRelease(cmd, c)) {
		return Reply{}, nil, ErrInvalidCommand
	}
	completed := 0
	for _, id := range c.Tickets {
		t, err := uuid.Parse(id)
		if err != nil || t.String() != id || seen[id] {
			return Reply{}, nil, ErrInvalidCommand
		}
		seen[id] = true
		var assigned *uuid.UUID
		var state string
		if err = q.db.QueryRow(ctx, "SELECT session_id,state FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id=$3", w, p, t).Scan(&assigned, &state); err != nil {
			return Reply{}, nil, err
		}
		if c.Action == "agent_approve" {
			merge, declared := c.CompletedMerges[id]
			switch {
			case state == "done" && declared:
				plan := l.Plans[id]
				if !plan.Verified || plan.Git != "main" || merge != plan.MergeVersion || !releaseSHA(merge) {
					return Reply{}, nil, ErrInvalidCommand
				}
				completed++
			case !declared && state == "in_progress" && cmd.SessionID != nil && assigned != nil && *assigned == *cmd.SessionID:
				// Active work still needs this session's assignment.
			default:
				return Reply{}, nil, ErrInvalidCommand
			}
		}
		if c.Action == "request" && cmd.SessionID != nil {
			previous := l.Plans[id].Units[c.Product].Release
			if previous != "" && l.Releases[previous].Decision == "paused" {
				return Reply{}, nil, ErrInvalidCommand
			}
		}
		if c.Action == "supersede" {
			successor, parseErr := uuid.Parse(c.Successor)
			if cmd.SessionID != nil || state != "done" || parseErr != nil || successor.String() != c.Successor {
				return Reply{}, nil, ErrInvalidCommand
			}
			var done bool
			if err = q.db.QueryRow(ctx, "SELECT state='done' FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id=$3", w, p, successor).Scan(&done); err != nil {
				return Reply{}, nil, err
			}
			if !done {
				return Reply{}, nil, ErrInvalidCommand
			}
		}
		if c.Action == "history" && state != "done" {
			return Reply{}, nil, ErrInvalidCommand
		}
		if cmd.SessionID != nil && (c.Action == "plan" || c.Action == "progress") && (assigned == nil || *assigned != *cmd.SessionID || state != "in_progress") {
			// Group cards have no executing session. Only a group may use this route.
			live, e := q.LiveContext(ctx, RemoteContextParams{WorkspaceID: w, ProjectID: p, ID: t})
			var req Requirements
			if e != nil || json.Unmarshal([]byte(live.CanonicalJson), &req) != nil || req.Leaf || assigned != nil || state == "done" || c.Action != "plan" {
				return Reply{}, nil, ErrInvalidCommand
			}
		}
	}
	if completed != len(c.CompletedMerges) {
		return Reply{}, nil, ErrInvalidCommand
	}
	now := time.Now().UTC()
	if c.Action == "plan" {
		for name, target := range c.Targets {
			_, configured := l.Templates[name]
			if target.Kind == "git" && target.Repository > 0 && !configured {
				return Reply{}, nil, DeliveryGap(publicPRHint)
			}
		}
	}
	if err = l.Apply(c, cmd.SessionID == nil, now); err != nil {
		return Reply{}, nil, ErrInvalidCommand
	}
	_, err = q.db.Exec(ctx, "INSERT INTO fulfillment_events(workspace_id,project_id,revision,actor_id,session_id,recorded_at,change) VALUES($1,$2,$3,$4,$5,$6,$7)", w, p, v+1, cmd.ActorID, cmd.SessionID, now, c)
	if err != nil {
		return Reply{}, nil, err
	}
	if cmd.SessionID == nil {
		return Reply{Status: 204}, nil, nil
	}
	body, _ := json.Marshal(remote.Response{Session: *cmd.SessionID, State: "delivery", Version: v + 1})
	return Reply{Status: 200, Body: body}, nil, nil
}

func releaseSHA(s string) bool {
	return len(s) == 40 && strings.Trim(s, "0123456789abcdef") == "" && s != strings.Repeat("0", 40)
}

// Check mutable facts only on admission. Ledger replay must not depend on
// today's ticket assignments or the session reading the history.
func (l *DeliveryLedger) delegatedRelease(cmd Command, c fulfillment.Change) bool {
	r := l.Releases[c.Release]
	if cmd.SessionID == nil || r.Preview != nil || len(c.CompletedMerges) == 0 ||
		len(c.Commits) != 1 || !releaseSHA(c.Commits[0]) || len(r.Commits) != 1 || r.Commits[0] != c.Commits[0] {
		return false
	}
	for i := len(l.History) - 1; i >= 0; i-- {
		e := l.History[i]
		if e.Change.Action == "request" && e.Change.Release == c.Release {
			return e.Actor == cmd.ActorID && e.Session != nil && *e.Session == *cmd.SessionID
		}
	}
	return false
}

const publicPRHint = "For another public repo under the same GitHub owner, same work branch directly to main, set a single-ticket target {\"Kind\":\"git\",\"PublicPR\":\"https://github.com/OWNER/REPO/pull/NUMBER\"} and supply additional merge evidence. No template needed. Otherwise use a configured repository."

// For active work after enablement show missing impact assessments, even when
// the agent has never submitted a change. Do not materialize guessed history.
func (q *Queries) DeliveryView(ctx context.Context, w, p uuid.UUID) (DeliveryLedger, error) {
	books, err := q.deliveryViews(ctx, w, &p, true)
	if err != nil {
		return DeliveryLedger{}, err
	}
	return *books[p], nil
}

// DeliverySummaries replays the same facts as a single project view.
// Inventory and pending plans need disjoint enrichment queries.
func (q *Queries) DeliverySummaries(ctx context.Context, w uuid.UUID, inventory bool) (map[uuid.UUID]*DeliveryLedger, error) {
	return q.deliveryViews(ctx, w, nil, inventory)
}

func (q *Queries) deliveryViews(ctx context.Context, w uuid.UUID, project *uuid.UUID, inventory bool) (ledgers, error) {
	books, err := q.ledgers(ctx, w, project)
	if err != nil || len(books) == 0 {
		return books, err
	}
	if inventory {
		if err = q.inventory(ctx, w, books); err != nil {
			return nil, err
		}
		if project == nil {
			return books, nil
		}
	}
	first := map[uuid.UUID]time.Time{}
	var ids []uuid.UUID
	for p, l := range books {
		for id, plan := range l.Plans {
			_, plan.ReleaseStatus = plan.ReviewRelease(l.ProjectStage == InUse)
			l.Plans[id] = plan
		}
		if len(l.Plans) == 0 && len(l.Baseline) == 0 {
			continue
		}
		ids = append(ids, p)
		for _, at := range l.Baseline {
			if first[p].IsZero() || at.Before(first[p]) {
				first[p] = at
			}
		}
	}
	if len(ids) == 0 {
		return books, nil
	}
	rows, err := q.db.Query(ctx, `SELECT DISTINCT ON (e.project_id,e.ticket_id) e.project_id,e.ticket_id::text,e.started_at,t.state,
 s.canonical_json::json->'ticket'->>'type' FROM executions e
 JOIN ticket_work t ON (t.workspace_id,t.project_id,t.id)=(e.workspace_id,e.project_id,e.ticket_id)
 JOIN context_snapshots s ON (s.workspace_id,s.project_id,s.id)=(e.workspace_id,e.project_id,e.snapshot_id)
 WHERE e.workspace_id=$1 AND e.project_id=ANY($2) ORDER BY e.project_id,e.ticket_id,e.started_at DESC`, w, ids)
	if err != nil {
		return nil, err
	}
	var p uuid.UUID
	var id, state, kind string
	var at time.Time
	_, err = pgx.ForEachRow(rows, []any{&p, &id, &at, &state, &kind}, func() error {
		l := books[p]
		plan, ok := l.Plans[id]
		if !ok {
			if kind != "code" || first[p].IsZero() || at.Before(first[p]) || state == "cancelled" {
				return nil
			}
			plan = fulfillment.Plan{Git: "unknown", Next: "补充交付影响判断", Since: at}
			_, plan.ReleaseStatus = plan.ReviewRelease(l.ProjectStage == InUse)
		} else if state == "done" && plan.Git != "" && plan.Git != "main" && plan.Verified {
			// Only a recorded system proof supersedes an agent's progress indication.
			plan.Git = "main"
		} else {
			return nil
		}
		l.Plans[id] = plan
		return nil
	})
	return books, err
}

func (q *Queries) RecordMain(ctx context.Context, cmd Command, id uuid.UUID, proof *VerifiedDelivery) error {
	data, err := json.Marshal(proof)
	if err != nil {
		return err
	}
	c := fulfillment.Change{Action: "verified", Tickets: []string{id.String()}, Evidence: string(data)}
	_, err = q.db.Exec(ctx, `INSERT INTO fulfillment_events(workspace_id,project_id,revision,actor_id,session_id,recorded_at,change)
 SELECT $1,$2,coalesce(max(revision),0)+1,$3,$4,clock_timestamp(),$5 FROM fulfillment_events WHERE workspace_id=$1 AND project_id=$2`, cmd.WorkspaceID, cmd.ProjectID, cmd.ActorID, cmd.SessionID, c)
	return err
}

type DeliveryGap string

func (d DeliveryGap) Error() string { return string(d) }
func (q *Queries) CheckDelivery(ctx context.Context, w, p, t uuid.UUID, code, archive bool) error {
	l, err := q.Fulfillment(ctx, w, p)
	if err != nil {
		return err
	}
	plan, ok := l.Plans[t.String()]
	if !ok && !code {
		return nil
	}
	if gap := plan.CompletionGap(); gap != "" {
		return DeliveryGap(gap)
	}
	if !archive {
		return nil
	}
	if pending, status := plan.ReviewRelease(l.ProjectStage == InUse); pending {
		return DeliveryGap(status)
	}
	if archive && code && !plan.Verified {
		return DeliveryGap("verify PR chain to main")
	}
	return nil
}
