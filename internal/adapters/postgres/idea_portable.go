package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"strings"
)

const portableStart = "# Witchup Idea v1\n\n```json\n"
const portableEnd = "\n```\n"

type ideaArchive struct {
	ID         uuid.UUID    `json:"idea_id"`
	Versions   []IdeaView   `json:"versions"`
	References []archiveRef `json:"references"`
	Artifacts  []Artifact   `json:"artifacts,omitempty"`
}
type archiveRef struct {
	Kind    string    `json:"kind"`
	Target  uuid.UUID `json:"target"`
	Version int64     `json:"content_version"`
	Until   *int64    `json:"until,omitempty"`
}

func (a ideaArchive) markdown() (string, error) {
	b, e := json.MarshalIndent(a, "", "  ")
	return portableStart + string(b) + portableEnd, e
}
func parseArchive(doc string) (ideaArchive, error) {
	var a ideaArchive
	s, ok := strings.CutPrefix(doc, portableStart)
	s, end := strings.CutSuffix(s, portableEnd)
	if !ok || !end || json.Unmarshal([]byte(s), &a) != nil || a.ID == uuid.Nil || len(a.Versions) == 0 {
		return a, ErrInvalidCommand
	}
	for i, v := range a.Versions {
		if v.ID != a.ID || v.Version != int64(i+1) {
			return a, ErrInvalidCommand
		}
	}
	for _, r := range a.References {
		if r.Target == uuid.Nil || r.Version < 1 || r.Version > int64(len(a.Versions)) {
			return a, ErrInvalidCommand
		}
	}
	return a, nil
}

// Only stable references leave the project. Excerpt bodies, addresses and
// session identifiers are intentionally absent.
func (q *Queries) portableIdea(ctx context.Context, w, p uuid.UUID, v IdeaView) (json.RawMessage, int64, error) {
	a := ideaArchive{ID: v.ID}
	var err error
	a.Versions, err = QueryRows(ctx, q.db, pgx.RowTo[IdeaView], "SELECT snapshot FROM idea_events WHERE workspace_id=$1 AND idea_id=$2 AND version<=$3 ORDER BY version", w, v.ID, v.Version)
	if err != nil {
		return nil, 0, err
	}
	a.References, err = QueryRows(ctx, q.db, pgx.RowToStructByPos[archiveRef], `SELECT kind,target,since_version,CASE WHEN until_version<=$4 THEN until_version END FROM idea_links WHERE workspace_id=$1 AND project_id=$2 AND src=$3 AND since_version<=$4
 UNION ALL SELECT 'trace',id,idea_version,NULL FROM idea_provenance WHERE workspace_id=$1 AND project_id=$2 AND idea_id=$3 AND idea_version<=$4 AND removed_at IS NULL ORDER BY 3,1,2`, w, p, v.ID, v.Version)
	if err != nil {
		return nil, 0, err
	}
	// Preserve the v1 archive's JSON null for an absent list.
	if len(a.Versions) == 0 {
		a.Versions = nil
	}
	if len(a.References) == 0 {
		a.References = nil
	}
	filter, _ := json.Marshal(map[string]any{"idea_id": v.ID, "history": true})
	for offset := 0; ; offset += 25 {
		data, e := q.Artifacts(ctx, w, remote.Request{Project: p, Task: filter, Offset: offset})
		if e != nil {
			return nil, 0, e
		}
		var items []Artifact
		if e = json.Unmarshal(data, &items); e != nil {
			return nil, 0, e
		}
		for _, item := range items {
			if item.Content <= v.Version {
				a.Artifacts = append(a.Artifacts, item)
			}
		}
		if len(items) < 25 {
			break
		}
	}
	doc, err := a.markdown()
	if err != nil {
		return nil, 0, err
	}
	data, err := json.Marshal(map[string]string{"markdown": doc})
	return data, v.Version, err
}
