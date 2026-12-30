package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/milestonegit"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"reflect"
	"slices"
	"strings"
)

type PassingCheck struct {
	Passed   bool   `json:"passed"`
	Evidence string `json:"evidence"`
}
type Candidate struct {
	Manifest   string                  `json:"manifest"`
	Repository int64                   `json:"github_id"`
	Head       string                  `json:"head"`
	Base       string                  `json:"base"`
	Checks     map[string]PassingCheck `json:"checks"`
	Remaining  string                  `json:"remaining"`
	Extra      map[string]string       `json:"extra,omitempty"`
}
type Publication struct {
	Candidate
	Revision      int64                   `json:"revision"`
	Repo          milestonegit.Repository `json:"repo"`
	Contributions map[string]string       `json:"contributions"`
	PR            int64                   `json:"pr,omitempty"`
	Result        string                  `json:"result,omitempty"`
}
type PublicationRequest struct {
	Candidate
	Previous int64  `json:"previous"`
	PR       int64  `json:"pr"`
	Result   string `json:"result"`
}

func (q *Queries) publicationStatus(ctx context.Context, a RemoteContextParams, p *MilestoneProgress, canonical string, b MilestoneBaseline) error {
	// Bind the entire ordered scope and local versions, including non-code
	// contributions. Publication receipts themselves never change this key.
	data, err := json.Marshal(p.Items)
	if err != nil {
		return err
	}
	p.Manifest = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s/%d/%d/%s", canonical, p.Version, p.Baseline, data))))
	p.Deliveries = map[int64]Publication{}
	p.DeliveryGaps = []string{}
	if b.GitHubID == 0 {
		for _, x := range p.Items {
			if x.Type == "code" || len(x.Inner) > 0 {
				p.DeliveryGaps = append(p.DeliveryGaps, "missing_baseline")
				break
			}
		}
		return nil
	}
	binding, err := q.CurrentBinding(ctx, a.WorkspaceID, a.ProjectID)
	if err != nil {
		return err
	}
	if b.BindingRevision != binding.Revision || b.GitHubID != binding.Remote.ID || b.Repository.Repository != binding.Remote.FullName {
		p.DeliveryGaps = append(p.DeliveryGaps, "changed_binding")
		return nil
	}
	for _, repo := range append([]milestonegit.Repository{b.Repository}, b.Additional...) {
		var pub Publication
		err = q.db.QueryRow(ctx, `SELECT body FROM milestone_publications WHERE workspace_id=$1 AND project_id=$2 AND milestone_id=$3 AND manifest=$4 AND repository=$5 ORDER BY revision DESC LIMIT 1`, a.WorkspaceID, a.ProjectID, a.ID, p.Manifest, repo.GitHubID).Scan(&pub)
		if err == pgx.ErrNoRows {
			p.DeliveryGaps = append(p.DeliveryGaps, repo.Repository+":candidate")
			continue
		}
		if err != nil {
			return err
		}
		p.Deliveries[repo.GitHubID] = pub
		if pub.Result == "" {
			p.DeliveryGaps = append(p.DeliveryGaps, repo.Repository+":merge")
		}
	}
	return nil
}

func candidateProof(p MilestoneProgress, b MilestoneBaseline, in PublicationRequest) (Publication, error) {
	v := Publication{Candidate: in.Candidate, Contributions: map[string]string{}, Revision: in.Previous + 1}
	for _, repo := range append([]milestonegit.Repository{b.Repository}, b.Additional...) {
		if repo.GitHubID == in.Repository {
			v.Repo = repo
		}
	}
	if !v.Repo.Valid() || in.Manifest != p.Manifest || !p.Ready || !handoffSHA.MatchString(in.Base) || !handoffSHA.MatchString(in.Head) || in.Head == in.Base || strings.TrimSpace(in.Remaining) == "" {
		return v, ErrInvalidCommand
	}
	for _, key := range []string{"integration", "e2e", "build", "regression", "goal"} {
		if !in.Checks[key].Passed || strings.TrimSpace(in.Checks[key].Evidence) == "" {
			return v, DeliveryGap("missing passing check: " + key)
		}
	}
	for _, x := range p.Items {
		if proof := x.Integration; proof != nil && proof.Repo.GitHubID == v.Repository {
			if proof.Repo != v.Repo {
				return v, DeliveryGap("review contribution: " + x.Key)
			}
			v.Contributions[x.Key] = proof.After
		}
		for _, nested := range x.Inner {
			if nested.Repository == v.Repository {
				if nested.Repo.TargetBranch != v.Repo.Branch || nested.Result == "" {
					return v, DeliveryGap("nested target mismatch: " + x.Key)
				}
				v.Contributions[x.Key] = nested.Result
			}
		}
		if x.Type == "code" && x.State == "done" && x.Integration == nil && v.Repository == b.GitHubID {
			if !handoffSHA.MatchString(in.Extra[x.Key]) {
				return v, DeliveryGap("include completed contribution: " + x.Key)
			}
		}
	}
	for key, sha := range in.Extra {
		if !slices.ContainsFunc(p.Items, func(x MilestoneItem) bool { return x.Key == key }) || !handoffSHA.MatchString(sha) || v.Contributions[key] != "" {
			return v, ErrInvalidCommand
		}
		v.Contributions[key] = sha
	}
	if len(v.Contributions) == 0 {
		return v, DeliveryGap("missing repository contributions")
	}
	return v, nil
}

