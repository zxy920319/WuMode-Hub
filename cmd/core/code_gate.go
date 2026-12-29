package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/githubapp"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/fulfillment"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

type codeCheckout struct {
	Repo   int64  `json:"github_id"`
	Branch string `json:"branch"`
	Target string `json:"target_branch"`
	Base   string `json:"base_commit"`
	Path   string `json:"checkout"`
	Dirty  *bool  `json:"dirty"`
}

var errVerifyDelivery = errors.New("delivery requires provider verification")

type deliveryCheck struct {
	runtime        string
	publication    *db.Publication
	integration    *db.IntegrationCheck
	children       []string
	extra          map[string]fulfillment.Target
	binding        repository.Binding
	branch, target string
	verified       bool
	deadline       time.Time
}

// Called only after ExecuteOnce has released its connection and request lock.
func (s *ownerServer) verifyDelivery(ctx context.Context, check *deliveryCheck, merges []remote.Merge) error {
	check.deadline = time.Now().Add(8 * time.Second)
	if check.publication != nil {
		check.deadline = time.Now().Add(45 * time.Second)
	}
	ctx, cancel := context.WithDeadline(ctx, check.deadline)
	defer cancel()
	if v := check.publication; v != nil {
		if check.runtime != "" {
			repo := repository.Remote{ID: v.Repository, FullName: v.Repo.Repository}
			tip, err := s.github.BranchHead(ctx, repo, "main")
			if err != nil {
				return err
			}
			if tip != check.runtime {
				return db.DeliveryGap("verify actual deployment against latest main")
			}
			if err = s.github.VerifyAncestor(ctx, repo, v.Result, tip); err != nil {
				return err
			}
			check.verified = true
			return nil
		}
		err := s.verifyPublication(ctx, *v)
		if errors.Is(err, githubapp.ErrInvalid) {
			return db.DeliveryGap("verify PR target, candidate and merged revision")
		}
		check.verified = err == nil
		return err
	}
	if i := check.integration; i != nil {
		repo := repository.Remote{ID: i.Repo.GitHubID, FullName: i.Repo.Repository}
		if err := s.github.VerifyAncestor(ctx, repo, i.Repo.BaseCommit, i.Base); err != nil {
			return err
		}
		err := s.github.VerifyIntegration(ctx, repo, i.WorkBranch, i.Repo.Branch, i.Base, i.Source, i.Before, i.After, i.PR)
		if errors.Is(err, githubapp.ErrInvalid) {
			return db.DeliveryGap("verify integration target and merge parents")
		}
		check.verified = err == nil
		return err
	}
	for _, m := range merges {
		err := s.github.VerifyMerged(ctx, githubapp.PRSource{Remote: check.binding.Remote, Number: m.PR}, check.branch, check.target, m.Head, m.Result)
		if errors.Is(err, githubapp.ErrInvalid) {
			return db.DeliveryGap("verify merged PR head, target and reachable result")
		}
		if err != nil {
			return err
		}
	}
	last := merges[len(merges)-1]
	if err := s.verifyChain(ctx, check.binding.Remote, check.target, merges, last.Onward); err != nil {
		return err
	}
	for product, t := range check.extra {
		if t.PublicPR != "" {
			if err := verifyPublicPR(ctx, check.binding.Remote, check.branch, t.PublicPR, last.Additional[product]); err != nil {
				return err
			}
			continue
		}
		if err := s.verifyChain(ctx, repository.Remote{ID: t.Repository, FullName: t.FullName}, t.Branch, nil, last.Additional[product]); err != nil {
			return err
		}
	}
	for _, child := range check.children {
		if err := s.github.VerifyAncestor(ctx, check.binding.Remote, child, merges[len(merges)-1].Head); err != nil {
			if errors.Is(err, githubapp.ErrInvalid) {
				return db.DeliveryGap("parent PR must contain every child merge")
			}
			return err
		}
	}
	check.verified = true
	return ctx.Err()
}

