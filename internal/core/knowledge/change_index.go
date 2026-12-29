package knowledge

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ChangeIndex is the only subset passed to the Memory patch builder.
type ChangeIndex struct {
	RepositoryID int64     `json:"repository_id"`
	Repository   string    `json:"repository"`
	Number       int64     `json:"pr"`
	Target       string    `json:"target"`
	Merged       time.Time `json:"merged_at"`
	SHA          string    `json:"sha"`
	Summary      string    `json:"summary"`
	URL          string    `json:"url"`
}

func (c ChangeIndex) Key() string {
	return fmt.Sprintf("change:github-%d-pr-%d", c.RepositoryID, c.Number)
}

var prefix = regexp.MustCompile(`^[a-z]+(\([^()\n]+\))?!?:\s*`)
var sensitiveChange = regexp.MustCompile(`(?i)(https?://|@|bearer\b|password|secret|token\s*[:=]|api[_-]?key|private.key|github_pat_|gh[pousr]_|sk-|wu2_|[a-zA-Z0-9_=-]{32,}|[0-9]{1,3}(\.[0-9]{1,3}){3}|[a-z]:\\|/home/|/users/|密钥|密码|凭据|令牌)`)
var mergeSHA = regexp.MustCompile("^[a-f0-9]{40}$")

func ChangeSummary(title string) string {
	if sensitiveChange.MatchString(title) || strings.ContainsAny(title, "<>") {
		return ""
	}
	title = prefix.ReplaceAllString(strings.TrimSpace(title), "")
	title = strings.Join(strings.Fields(title), " ")
	if title == "" || utf8.RuneCountInString(title) > 180 {
		return ""
	}
	for _, r := range title {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return ""
		}
	}
	if strings.ContainsFunc(title, func(r rune) bool { return unicode.Is(unicode.Han, r) }) && !strings.ContainsRune("。！？.!?", []rune(title)[utf8.RuneCountInString(title)-1]) {
		title += "。"
	}
	return title
}

func (c ChangeIndex) line() (string, error) {
	if c.Merged.IsZero() || c.Summary == "" || c.Summary != ChangeSummary(c.Summary) || !mergeSHA.MatchString(c.SHA) || c.RepositoryID <= 0 || c.Number <= 0 {
		return "", ErrDocument
	}
	clean := strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]", "*", "\\*", "_", "\\_", "`", "\\`", "|", "\\|", "~", "\\~", "&", "&amp;").Replace(c.Summary)
	when := c.Merged.UTC()
	return fmt.Sprintf("- %s [%s#%d](%s) %s <!-- %s %s -->", when.Format(time.DateOnly), c.Repository, c.Number, c.URL, clean, c.Key(), when.Format(time.RFC3339)), nil
}

// MergeChangeIndex validates both old and new lines with the production
// corpus parser. Existing lines are never rewritten, including after a rename.
func (r *Registry) MergeChangeIndex(project, old string, rows []ChangeIndex) (string, string, error) {
	p, ok := r.Projects[project]
	if !ok || p.ID != project {
		return "", "", ErrRegistry
	}
	name := "data/projects/" + p.Slug + "/CHANGELOG.md"
	docs, err := changes(p, name, old)
	if err != nil {
		return "", "", err
	}
	type mark struct {
		key  string
		at   time.Time
		line string
	}
	existing := map[string]mark{}
	positions := map[int]mark{}
	for _, d := range docs {
		if _, dup := existing[d.ID]; dup {
			return "", "", ErrRegistry
		}
		at, _ := time.Parse(time.RFC3339, d.Metadata["merged_at"].(string))
		m := mark{d.ID, at, d.Markdown}
		existing[d.ID] = m
		positions[d.BodyLine] = m
	}
	pending := []mark{}
	for _, row := range rows {
		count := 0
		for id, other := range r.Projects {
			for _, repo := range other.Repositories {
				if repo.ID == fmt.Sprint(row.RepositoryID) {
					if id != project || repo.Branch != row.Target {
						return "", "", ErrRegistry
					}
					count++
				}
			}
		}
		if count != 1 {
			return "", "", ErrRegistry
		}
		line, e := row.line()
		if e != nil {
			return "", "", e
		}
		parsed, e := changes(p, name, line)
		if e != nil || len(parsed) != 1 || parsed[0].ID != row.Key() || strings.ContainsAny(line, "\r\n") {
			return "", "", ErrDocument
		}
		if prior, ok := existing[row.Key()]; ok {
			if !prior.at.Equal(row.Merged.UTC().Truncate(time.Second)) {
				return "", "", ErrDocument
			}
			continue
		}
		m := mark{row.Key(), row.Merged, line}
		existing[m.key] = m
		pending = append(pending, m)
	}
	if len(pending) == 0 {
		return name, old, nil
	}
	before := func(a, b mark) bool { return a.at.After(b.at) || a.at.Equal(b.at) && a.key < b.key }
	sort.Slice(pending, func(i, j int) bool { return before(pending[i], pending[j]) })
	var b strings.Builder
	if old == "" {
		b.WriteString("# Change Log\n\n")
	}
	for i, line := range strings.SplitAfter(old, "\n") {
		if current, found := positions[i+1]; found {
			for len(pending) > 0 && before(pending[0], current) {
				b.WriteString(pending[0].line + "\n")
				pending = pending[1:]
			}
		}
		b.WriteString(line)
	}
	if old != "" && !strings.HasSuffix(old, "\n") && len(pending) > 0 {
		b.WriteByte('\n')
	}
	for _, m := range pending {
		b.WriteString(m.line + "\n")
	}
	if _, err := changes(p, name, b.String()); err != nil {
		return "", "", err
	}
	return name, b.String(), nil
}
