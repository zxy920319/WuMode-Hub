package githubapp

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

// Protection reports active rules, never grants or changes repository permissions.
type Protection struct{ PR, Ticket string }

type branchRule struct {
	Type       string
	Parameters struct {
		Checks []struct {
			Context string
			App     int64 `json:"integration_id"`
		} `json:"required_status_checks"`
	}
}

func (a *App) appNumber(ctx context.Context) int64 {
	jwt, err := a.jwt()
	if err != nil {
		return 0
	}
	c, err := a.client(jwt)
	if err != nil {
		return 0
	}
	req, err := c.NewRequest(ctx, http.MethodGet, "app", nil)
	if err != nil {
		return 0
	}
	var data struct{ ID int64 }
	resp, err := c.Do(req, &data)
	if classify(resp, err) != nil {
		return 0
	}
	return data.ID
}

func (a *App) Protection(ctx context.Context, r repository.Remote, branch string) Protection {
	unknown := Protection{"unknown", "unknown"}
	if !a.Selected(r.ID) || !r.Valid() || !repository.ValidBranch(branch) {
		return unknown
	}
	info, err := a.Lookup(ctx, r.ID)
	if err != nil || !strings.EqualFold(info.FullName, r.FullName) {
		return unknown
	}
	base := "repos/" + info.FullName + "/"
	ref := url.PathEscape(branch)
	var b struct {
		Name      string
		Protected *bool
	}
	if a.get(ctx, r.ID, base+"branches/"+ref, &b) != nil || b.Name != branch || b.Protected == nil {
		return unknown
	}
	if !*b.Protected {
		return Protection{"off", "off"}
	}
	// A protected branch can also use classic protection, which the app may
	// not be able to read. Absence from the rules endpoint is inconclusive.
	var rules []branchRule
	if a.get(ctx, r.ID, base+"rules/branches/"+ref+"?per_page=100", &rules) != nil {
		return unknown
	}
	result := unknown
	for _, rule := range rules {
		if rule.Type == "pull_request" {
			result.PR = "active"
		}
		if rule.Type != "required_status_checks" {
			continue
		}
		for _, check := range rule.Parameters.Checks {
			if check.Context != "wumode/ticket-v1" {
				continue
			}
			if check.App <= 0 {
				result.Ticket = "unbound"
				continue
			}
			if id := a.appNumber(ctx); id > 0 {
				if id != check.App {
					result.Ticket = "mismatch"
				} else if result.Ticket == "unknown" {
					result.Ticket = "configured"
				}
			}
		}
	}
	return result
}