// A public link is evidence for one ticket, never a repository binding.
// Both reads use the anonymous path even if the app can access this repo.
func verifyPublicPR(ctx context.Context, project repository.Remote, branch, link string, hops []remote.Hop) error {
	name, number, ok := repository.ParsePullLink(link)
	owner, _, _ := strings.Cut(project.FullName, "/")
	other, _, _ := strings.Cut(name, "/")
	if !ok || !strings.EqualFold(owner, other) || strings.EqualFold(name, project.FullName) ||
		len(hops) != 1 || hops[0].PR != number || hops[0].Target != "main" {
		return db.DeliveryGap("supply the linked public PR under the project owner, merged directly to main")
	}
	info, err := githubapp.LookupPublic(ctx, name)
	if err != nil {
		return err
	}
	if info.ID == project.ID {
		return db.ErrInvalidCommand
	}
	src := githubapp.PRSource{Remote: repository.Remote{ID: info.ID, FullName: info.FullName}, Number: number}
	var anonymous *githubapp.App
	err = anonymous.VerifyMerged(ctx, src, branch, "main", hops[0].Head, hops[0].Result)
	if errors.Is(err, githubapp.ErrInvalid) {
		return db.DeliveryGap("verify public PR source branch, commits and reachability on main")
	}
	return err
}

// Each successive PR must actually contain the preceding merge results.
func (s *ownerServer) verifyChain(ctx context.Context, repo repository.Remote, branch string, prior []remote.Merge, hops []remote.Hop) error {
	if len(hops) > 10 {
		return db.ErrInvalidCommand
	}
	for _, hop := range hops {
		if branch == "main" || hop.PR <= 0 {
			return db.ErrInvalidCommand
		}
		err := s.github.VerifyMerged(ctx, githubapp.PRSource{Remote: repo, Number: hop.PR}, branch, hop.Target, hop.Head, hop.Result)
		if errors.Is(err, githubapp.ErrInvalid) {
			return db.ErrInvalidCommand
		}
		if err != nil {
			return err
		}
		for _, m := range prior {
			if err = s.github.VerifyAncestor(ctx, repo, m.Result, hop.Head); errors.Is(err, githubapp.ErrInvalid) {
				return db.DeliveryGap("PR head does not contain preceding merge")
			} else if err != nil {
				return err
			}
		}
		prior = []remote.Merge{{Result: hop.Result}}
		branch = hop.Target
	}
	if branch != "main" {
		return db.DeliveryGap("supply merged PR chain from " + branch + " to main")
	}
	return nil
}

