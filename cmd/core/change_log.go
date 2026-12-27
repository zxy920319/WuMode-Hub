package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/githubapp"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

type changeFilter struct {
	From, To, Ticket, Query string
	PR                      int64
	Limit                   int
}
type changePage struct {
	Project uuid.UUID    `json:"project_id"`
	Items   []changeItem `json:"items"`
	Next    *int         `json:"next_offset,omitempty"`
}
type changeItem struct {
	ID             uuid.UUID             `json:"id"`
	Key            string                `json:"key"`
	Merge          knowledge.ChangeIndex `json:"merge"`
	AuthorSections []string              `json:"author_sections"`
	Mentioned      []string              `json:"mentioned"`
	Linked         []string              `json:"linked"`
	Evidence       []changeEvidence      `json:"evidence"`
	Corrections    []time.Time           `json:"corrections"`
	Archive        string                `json:"archive"`
}
type changeEvidence struct {
	ID       uuid.UUID `json:"id"`
	At       time.Time `json:"at"`
	Kind     string    `json:"kind"`
	Coverage string    `json:"coverage,omitempty"`
	SHA      string    `json:"sha,omitempty"`
	Previous uuid.UUID `json:"previous,omitzero"`
}

var workKey = regexp.MustCompile(`\b[A-Z][A-Z0-9]{1,15}-[0-9]+\b`)

func indexChange(c changeRow, tickets map[string]string) (changeItem, bool) {
	var out changeItem
	pr, err := githubapp.ParsePR(c.URL, c.Repo)
	if err != nil || pr.Number != c.Number || c.Status != "merged" || c.Merged == nil || c.Merged.IsZero() || !shaPattern.MatchString(c.SHA) || c.Data.Base == "" {
		return out, false
	}
	out.ID = c.ID
	summary := knowledge.ChangeSummary(c.Data.Title)
	if strings.TrimSpace(c.Data.Title) == "" {
		first, _, _ := strings.Cut(c.Data.Sections["Outcome"], "\n")
		summary = knowledge.ChangeSummary(first)
	}
	out.Merge = knowledge.ChangeIndex{RepositoryID: c.Repo, Repository: pr.Remote.FullName, Number: c.Number, URL: pr.URL(), Target: c.Data.Base, Merged: c.Merged.UTC(), SHA: c.SHA, Summary: summary}
	out.Key = out.Merge.Key()
	for k := range c.Data.Sections {
		out.AuthorSections = append(out.AuthorSections, k)
	}
	sort.Strings(out.AuthorSections)
	mentions := map[string]bool{}
	for _, key := range workKey.FindAllString(c.Data.Sections["Work"], -1) {
		if tickets[key] != "" && !mentions[key] {
			mentions[key] = true
			out.Mentioned = append(out.Mentioned, key)
		}
	}
	links := map[string]string{}
	pure := false
	for _, revision := range c.Facts {
		f := revision.Fact
		e := changeEvidence{ID: revision.ID, At: revision.At.UTC(), Kind: f.Kind, Previous: f.Previous}
		if shaPattern.MatchString(f.SHA) {
			e.SHA = f.SHA
		}
		switch f.Kind {
		case "link", "unlink":
			label := f.Ticket.String() + "/" + f.Criterion
			if f.Kind == "link" && tickets[f.Subject] == f.Ticket.String() {
				links[label] = f.Subject
			} else {
				delete(links, label)
			}
		case "archive_only", "include_change":
			// Only a recorded owner fact for this exact merge can classify it.
			if f.SHA == c.SHA && revision.Actor != uuid.Nil {
				pure = f.Kind == "archive_only"
			}
		case "check", "review", "deployment", "runtime", "release":
			e.Coverage = f.Coverage
		}
		out.Evidence = append(out.Evidence, e)
	}
	if pure {
		return changeItem{}, false
	}
	for _, v := range links {
		if !containsTicket(out.Linked, v) {
			out.Linked = append(out.Linked, v)
		}
	}
	sort.Strings(out.Linked)
	for _, note := range c.Notes {
		out.Corrections = append(out.Corrections, note.At.UTC())
	}
	out.Archive = "ready"
	if summary == "" {
		out.Archive = "review"
	}
	return out, true
}
func containsTicket(list []string, key string) bool {
	for _, v := range list {
		if key == v {
			return true
		}
	}
	return false
}

