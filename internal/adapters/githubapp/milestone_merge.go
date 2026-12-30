package githubapp

import (
	"context"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
	"net/url"
)

type repoReader struct {
	ctx    context.Context
	app    *App
	remote repository.Remote
	check  *MilestoneCheck
}

func (r repoReader) get(endpoint, path string, out any) error {
	if !r.remote.Valid() {
		return ErrInvalid
	}
	if r.check != nil {
		if err := r.check.before(endpoint); err != nil {
			return err
		}
	}
	path = "repos/" + r.remote.FullName + path
	var err error
	if r.app.Selected(r.remote.ID) {
		err = r.app.get(r.ctx, r.remote.ID, path, out)
	} else {
		err = public(r.ctx, path, out)
	}
	if err != nil && r.check != nil {
		return r.check.failed(err)
	}
	return err
}

func (r repoReader) branchHead(branch string) (string, error) {
	if !repository.ValidBranch(branch) {
		return "", ErrInvalid
	}
	var ref struct {
		Ref    string
		Object struct{ Type, SHA string }
	}
	if err := r.get("ref", "/git/ref/heads/"+url.PathEscape(branch), &ref); err != nil {
		return "", err
	}
	if ref.Ref != "refs/heads/"+branch || ref.Object.Type != "commit" || !validSHA(ref.Object.SHA) {
		return "", ErrInvalid
	}
	return ref.Object.SHA, nil
}

// Verify the exact first and second parents. Merely finding a SHA on an
// unrelated ref, or observing a target advance, is insufficient.
func (c *MilestoneCheck) VerifyIntegration(branch, target, base, source, before, after string, pr int64) error {
	if !validSHA(source) || !validSHA(before) || !validSHA(after) || !repository.ValidBranch(branch) || !repository.ValidBranch(target) || target == "main" && pr <= 0 || branch == target {
		return ErrInvalid
	}
	if err := c.verifyParents(after, before, source); err != nil {
		return err
	}
	if target == "main" {
		// At publication the candidate already contains the checked base.
		// Its identity and the two parents above bind that exact verification.
		return c.reader.merged(pr, branch, target, source, after)
	}
	if err := c.Ancestor(base, before); err != nil {
		return err
	}
	if err := c.Ancestor(base, source); err != nil {
		return err
	}
	if pr > 0 {
		return c.reader.merged(pr, branch, target, source, after)
	}
	tip, err := c.BranchHead(target)
	if err != nil {
		return err
	}
	return c.Ancestor(after, tip)
}

func (c *MilestoneCheck) verifyParents(after, before, source string) error {
	c.graph.mu.RLock()
	pair, ok := c.graph.parents[after]
	c.graph.mu.RUnlock()
	if ok {
		if pair != [2]string{before, source} {
			return ErrInvalid
		}
		c.Hits++
		return nil
	}
	var commit struct {
		SHA     string
		Parents []struct{ SHA string }
	}
	if err := c.reader.get("commit", "/git/commits/"+after, &commit); err != nil {
		return err
	}
	if commit.SHA != after || len(commit.Parents) != 2 || commit.Parents[0].SHA != before || commit.Parents[1].SHA != source {
		return ErrInvalid
	}
	c.graph.remember(after, before, source)
	return nil
}
