// Package repository resolves GitHub targets from persisted project state.
// No operation reads a checkout, remote alias, or process working directory.
package repository

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/zxy920319/WuMode-Hub/internal/core/executioncontext"
)

var (
	ErrUnbound  = errors.New("REPOSITORY_UNBOUND")
	ErrMismatch = errors.New("REPOSITORY_MISMATCH")
	ErrConfig   = errors.New("INVALID_REPOSITORY_CONFIGURATION")
	ErrChanged  = executioncontext.ErrTargetChanged
)

// Remote comes from the trusted provider adapter. Names may change while ID persists.
type Remote struct {
	ID       int64
	FullName string
}

type Binding struct {
	ProjectID, ID  string
	Remote         Remote
	Branch, Method string
	Revision       uint64
}

type Target struct {
	Binding
	BranchName string
}

var slug = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}/[a-zA-Z0-9._-]{1,100}$`)

func (r Remote) URL() string { return "https://github.com/" + r.FullName + ".git" }
func (r Remote) Valid() bool { return r.ID > 0 && ValidFullName(r.FullName) }

func ValidFullName(fullName string) bool {
	_, name, _ := strings.Cut(fullName, "/")
	return slug.MatchString(fullName) && name != "." && name != ".."
}

var pullLink = regexp.MustCompile("^https://github[.]com/([^/]+/[^/]+)/pull/([1-9][0-9]*)/?$")

// ParsePullLink returns a locator, never a trusted repository identity.
func ParsePullLink(link string) (string, int64, bool) {
	m := pullLink.FindStringSubmatch(link)
	if m == nil || !ValidFullName(m[1]) {
		return "", 0, false
	}
	n, err := strconv.ParseInt(m[2], 10, 64)
	return m[1], n, err == nil
}

// CheckURL accepts only the observed GitHub HTTPS name. Never infer identity
// from trailing path components, redirects or user-provided aliases.
func (r Remote) CheckURL(raw string) error {
	if !r.Valid() || !utf8.ValidString(raw) {
		return ErrMismatch
	}
	for _, ch := range raw {
		if ch > 127 {
			return ErrMismatch
		}
	}
	if !strings.EqualFold(raw, r.URL()) && !strings.EqualFold(raw, strings.TrimSuffix(r.URL(), ".git")) {
		return ErrMismatch
	}
	return nil
}

func ValidBranch(branch string) bool {
	if branch == "" || len(branch) > 200 || !utf8.ValidString(branch) || branch == "@" || branch == "HEAD" || strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "refs/") || strings.HasSuffix(branch, ".") || strings.Contains(branch, "..") || strings.Contains(branch, "@{") || strings.ContainsAny(branch, "\\~^:?*[]") {
		return false
	}
	for _, r := range branch {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	for _, part := range strings.Split(branch, "/") {
		if part == "" || part[0] == '.' || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

func (b Binding) Validate() error {
	if b == (Binding{}) {
		return ErrUnbound
	}
	if b.ID == "" || b.ProjectID == "" || b.Revision == 0 || !b.Remote.Valid() || !ValidBranch(b.Branch) {
		return ErrConfig
	}
	switch b.Method {
	case "merge", "squash", "rebase":
		return nil
	}
	return ErrConfig
}

// Resolve takes branches from the ticket's ancestors, nearest first. The
// ticket's own work branch only affects its children.
func (b Binding) Resolve(ancestors ...string) (Target, error) {
	if err := b.Validate(); err != nil {
		return Target{}, err
	}
	for _, branch := range ancestors {
		if branch == "" {
			continue
		}
		if !ValidBranch(branch) {
			return Target{}, ErrConfig
		}
		return Target{b, branch}, nil
	}
	return Target{b, b.Branch}, nil
}

func (t Target) Ref() string { return "refs/heads/" + t.BranchName }

func (t Target) Check(current Target) error {
	if err := current.Validate(); err != nil {
		return err
	}
	if current != t || !ValidBranch(t.BranchName) {
		return ErrChanged
	}
	return nil
}

func (t Target) Snapshot() (*executioncontext.Repository, error) {
	if err := t.Check(t); err != nil {
		return nil, err
	}
	return &executioncontext.Repository{ID: t.ID, GitHubID: strconv.FormatInt(t.Remote.ID, 10), CanonicalURL: t.Remote.URL(), IntegrationBranch: t.BranchName, ConfigurationRevision: t.Revision, MergeMethod: t.Method}, nil
}
