package main

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"regexp"
	"strings"
)

type correctionRef struct {
	ID       uuid.UUID
	Revision int64
}
type correctionNote struct {
	Key, Scope, Kind, Context, Evidence, Counterexample, Expected string
	Once                                                          bool
}
type decisionRef struct {
	ID      uuid.UUID
	Version int64
	Kind    string
}
type correctionSource struct {
	correctionRef
	Decisions []decisionRef
}
type correctionGroup struct {
	Sources    []correctionSource `json:"sources"`
	Suggestion string             `json:"suggestion"`
	Route      string             `json:"route"`
}

var correctionKey = regexp.MustCompile("^[a-z][a-z0-9._-]{0,62}$")
var correctionRoutes = map[string]string{"fact": "lesson", "tradeoff": "principle", "procedure": "skill", "deterministic": "test"}

func parseCorrection(body string) (correctionNote, bool) {
	var n correctionNote
	raw, ok := strings.CutPrefix(body, "wumode-correction/v1\n")
	if !ok || len(raw) > 8192 || !uniqueBusinessJSON([]byte(raw)) || !strictBusiness([]byte(raw), &n) ||
		!correctionKey.MatchString(n.Key) || !correctionKey.MatchString(n.Scope) || correctionRoutes[n.Kind] == "" {
		return n, false
	}
	for _, s := range []string{n.Context, n.Evidence, n.Counterexample, n.Expected} {
		if strings.TrimSpace(s) == "" {
			return n, false
		}
	}
	return n, true
}

// Read only explicitly selected reports. Private record text, grouping keys
// and report bodies are never returned by this projection.
func reviewCorrections(ctx context.Context, tx pgx.Tx, w, p uuid.UUID, refs []correctionRef) (any, error) {
	if len(refs) == 0 || len(refs) > 8 {
		return nil, db.ErrInvalidCommand
	}
	seen := map[uuid.UUID]bool{}
	for _, r := range refs {
		if r.ID == uuid.Nil || r.Revision < 1 || seen[r.ID] {
			return nil, db.ErrInvalidCommand
		}
		seen[r.ID] = true
	}
	input, err := json.Marshal(refs)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `WITH wanted AS (
 SELECT (x->>'ID')::uuid id,(x->>'Revision')::bigint rev,ord FROM jsonb_array_elements($3::jsonb) WITH ORDINALITY AS a(x,ord)
 )
 SELECT r.id,r.revision,r.report->>'body',
 NOT EXISTS(SELECT FROM retrospectives z WHERE z.workspace_id=$1 AND z.project_id=$2 AND z.id=r.id AND z.revision>r.revision),
 coalesce((SELECT json_agg(last) FROM (
   SELECT DISTINCT ON (d.id) d.id,d.version,d.kind FROM project_records c
   JOIN project_records d USING(workspace_id,project_id,id)
   WHERE c.workspace_id=$1 AND c.project_id=$2 AND c.recipient IS NULL AND d.recipient IS NULL
   AND c.kind='candidate' AND c.source=r.id::text||'@'||r.revision::text
   ORDER BY d.id,d.version DESC LIMIT 17
 ) last),'[]')
 FROM wanted a JOIN retrospectives r ON r.workspace_id=$1 AND r.project_id=$2 AND r.id=a.id AND r.revision=a.rev
 ORDER BY a.ord`, w, p, input)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	groups := []correctionGroup{}
	index := map[[3]string]int{}
	count := 0
	for rows.Next() {
		var src correctionSource
		var body string
		var current bool
		if err = rows.Scan(&src.ID, &src.Revision, &body, &current, &src.Decisions); err != nil {
			return nil, err
		}
		count++
		if !current {
			return nil, pgx.ErrNoRows
		}
		if len(src.Decisions) > 16 {
			return nil, db.ErrInvalidCommand
		}
		n, ok := parseCorrection(body)
		if !ok || n.Once {
			reason := "unstructured"
			if ok {
				reason = "one_case_only"
			}
			groups = append(groups, correctionGroup{[]correctionSource{src}, reason, "none"})
			continue
		}
		k := [3]string{n.Scope, n.Kind, n.Key}
		i, exists := index[k]
		if !exists {
			i = len(groups)
			index[k] = i
			groups = append(groups, correctionGroup{Suggestion: "observe", Route: correctionRoutes[n.Kind]})
		}
		g := &groups[i]
		g.Sources = append(g.Sources, src)
		if len(g.Sources) > 1 && g.Suggestion == "observe" {
			g.Suggestion = "review_merge"
		}
		for _, d := range src.Decisions {
			if d.Kind == "regressed" || d.Kind == "unchanged" {
				g.Suggestion = "review_revision_or_retirement"
			} else if g.Suggestion != "review_revision_or_retirement" {
				g.Suggestion = "review_existing"
			}
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if count != len(refs) {
		return nil, businessHTTPError(404)
	}
	return map[string]any{"project_id": p, "groups": groups, "version": 1}, nil
}
