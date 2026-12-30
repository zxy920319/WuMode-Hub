package githubapp

import (
	"context"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

// Check the provider's merged PR and current reachability, including after a force push.
func (a *App) VerifyMerged(ctx context.Context, src PRSource, branch, target, head, result string) error {
	return (repoReader{ctx: ctx, app: a, remote: src.Remote}).merged(src.Number, branch, target, head, result)
}

func (r repoReader) merged(number int64, branch, target, head, result string) error {
	src := PRSource{Remote: r.remote, Number: number}
	if !validSHA(head) || !validSHA(result) || !repository.ValidBranch(branch) || !repository.ValidBranch(target) || branch == target {
		return ErrInvalid
	}
	pr, err := r.pull(src.Number)
	if err != nil {
		return err
	}
	if !pr.Merged || pr.SHA != result || pr.Head.Ref != branch || pr.Head.SHA != head || pr.Head.Repo.ID != src.Remote.ID || pr.Base.Ref != target {
		return ErrInvalid
	}
	tip, err := r.branchHead(target)
	if err != nil {
		return err
	}
	return r.ancestor(result, tip)
}

// VerifyAncestor checks the exact parent PR head, even when the target has advanced.
func (a *App) VerifyAncestor(ctx context.Context, remote repository.Remote, result, tip string) error {
	return (repoReader{ctx: ctx, app: a, remote: remote}).ancestor(result, tip)
}

func (r repoReader) ancestor(result, tip string) error {
	if !r.remote.Valid() || !validSHA(result) || !validSHA(tip) {
		return ErrInvalid
	}
	if tip == result {
		return nil
	}
	if r.check != nil && r.check.graph.walk(tip)[result] {
		r.check.Hits++
		return nil
	}
	var cmp struct {
		Status string
		Base   struct{ SHA string } `json:"base_commit"`
		Behind int                  `json:"behind_by"`
	}
	// GitHub includes file patches on page one. For distant ancestors
	// that exceeds the response cap. Only compare metadata is needed.
	path := "/compare/" + result + "..." + tip + "?page=2&per_page=1"
	if err := r.get("compare", path, &cmp); err != nil {
		return err
	}
	if cmp.Status != "ahead" || cmp.Base.SHA != result || cmp.Behind != 0 {
		return ErrInvalid
	}
	if r.check != nil {
		r.check.graph.remember(tip, result, "")
	}
	return nil
}
