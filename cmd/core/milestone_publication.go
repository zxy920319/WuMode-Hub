package main

import (
	"context"
	"errors"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/githubapp"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

func (s *ownerServer) verifyPublication(ctx context.Context, v db.Publication) error {
	repo := repository.Remote{ID: v.Repository, FullName: v.Repo.Repository}
	if v.Result != "" {
		return s.github.VerifyIntegration(ctx, repo, v.Repo.Branch, v.Repo.TargetBranch, v.Base, v.Head, v.Base, v.Result, v.PR)
	}
	for branch, want := range map[string]string{v.Repo.Branch: v.Head, v.Repo.TargetBranch: v.Base} {
		actual, err := s.github.BranchHead(ctx, repo, branch)
		if err != nil {
			return err
		}
		if actual != want {
			return db.DeliveryGap("synchronize and retest " + branch)
		}
	}
	if err := s.github.VerifyAncestor(ctx, repo, v.Base, v.Head); err != nil {
		return err
	}
	checked := map[string]bool{v.Base: true, v.Head: true}
	for key, sha := range v.Contributions {
		if checked[sha] {
			continue
		}
		err := s.github.VerifyAncestor(ctx, repo, sha, v.Head)
		if errors.Is(err, githubapp.ErrInvalid) {
			return db.DeliveryGap("missing contribution: " + key)
		}
		if err != nil {
			return err
		}
		checked[sha] = true
	}
	return nil
}
