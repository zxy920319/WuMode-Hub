package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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
	ticketID uuid.UUID    // Resolved within this project, never exposed in the change index.
	Project  uuid.UUID    `json:"project_id"`
	Items    []changeItem `json:"items"`
	Next     *int         `json:"next_offset,omitempty"`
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

func indexChange(c changeRow, tickets map[string]uuid.UUID, recorded ...string) (changeItem, bool) {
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
	out.AuthorSections = slices.Sorted(maps.Keys(c.Data.Sections))
	mentions := map[string]bool{}
	for _, key := range workKey.FindAllString(c.Data.Sections["Work"], -1) {
		if _, known := tickets[key]; known && !mentions[key] {
			mentions[key] = true
			out.Mentioned = append(out.Mentioned, key)
		}
	}
	type link struct {
		ticket    uuid.UUID
		criterion string
	}
	links := map[link]string{}
	pure := false
	for _, revision := range c.Facts {
		f := revision.Fact
		e := changeEvidence{ID: revision.ID, At: revision.At.UTC(), Kind: f.Kind, Previous: f.Previous}
		if shaPattern.MatchString(f.SHA) {
			e.SHA = f.SHA
		}
		switch f.Kind {
		case "link", "unlink":
			label := link{f.Ticket, f.Criterion}
			if id, known := tickets[f.Subject]; f.Kind == "link" && known && id == f.Ticket {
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
	out.Linked = append(slices.Collect(maps.Values(links)), recorded...)
	slices.Sort(out.Linked)
	out.Linked = slices.Compact(out.Linked)
	for _, note := range c.Notes {
		out.Corrections = append(out.Corrections, note.At.UTC())
	}
	out.Archive = "ready"
	if summary == "" {
		out.Archive = "review"
	}
	return out, true
}

func (s *ownerServer) changeLog(ctx context.Context, in remote.Request) (changePage, error) {
	var f changeFilter
	if len(in.Task) > 0 {
		dec := json.NewDecoder(bytes.NewReader(in.Task))
		dec.DisallowUnknownFields()
		if dec.Decode(&f) != nil || dec.Decode(new(any)) != io.EOF {
			return changePage{Project: in.Project, Items: []changeItem{}}, db.ErrInvalidCommand
		}
	}
	return s.filteredChanges(ctx, in.Project, in.Offset, f)
}

func (s *ownerServer) filteredChanges(ctx context.Context, project uuid.UUID, offset int, f changeFilter) (changePage, error) {
	page := changePage{Project: project, Items: []changeItem{}}
	if f.Limit == 0 {
		f.Limit = 25
	}
	if f.Limit < 1 || f.Limit > 100 || offset < 0 || offset > 1000000 || f.PR < 0 || len(f.Query) > 256 || len(f.Ticket) > 48 || f.To != "" && f.From > f.To {
		return page, db.ErrInvalidCommand
	}
	for _, date := range []string{f.From, f.To} {
		if _, e := time.Parse(time.DateOnly, date); date != "" && e != nil {
			return page, db.ErrInvalidCommand
		}
	}
	// Preserve confirmed project-to-PR mappings independently of mentions in prose.
	type source struct {
		repo, pr int64
		target   string
	}
	recorded := map[source][]string{}
	tickets := map[string]uuid.UUID{}
	rows, err := s.store.Pool.Query(ctx, `SELECT n.ticket_key,n.ticket_id,coalesce(l.github_id,0),coalesce(l.pr,0),coalesce(l.target,'')
 FROM ticket_numbers n LEFT JOIN (
 SELECT DISTINCT ticket_id,github_id,pr,target FROM pull_ticket_links
 WHERE workspace_id=$1 AND project_id=$2 AND ($3::bigint=0 OR pr=$3)
 ) l USING(ticket_id) WHERE n.workspace_id=$1 AND n.project_id=$2`, s.store.Workspace, project, f.PR)
	if err != nil {
		return page, err
	}
	var key string
	var id uuid.UUID
	var k source
	_, err = pgx.ForEachRow(rows, []any{&key, &id, &k.repo, &k.pr, &k.target}, func() error {
		tickets[key] = id
		if k.repo != 0 {
			recorded[k] = append(recorded[k], key)
		}
		return nil
	})
	var found bool
	page.ticketID, found = tickets[f.Ticket]
	if err != nil || f.Ticket != "" && !found {
		return page, err
	}
	// Page through the existing verified delivery snapshots in bounded batches.
	query := strings.ToLower(f.Query)
	skipped := 0
	for start := 0; ; start += 50 {
		list, err := s.changeBatch(ctx, project, 50, start, uuid.Nil, &f.PR)
		if err != nil {
			return page, err
		}
		for _, c := range list {
			item, ok := indexChange(c, tickets, recorded[source{c.Repo, c.Number, c.Data.Base}]...)
			if !ok {
				continue
			}
			date := item.Merge.Merged.Format(time.DateOnly)
			if date < f.From || f.To != "" && date > f.To ||
				f.Ticket != "" && !slices.Contains(item.Mentioned, f.Ticket) && !slices.Contains(item.Linked, f.Ticket) ||
				query != "" && !strings.Contains(strings.ToLower(item.Merge.Summary), query) {
				continue
			}
			if skipped < offset {
				skipped++
				continue
			}
			if len(page.Items) == f.Limit {
				next := offset + len(page.Items)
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