func (q *Queries) PublishMilestone(ctx context.Context, c Command, in remote.Request, verify func(Publication) error) (Reply, []Message, error) {
	a := RemoteContextParams{WorkspaceID: c.WorkspaceID, ProjectID: c.ProjectID, ID: in.Ticket}
	if err := q.LockTicketProject(ctx, a.WorkspaceID, a.ProjectID, true); err != nil {
		return Reply{}, nil, err
	}
	p, err := q.MilestoneProgress(ctx, a)
	if err != nil {
		return Reply{}, nil, err
	}
	var req PublicationRequest
	if json.Unmarshal(in.Task, &req) != nil || p.ID != a.ID || in.Version != p.Version || p.Snapshot == uuid.Nil || in.Snapshot != p.Snapshot || p.Manifest != req.Manifest {
		return Reply{}, nil, pgx.ErrNoRows
	}
	b, _, err := q.MilestoneBaseline(ctx, a.WorkspaceID, a.ProjectID, a.ID)
	if err != nil {
		return Reply{}, nil, err
	}
	if err = q.validateRepositories(ctx, a.WorkspaceID, a.ProjectID, p.Parent, &b); err != nil {
		return Reply{}, nil, err
	}
	if slices.Contains(p.DeliveryGaps, "changed_binding") {
		return Reply{}, nil, pgx.ErrNoRows
	}
	prior := p.Deliveries[req.Repository]
	if prior.Revision != req.Previous || prior.Result != "" {
		return Reply{}, nil, pgx.ErrNoRows
	}
	var v Publication
	if in.Kind == "milestone_candidate" {
		if req.PR != 0 || req.Result != "" {
			return Reply{}, nil, ErrInvalidCommand
		}
		v, err = candidateProof(p, b, req)
		if err != nil {
			return Reply{}, nil, err
		}
	} else {
		// A merged PR may arrive before its candidate was registered.
		// In that case bind all checks and contributions in this same receipt.
		if prior.Revision == 0 {
			if req.PR <= 0 {
				return Reply{}, nil, ErrInvalidCommand
			}
			prior, err = candidateProof(p, b, req)
			if err != nil {
				return Reply{}, nil, err
			}
			prior.Revision = 0
		}
		if req.Head != prior.Head || req.PR < 0 || !handoffSHA.MatchString(req.Result) || prior.Repo.TargetBranch == "main" && req.PR == 0 {
			return Reply{}, nil, ErrInvalidCommand
		}
		if p.Parent != uuid.Nil {
			outer, _, err := q.MilestoneBaseline(ctx, a.WorkspaceID, a.ProjectID, p.Parent)
			if err != nil {
				return Reply{}, nil, err
			}
			for _, repo := range append([]milestonegit.Repository{outer.Repository}, outer.Additional...) {
				if repo.GitHubID == req.Repository && repo.Protection == "pr" && req.PR == 0 {
					return Reply{}, nil, DeliveryGap("outer milestone requires PR")
				}
			}
		}
		v = prior
		v.PR, v.Result, v.Revision = req.PR, req.Result, prior.Revision+1
	}
	if err = verify(v); err != nil {
		return Reply{}, nil, err
	}
	_, err = q.db.Exec(ctx, `INSERT INTO milestone_publications(workspace_id,project_id,milestone_id,manifest,repository,revision,session_id,body) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, a.WorkspaceID, a.ProjectID, a.ID, p.Manifest, v.Repository, v.Revision, *c.SessionID, v)
	if err != nil {
		return Reply{}, nil, err
	}
	data, err := json.Marshal(v)
	if err != nil {
		return Reply{}, nil, err
	}
	body, err := json.Marshal(remote.Response{Session: *c.SessionID, Version: v.Revision, State: in.Kind, Context: data})
	return Reply{Status: 200, Body: body}, nil, err
}

func (v Publication) Matches(other Publication) bool { return reflect.DeepEqual(v, other) }
