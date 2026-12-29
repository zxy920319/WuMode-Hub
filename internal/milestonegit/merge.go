package milestonegit

import (
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
	"os/exec"
	"slices"
	"strings"
)

type MergeRequest struct {
	ResultID uuid.UUID `json:"result_id"`
	Base     string    `json:"base_commit"`
	Source   string    `json:"result_commit"`
	Paths    []string  `json:"changed_paths"`
	Before   string    `json:"before"`
}
type Integration struct {
	ResultID uuid.UUID `json:"result_id"`
	Revision int64     `json:"baseline_revision"`
	Before   string    `json:"before"`
	After    string    `json:"after"`
	PR       int64     `json:"pr,omitempty"`
}

// Work in the object database. No checkout or user's index is ever reset.
// The receiving Git server serializes updates to the ref. A competing push
// cannot fast-forward to our sibling merge commit.
func (l local) integrate(r Request) (Report, error) {
	m := r.Merge
	var zero Report
	if m == nil || !r.Valid() || r.TicketID == uuid.Nil || m.ResultID == uuid.Nil || !repository.ValidBranch(r.WorkBranch) || r.Branch == r.WorkBranch || !sha.MatchString(m.Source) || !sha.MatchString(m.Before) || !sha.MatchString(m.Base) || len(m.Paths) == 0 {
		return zero, repository.ErrConfig
	}
	if r.Protection != "direct" {
		return zero, fmt.Errorf("protected target: use the repository PR workflow from %s to %s; submit merged PR number", r.WorkBranch, r.Branch)
	}
	tip, err := l.remoteHead(r.Branch)
	if err != nil || tip == "" {
		return zero, errors.New("cannot verify integration ref")
	}
	if _, err = l.git("", "fetch", "--no-tags", "--no-write-fetch-head", "origin", tip); err != nil {
		return zero, err
	}
	receipt := Integration{ResultID: m.ResultID, Revision: r.Revision, Before: m.Before}
	report := Report{Repository: r.Repository, MilestoneID: r.MilestoneID, Revision: r.Revision, Head: tip, Integration: &receipt}
	// Reconcile an earlier push even when another child has since merged.
	if tip != m.Before {
		chain, err := l.git("", "log", "--first-parent", "--format=%H %P", m.Before+".."+tip)
		if err != nil {
			return zero, err
		}
		for _, row := range strings.Split(chain, "\n") {
			fields := strings.Fields(row)
			if len(fields) == 3 && fields[1] == m.Before && fields[2] == m.Source {
				receipt.After = fields[0]
				return report, nil
			}
		}
		return zero, errors.New("integration target moved: review and retest against the new head")
	}
	head, err := l.git("", "rev-parse", "--verify", "refs/heads/"+r.WorkBranch)
	if err != nil || head != m.Source {
		remote, err := l.remoteHead(r.WorkBranch)
		if err != nil || remote != m.Source {
			return zero, errors.New("submitted work branch does not match")
		}
		if _, err = l.git("", "fetch", "--no-tags", "--no-write-fetch-head", "origin", remote); err != nil {
			return zero, err
		}
	}
	for _, pair := range [][2]string{{r.BaseCommit, m.Base}, {m.Base, m.Before}, {m.Base, m.Source}} {
		if _, err = l.git("", "merge-base", "--is-ancestor", pair[0], pair[1]); err != nil {
			return zero, errors.New("unverified common baseline")
		}
	}
	if _, err = l.git("", "merge-base", "--is-ancestor", m.Source, tip); err == nil {
		return zero, errors.New("already present: reconcile original receipt")
	}
	cmd := exec.CommandContext(l.ctx, "git", "diff", "--no-renames", "--name-only", "-z", m.Base, m.Source, "--")
	cmd.Dir = l.dir
	raw, err := cmd.Output()
	paths := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	expected := slices.Clone(m.Paths)
	slices.Sort(expected)
	slices.Sort(paths)
	if err != nil || !slices.Equal(paths, expected) {
		return zero, errors.New("changed paths differ from submitted scope")
	}
	tree, err := l.git("", "merge-tree", "--write-tree", tip, m.Source)
	if err != nil || !sha.MatchString(tree) {
		return zero, errors.New("merge conflict: preserve both heads and return to contributor for repair and retest")
	}
	receipt.After, err = l.git("Integrate "+r.TicketID.String()+" result "+m.ResultID.String()+"\n", "commit-tree", tree, "-p", tip, "-p", m.Source)
	if err != nil {
		return zero, err
	}
	if now, err := l.remoteHead(r.Branch); err != nil || now != tip {
		return zero, errors.New("target changed before push: review and retest")
	}
	_, pushErr := l.git("", "push", "origin", receipt.After+":refs/heads/"+r.Branch)
	now, err := l.remoteHead(r.Branch)
	if err != nil || now != receipt.After {
		if pushErr != nil {
			return zero, fmt.Errorf("push unconfirmed: reconcile permissions, protection and target before retry: %w", pushErr)
		}
		return zero, errors.New("reconcile the target with the same request")
	}
	report.Head = now
	return report, nil
}