func (s *ownerServer) codeGate(check *deliveryCheck, ctx context.Context, q *db.Queries, t db.RemoteContextParams, r db.Requirements, action string, in remote.Request, sid uuid.UUID) (*db.VerifiedDelivery, error) {
	b, err := q.CurrentBinding(ctx, t.WorkspaceID, t.ProjectID)
	if errors.Is(err, repository.ErrUnbound) {
		return nil, db.ErrInvalidCommand
	}
	if err != nil {
		return nil, err
	}
	if r.Ticket.Gate != "merged" {
		return nil, db.ErrInvalidCommand
	}
	branch, target := r.Ticket.Branch, r.EffectiveTarget(b.Branch)
	if !repository.ValidBranch(branch) || !repository.ValidBranch(target) || branch == target || action != "complete" && len(in.Merges) > 0 {
		return nil, db.ErrInvalidCommand
	}
	if action == "claim" {
		return nil, nil
	}
	if action == "complete" && len(in.Merges) == 0 {
		return nil, db.DeliveryGap("submit verified merged PRs through main")
	}
	if !r.Leaf {
		if action != "complete" || in.Execution != uuid.Nil || r.Ready == nil || !*r.Ready || len(in.Merges) == 0 || len(in.Merges) > 10 || strings.TrimSpace(in.Summary) == "" || len(in.Summary) > 2048 {
			return nil, db.ErrInvalidCommand
		}
		commits, err := q.GroupCommits(ctx, t, b.Remote.ID, branch)
		if err != nil {
			return nil, err
		}
		if check.verified && !slices.Equal(check.children, commits) {
			return nil, pgx.ErrNoRows
		}
		check.children = commits
	} else {
		raw := in.Workspace
		if action == "complete" {
			e, err := q.GetExecution(ctx, db.GetExecutionParams{WorkspaceID: t.WorkspaceID, ProjectID: t.ProjectID, ID: in.Execution})
			if err != nil {
				return nil, err
			}
			if e.SessionID != sid || e.TicketID != t.ID || e.State != "active" || !r.Check(in.Summary, in.Evidence) || len(in.Merges) == 0 || len(in.Merges) > 10 {
				return nil, db.ErrInvalidCommand
			}
			if _, err = q.CheckRun(ctx, t, sid, in.Execution, in.Snapshot); err != nil {
				return nil, err
			}
			raw = e.WorkspaceReport
		}
		var c codeCheckout
		if json.Unmarshal(raw, &c) != nil || c.Repo != b.Remote.ID || c.Branch != branch || action == "start" && c.Target != target || !shaPattern.MatchString(c.Base) || strings.Trim(c.Base, "0") == "" || strings.TrimSpace(c.Path) == "" || c.Dirty == nil || *c.Dirty {
			return nil, db.ErrInvalidCommand
		}
		if action == "start" {
			if r.Milestone != nil && r.Ticket.Target == "" {
				return nil, q.CheckMilestoneCheckout(ctx, t, r, b, raw)
			}
			return nil, nil
		}
	}
	seen := map[int64]bool{}
	for i, m := range in.Merges {
		if len(m.Contribution) > 2048 || strings.ContainsRune(m.Contribution, 0) {
			return nil, db.ErrInvalidCommand
		}
		if strings.TrimSpace(m.Contribution) == "" {
			in.Merges[i].Contribution = in.Summary
		}
		if seen[m.PR] || m.PR <= 0 {
			return nil, db.ErrInvalidCommand
		}
		seen[m.PR] = true
	}
	ledger, err := q.Fulfillment(ctx, t.WorkspaceID, t.ProjectID)
	if err != nil {
		return nil, err
	}
	plan := ledger.Plans[t.ID.String()]
	for _, required := range plan.RequiredPRs {
		if !seen[required] {
			return nil, db.DeliveryGap("missing_pr:" + strconv.FormatInt(required, 10))
		}
	}
	extra := map[string]fulfillment.Target{}
	for k, u := range plan.Units {
		if u.Target.PublicPR != "" || u.Target.Repository != 0 && u.Target.Repository != b.Remote.ID {
			extra[k] = u.Target
		}
	}
	for _, m := range in.Merges[:len(in.Merges)-1] {
		if len(m.Onward)+len(m.Additional) != 0 {
			return nil, db.ErrInvalidCommand
		}
	}
	last := in.Merges[len(in.Merges)-1]
	if len(last.Additional) != len(extra) {
		return nil, db.DeliveryGap("provide PR chains for all additional repositories")
	}
	for k := range extra {
		if len(last.Additional[k]) == 0 {
			return nil, db.DeliveryGap(k + ": supply PR chain to main")
		}
	}
	if !check.verified {
		check.extra = extra
		check.binding, check.branch, check.target = b, branch, target
		return nil, errVerifyDelivery
	}
	if !reflect.DeepEqual(extra, check.extra) || b != check.binding || branch != check.branch || target != check.target {
		return nil, pgx.ErrNoRows
	}
	if time.Now().After(check.deadline) {
		return nil, context.DeadlineExceeded
	}
	data, _ := json.Marshal(in.Merges)
	return &db.VerifiedDelivery{Branch: branch, BindingRevision: b.Revision, Snapshot: in.Snapshot.String(), Repository: b.Remote.ID, Target: target, Merges: data, Result: in.Merges[len(in.Merges)-1].Result}, nil
}
