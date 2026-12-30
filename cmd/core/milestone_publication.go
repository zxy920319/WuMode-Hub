package main

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/zxy920319/WuMode-Hub/internal/adapters/githubapp"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

func verifyPublication(provider *githubapp.MilestoneCheck, v db.Publication, runtime string) error {
	if runtime != "" {
		tip, err := provider.BranchHead("main")
		if err != nil {
			return err
		}
		if tip != runtime {
			return db.DeliveryGap("verify actual deployment against latest main")
		}
		return provider.Ancestor(v.Result, tip)
	}
	if v.Result != "" {
		if v.Revision == 1 {
			if err := verifyContributions(provider, v); err != nil {
				return err
			}
		}
		return provider.VerifyIntegration(v.Repo.Branch, v.Repo.TargetBranch, v.Base, v.Head, v.Base, v.Result, v.PR)
	}
	for _, ref := range []struct{ branch, want string }{{v.Repo.Branch, v.Head}, {v.Repo.TargetBranch, v.Base}} {
		actual, err := provider.BranchHead(ref.branch)
		if err != nil {
			return err
		}
		if actual != ref.want {
			return db.DeliveryGap("synchronize and retest " + ref.branch)
		}
	}
	return verifyContributions(provider, v)
}

func verifyContributions(provider *githubapp.MilestoneCheck, v db.Publication) error {
	key, err := provider.Contributions(v.Base, v.Head, v.Contributions)
	if key != "" && errors.Is(err, githubapp.ErrInvalid) {
		return db.DeliveryGap("missing contribution: " + key)
	}
	return err
}

// Use only fixed labels and counts. Never include request URLs, headers,
// provider messages or the caller's payload in the diagnostic.
func milestoneDiagnostics(w http.ResponseWriter, c *githubapp.MilestoneCheck, stage string, err error) bool {
	outcome := "verified"
	var gap db.DeliveryGap
	var limit githubapp.RateLimit
	limited := errors.As(err, &limit)
	switch {
	case limited:
		outcome = "limited"
	case errors.Is(err, githubapp.ErrDenied):
		outcome = "denied"
	case errors.As(err, &gap) && strings.HasPrefix(gap.Error(), "synchronize and retest "):
		outcome = "branch_moved"
	case errors.Is(err, githubapp.ErrInvalid) || errors.As(err, &gap):
		outcome = "mismatch"
	case err != nil:
		outcome = "unavailable"
	}
	slog.Info("milestone GitHub verification", "stage", stage, "auth", c.Auth, "requests", c.Requests, "hits", c.Hits, "endpoint", c.Endpoint, "result", outcome, "retry_after", limit.Seconds)
	if !limited {
		return false
	}
	w.Header().Set("Retry-After", strconv.FormatInt(limit.Seconds, 10))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusTooManyRequests)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"machine_code": githubapp.ErrLimited.Error(), "stage": stage, "auth": c.Auth, "endpoint": c.Endpoint,
		"retry_after": limit.Seconds, "state": "pending_verification", "next": "retry_same_request",
	})
	return true
}