func (s *ownerServer) changeLog(ctx context.Context, in remote.Request) (changePage, error) {
	page := changePage{Project: in.Project, Items: []changeItem{}}
	var f changeFilter
	if len(in.Task) > 0 {
		dec := json.NewDecoder(bytes.NewReader(in.Task))
		dec.DisallowUnknownFields()
		if dec.Decode(&f) != nil || dec.Decode(new(any)) != io.EOF {
			return page, db.ErrInvalidCommand
		}
	}
	if f.Limit == 0 {
		f.Limit = 25
	}
	if f.Limit < 1 || f.Limit > 100 || in.Offset < 0 || in.Offset > 1000000 || f.PR < 0 || len(f.Query) > 256 || len(f.Ticket) > 48 || f.To != "" && f.From > f.To {
		return page, db.ErrInvalidCommand
	}
	for _, date := range []string{f.From, f.To} {
		if _, e := time.Parse(time.DateOnly, date); date != "" && e != nil {
			return page, db.ErrInvalidCommand
		}
	}
	ws := s.store.Workspace
	tickets := map[string]string{}
	rows, err := s.store.Pool.Query(ctx, "SELECT ticket_key,ticket_id::text FROM ticket_numbers WHERE workspace_id=$1 AND project_id=$2", ws, in.Project)
	if err != nil {
		return page, err
	}
	for rows.Next() {
		var key, id string
		if err = rows.Scan(&key, &id); err != nil {
			rows.Close()
			return page, err
		}
		tickets[key] = id
	}
	if err = rows.Err(); err != nil {
		return page, err
	}
	if f.Ticket != "" && tickets[f.Ticket] == "" {
		return page, nil
	}
	// Preserve confirmed project-to-PR mappings independently of mentions in prose.
	type source struct {
		repo, pr int64
		target   string
	}
	recorded := map[source][]string{}
	mappings, err := s.store.Pool.Query(ctx, `SELECT DISTINCT l.github_id,l.pr,l.target,n.ticket_key
 FROM pull_ticket_links l JOIN ticket_numbers n USING(workspace_id,project_id,ticket_id)
 WHERE l.workspace_id=$1 AND l.project_id=$2`, ws, in.Project)
	if err != nil {
		return page, err
	}
	for mappings.Next() {
		var k source
		var key string
		if err = mappings.Scan(&k.repo, &k.pr, &k.target, &key); err != nil {
			mappings.Close()
			return page, err
		}
		recorded[k] = append(recorded[k], key)
	}
	if err = mappings.Err(); err != nil {
		return page, err
	}
	// Page through the existing verified delivery snapshots in bounded batches.
	skipped := 0
	for offset := 0; ; offset += 50 {
		list, err := s.changeRows(ctx, in.Project, 50, offset, true)
		if err != nil {
			return page, err
		}
		for _, c := range list {
			if f.PR != 0 && f.PR != c.Number {
				continue
			}
			item, ok := indexChange(c, tickets)
			if !ok {
				continue
			}
			for _, key := range recorded[source{c.Repo, c.Number, c.Data.Base}] {
				if !containsTicket(item.Linked, key) {
					item.Linked = append(item.Linked, key)
				}
			}
			sort.Strings(item.Linked)
			date := item.Merge.Merged.Format(time.DateOnly)
			if date < f.From || f.To != "" && date > f.To || f.Ticket != "" && !containsTicket(item.Mentioned, f.Ticket) && !containsTicket(item.Linked, f.Ticket) || !strings.Contains(strings.ToLower(item.Merge.Summary), strings.ToLower(f.Query)) {
				continue
			}
			if skipped < in.Offset {
				skipped++
				continue
			}
			if len(page.Items) == f.Limit {
				next := in.Offset + len(page.Items)
				page.Next = &next
				return page, nil
			}
			page.Items = append(page.Items, item)
		}
		if len(list) < 50 {
			break
		}
	}
	return page, nil
}
