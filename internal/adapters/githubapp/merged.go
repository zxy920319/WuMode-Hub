package githubapp

import (
	"context"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
	"net/url"
)

// Check the provider's merged PR and current reachability, including after a force push.
func (a *App) VerifyMerged(ctx context.Context, src PRSource, branch, target, head, result string) error {
	if !validSHA(head) || !validSHA(result) || !repository.ValidBranch(branch) || !repository.ValidBranch(target) || branch == target {
		return ErrInvalid
	}
	pr, err := a.ReadPull(ctx, src)
	if err != nil {
		return err
	}
	if !pr.Merged || pr.SHA != result || pr.Head.Ref != branch || pr.Head.SHA != head || pr.Head.Repo.ID != src.Remote.ID || pr.Base.Ref != target {
		return ErrInvalid
	}
	get := func(path string, out any) error {
		path = "repos/" + src.Remote.FullName + "/" + path
		if a.Selected(src.Remote.ID) {
			return a.get(ctx, src.Remote.ID, path, out)
		}
		return public(ctx, path, out)
	}
	var ref struct {
		Ref    string
		Object struct{ Type, SHA string }
	}
	if err = get("git/ref/heads/"+url.PathEscape(target), &ref); err != nil {
		return err
	}
	tip := ref.Object.SHA
	if ref.Ref != "refs/heads/"+target || ref.Object.Type != "commit" || !validSHA(tip) {
		return ErrInvalid
	}
	return a.VerifyAncestor(ctx, src.Remote, result, tip)
}

// VerifyAncestor checks the exact parent PR head, even when the target has advanced.
func (a *App) VerifyAncestor(ctx context.Context, remote repository.Remote, result, tip string) error {
	if !remote.Valid() || !validSHA(result) || !validSHA(tip) {
		return ErrInvalid
	}
	if tip == result {
		return nil
	}
	var cmp struct {
		Status string
		Base   struct{ SHA string } `json:"base_commit"`
		Behind int                  `json:"behind_by"`
	}
	// GitHub includes file patches on page one. For distant ancestors
	// that exceeds the response cap. Only compare metadata is needed.
	path := "repos/" + remote.FullName + "/compare/" + result + "..." + tip + "?page=2&per_page=1"
	var err error
	if a.Selected(remote.ID) {
		err = a.get(ctx, remote.ID, path, &cmp)
	} else {
		err = public(ctx, path, &cmp)
	}
	if err != nil {
		return err
	}
	if cmp.Status != "ahead" || cmp.Base.SHA != result || cmp.Behind != 0 {
		return ErrInvalid
	}
	return nil
}
