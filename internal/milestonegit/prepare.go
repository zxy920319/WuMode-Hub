package milestonegit

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

// Prepare operates only in a local, trusted checkout. The Hub never runs a
// submitted command, opens the supplied path or receives a GitHub token.
type Request struct {
	Merge *MergeRequest `json:"merge,omitempty"`
	Repository
	MilestoneID uuid.UUID `json:"milestone_id"`
	Revision    int64     `json:"baseline_revision"`
	TicketID    uuid.UUID `json:"ticket_id"`
	WorkBranch  string    `json:"work_branch"`
	Checkout    string    `json:"checkout"`
}
type Report struct {
	Integration *Integration `json:"integration,omitempty"`
	Repository
	MilestoneID uuid.UUID `json:"milestone_id"`
	Revision    int64     `json:"baseline_revision,omitempty"`
	Head        string    `json:"integration_head,omitempty"`
	Checkout    string    `json:"checkout,omitempty"`
	Dirty       bool      `json:"dirty"`
}

type local struct {
	ctx context.Context
	dir string
}

func (l local) git(input string, args ...string) (string, error) {
	cmd := exec.CommandContext(l.ctx, "git", args...)
	cmd.Dir = l.dir
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return strings.TrimSpace(string(out)), nil
}

func (l local) remoteHead(branch string) (string, error) {
	ref := "refs/heads/" + branch
	out, err := l.git("", "ls-remote", "--heads", "origin", ref)
	if err != nil || out == "" {
		return "", err
	}
	oid, name, _ := strings.Cut(out, "\t")
	if name != ref || !sha.MatchString(oid) {
		return "", errors.New("unexpected remote ref")
	}
	return oid, nil
}

func (l local) clean() error {
	out, err := l.git("", "status", "--porcelain")
	if err != nil {
		return err
	}
	if out != "" {
		return errors.New("dirty checkout")
	}
	return nil
}

// Git may expand an 8.3 temporary path or canonicalize its drive letter on
// Windows. Match the directory identity rather than its spelling.
func sameDirectory(a, b string) bool {
	left, err := os.Stat(a)
	if err != nil || !left.IsDir() {
		return false
	}
	right, err := os.Stat(b)
	return err == nil && os.SameFile(left, right)
}

// GitHub's create-ref endpoint fails for an existing ref, even if a normal
// push would have fast-forwarded it. Never update a colliding branch.
func Prepare(ctx context.Context, dir string, r Request) (Report, error) {
	remote := repository.Remote{ID: r.GitHubID, FullName: r.Repository.Repository}
	if !remote.Valid() || !repository.ValidBranch(r.Branch) || !repository.ValidBranch(r.TargetBranch) || r.Branch == r.TargetBranch || r.Branch == "main" || r.MilestoneID == uuid.Nil {
		return Report{}, repository.ErrConfig
	}
	l := local{ctx, dir}
	origin, err := l.git("", "remote", "get-url", "origin")
	if err != nil || remote.CheckURL(origin) != nil {
		return Report{}, repository.ErrMismatch
	}
	api := func(path string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "gh", append([]string{"api", "--hostname", "github.com", "repos/" + remote.FullName + path}, args...)...)
		cmd.Dir = dir
		return cmd.Output()
	}
	data, err := api("")
	var observed struct {
		ID   int64
		Name string `json:"full_name"`
	}
	if err != nil || json.Unmarshal(data, &observed) != nil || observed.ID != remote.ID || !strings.EqualFold(observed.Name, remote.FullName) {
		return Report{}, repository.ErrMismatch
	}
	hash := sha256.New()
	mode := "direct"
	for _, branch := range []string{r.TargetBranch, r.Branch} {
		rules, err := api("/rules/branches/" + url.PathEscape(branch))
		if err != nil {
			return Report{}, fmt.Errorf("cannot read repository rules: %w", err)
		}
		var entries []struct{ Type string }
		if json.Unmarshal(rules, &entries) != nil {
			return Report{}, errors.New("invalid branch rules")
		}
		for _, entry := range entries {
			if branch == r.Branch && (entry.Type == "pull_request" || entry.Type == "update") {
				mode = "pr"
			}
		}
		hash.Write(rules)
	}
	fingerprint := fmt.Sprintf("%x", hash.Sum(nil))
	if r.RulesHash != "" && r.RulesHash != fingerprint || r.Protection != "" && r.Protection != mode {
		return Report{}, errors.New("branch rules changed: review baseline")
	}
	r.Protection, r.RulesHash = mode, fingerprint
	if r.Merge != nil {
		if !r.Valid() || r.Revision < 1 || r.RulesHash == "" {
			return Report{}, repository.ErrConfig
		}
		pushURL, err := l.git("", "remote", "get-url", "--push", "origin")
		if err != nil || remote.CheckURL(pushURL) != nil {
			return Report{}, repository.ErrMismatch
		}
		return l.integrate(r)
	}
	return l.prepare(r, func(oid string) error {
		_, err := api("/git/refs", "--method", "POST", "-f", "ref=refs/heads/"+r.Branch, "-f", "sha="+oid)
		return err
	})
}

