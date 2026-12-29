package githubapp

import (
	"context"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
	"net/url"
)

func (a *App) readRepo(ctx context.Context, r repository.Remote, path string, out any) error {
	if !r.Valid() {
		return ErrInvalid
	}
	path = "repos/" + r.FullName + path
	if a.Selected(r.ID) {
		return a.get(ctx, r.ID, path, out)
	}
	return public(ctx, path, out)
}

func (a *App) BranchHead(ctx context.Context, r repository.Remote, branch string) (string, error) {
	if !repository.ValidBranch(branch) {
		return "", ErrInvalid
	}
	var ref struct {
		Ref    string
		Object struct{ Type, SHA string }
	}
	if err := a.readRepo(ctx, r, "/git/ref/heads/"+url.PathEscape(branch), &ref); err != nil {
		return "", err
	}
	if ref.Ref != "refs/heads/"+branch || ref.Object.Type != "commit" || !validSHA(ref.Object.SHA) {
		return "", ErrInvalid
	}
	return ref.Object.SHA, nil
}

// Verify the exact first and second parents. Merely finding a SHA on an
// unrelated ref, or observing a target advance, is insufficient.
func (a *App) VerifyIntegration(ctx context.Context, r repository.Remote, branch, target, base, source, before, after string, pr int64) error {
	if !validSHA(source) || !validSHA(before) || !validSHA(after) || !repository.ValidBranch(branch) || !repository.ValidBranch(target) || target == "main" && pr <= 0 || branch == target {
		return ErrInvalid
	}
	var identity struct {
		ID   int64
		Name string `json:"full_name"`
	}
	if err := a.readRepo(ctx, r, "", &identity); err != nil {
		return err
	}
	if identity.ID != r.ID || identity.Name != r.FullName {
		return ErrInvalid
	}
	var commit struct {
		SHA     string
		Parents []struct{ SHA string }
	}
	if err := a.readRepo(ctx, r, "/git/commits/"+after, &commit); err != nil {
		return err
	}
	if commit.SHA != after || len(commit.Parents) != 2 || commit.Parents[0].SHA != before || commit.Parents[1].SHA != source {
		return ErrInvalid
	}
	if target == "main" {
		// At publication the candidate already contains the checked base.
		// Its identity and the two parents above bind that exact verification.
		if pr > 0 {
			return a.VerifyMerged(ctx, PRSource{Remote: r, Number: pr}, branch, target, source, after)
		}
	}
	if err := a.VerifyAncestor(ctx, r, base, before); err != nil {
		return err
	}
	if err := a.VerifyAncestor(ctx, r, base, source); err != nil {
		return err
	}
	if pr > 0 {
		return a.VerifyMerged(ctx, PRSource{Remote: r, Number: pr}, branch, target, source, after)
	}
	tip, err := a.BranchHead(ctx, r, target)
	if err != nil {
		return err
	}
	return a.VerifyAncestor(ctx, r, after, tip)
}
