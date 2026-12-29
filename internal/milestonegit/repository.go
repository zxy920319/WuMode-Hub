// Package milestonegit prepares Git checkouts on the developer's machine.
package milestonegit

import (
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
	"regexp"
	"strings"
)

type Repository struct {
	GitHubID     int64  `json:"github_id,omitempty"`
	Repository   string `json:"repository,omitempty"`
	Branch       string `json:"branch,omitempty"`
	BaseCommit   string `json:"base_commit,omitempty"`
	TargetBranch string `json:"target_branch,omitempty"`
	Protection   string `json:"protection,omitempty"`
	RulesHash    string `json:"rules_hash,omitempty"`
}

var sha = regexp.MustCompile("^[a-f0-9]{40}$")

func (r Repository) Valid() bool {
	return (repository.Remote{ID: r.GitHubID, FullName: r.Repository}).Valid() &&
		repository.ValidBranch(r.Branch) && repository.ValidBranch(r.TargetBranch) &&
		r.Branch != "main" && r.Branch != r.TargetBranch && sha.MatchString(r.BaseCommit) && strings.Trim(r.BaseCommit, "0") != "" && (r.Protection == "direct" || r.Protection == "pr")
}