// Reserve atomically in the common Git directory. A missing ref is different
// from a failed lookup, so an unavailable repository never means "create".
func (l local) reserve(branch, owner, oid string, remoteExists, work bool) (string, error) {
	ref := fmt.Sprintf("refs/wumode/prepared/%x", sha256.Sum256([]byte(branch)))
	existing, err := l.git("", "for-each-ref", "--format=%(objectname)", ref)
	if err != nil {
		return "", err
	}
	if existing != "" {
		data, err := l.git("", "cat-file", "blob", existing)
		base, prior, _ := strings.Cut(data, "\n")
		if err != nil || prior != owner || !sha.MatchString(base) {
			return "", errors.New("branch reserved by another task")
		}
		return base, nil
	}
	if remoteExists {
		return "", errors.New("unowned remote branch exists")
	}
	blob, err := l.git(oid+"\n"+owner, "hash-object", "-w", "--stdin")
	if err != nil {
		return "", err
	}
	txn := "create " + ref + " " + blob + "\n"
	if work {
		txn += "create refs/heads/" + branch + " " + oid + "\n"
	} else {
		txn += "verify refs/heads/" + branch + " " + strings.Repeat("0", 40) + "\n"
	}
	_, err = l.git(txn, "update-ref", "--stdin")
	return oid, err
}

func (l local) prepare(r Request, create func(string) error) (Report, error) {
	var zero Report
	if err := l.clean(); err != nil {
		return zero, err
	}
	work := r.TicketID != uuid.Nil
	target, branch := r.TargetBranch, r.Branch
	if work {
		if !r.Valid() || r.Revision < 1 || !repository.ValidBranch(r.WorkBranch) || r.WorkBranch == r.Branch || r.WorkBranch == r.TargetBranch || r.WorkBranch == "main" || !filepath.IsAbs(r.Checkout) {
			return zero, repository.ErrConfig
		}
		target, branch = r.Branch, r.WorkBranch
		r.Checkout = filepath.Clean(r.Checkout)
	} else if r.Checkout != "" || r.WorkBranch != "" {
		return zero, repository.ErrConfig
	}
	oid, err := l.remoteHead(target)
	if err != nil || oid == "" {
		return zero, errors.New("integration target unavailable")
	}
	if _, err = l.git("", "fetch", "--no-tags", "--no-write-fetch-head", "origin", oid); err != nil {
		return zero, err
	}
	observed, err := l.remoteHead(branch)
	if err != nil {
		return zero, err
	}
	if work {
		if _, err = l.git("", "merge-base", "--is-ancestor", r.BaseCommit, oid); err != nil {
			return zero, errors.New("integration history diverged")
		}
	}
	owner, _ := json.Marshal([]any{r.GitHubID, r.MilestoneID, r.TicketID, target, r.Checkout})
	base, err := l.reserve(branch, string(owner), oid, observed != "", work)
	if err != nil {
		return zero, err
	}
	if !work {
		if observed == "" {
			if oid != base {
				return zero, errors.New("target changed during preparation")
			}
			if err = create(base); err != nil {
				return zero, fmt.Errorf("branch creation unconfirmed, reconcile before retry: %w", err)
			}
			observed, err = l.remoteHead(branch)
			if err != nil || observed != base {
				return zero, errors.New("branch creation not confirmed")
			}
		} else {
			if _, err = l.git("", "fetch", "--no-tags", "--no-write-fetch-head", "origin", observed); err != nil {
				return zero, err
			}
			if _, err = l.git("", "merge-base", "--is-ancestor", base, observed); err != nil {
				return zero, errors.New("integration branch replaced")
			}
		}
	} else {
		if base != oid {
			return zero, errors.New("integration head moved, review prepared checkout")
		}
		if _, err = os.Lstat(r.Checkout); errors.Is(err, os.ErrNotExist) {
			if _, err = l.git("", "worktree", "add", "--", r.Checkout, branch); err != nil {
				return zero, err
			}
		} else if err != nil {
			return zero, err
		}
		wt := local{l.ctx, r.Checkout}
		common, err := l.git("", "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			return zero, err
		}
		other, err := wt.git("", "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil || !sameDirectory(common, other) {
			return zero, errors.New("checkout occupied by another repository")
		}
		here, err := wt.git("", "rev-parse", "--show-toplevel")
		if err != nil || !sameDirectory(here, r.Checkout) {
			return zero, errors.New("checkout path mismatch")
		}
		actual, err := wt.git("", "symbolic-ref", "HEAD")
		if err != nil || actual != "refs/heads/"+branch {
			return zero, errors.New("checkout occupied by another branch")
		}
		head, err := wt.git("", "rev-parse", "HEAD")
		if err != nil || head != base {
			return zero, errors.New("work branch advanced")
		}
		if err = wt.clean(); err != nil {
			return zero, err
		}
		observed, err = l.remoteHead(target)
		if err != nil || observed != base {
			return zero, errors.New("integration head changed, review before start")
		}
	}
	r.Repository.Branch, r.Repository.TargetBranch, r.BaseCommit = branch, target, base
	return Report{Repository: r.Repository, MilestoneID: r.MilestoneID, Revision: r.Revision, Head: observed, Checkout: r.Checkout}, nil
}
