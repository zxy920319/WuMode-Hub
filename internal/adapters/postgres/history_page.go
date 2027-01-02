package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"sort"
)

var ErrHistoryPage = errors.New("invalid history page")

// A missing selector must never trigger the full audit export.
func (q *Queries) HistoryProject(ctx context.Context, w, p uuid.UUID) (json.RawMessage, error) {
	var raw json.RawMessage
	err := q.db.QueryRow(ctx, `SELECT json_build_object('project',json_build_object('id',id,'key',project_key,'name',name,'description',description,'version',row_version,'archived',archived,'default_type',default_ticket_type)) FROM projects WHERE workspace_id=$1 AND id=$2`, w, p).Scan(&raw)
	return raw, err
}

const readOneDocument = `SELECT json_build_object('project',$2::uuid,
 'documents',coalesce(json_agg(d),'[]'),
 'revisions',coalesce(json_agg(r) FILTER (WHERE r.revision IS NOT NULL),'[]'))
 FROM documents d LEFT JOIN document_revisions r
 ON (r.workspace_id,r.project_id,r.document_id,r.revision) =
 (d.workspace_id,d.project_id,d.id,coalesce(nullif($4::bigint,0),d.published))
 WHERE d.workspace_id=$1 AND d.project_id=$2 AND d.id=$3`

// HistoryPage limits the indexed scan before encoding, independently of BoardView.
func (q *Queries) HistoryPage(ctx context.Context, w uuid.UUID, in remote.Request) (json.RawMessage, error) {
	var raw json.RawMessage
	if in.HistoryPage == "candidates" && in.Object == uuid.Nil && in.BeforeRevision == 0 && in.ExactRevision == 0 && in.AfterSession == nil {
		return q.HistoryCandidates(ctx, w, in.Project)
	}
	if in.HistoryPage == "sessions" {
		if in.Object != uuid.Nil || in.BeforeRevision != 0 || in.ExactRevision != 0 {
			return nil, ErrHistoryPage
		}
		var after uuid.UUID
		if in.AfterSession != nil {
			after = *in.AfterSession
		}
		err := q.db.QueryRow(ctx, `WITH items AS (SELECT id,ended_at FROM collaboration_sessions
 WHERE workspace_id=$1 AND project_id=$2 AND id >= $3 AND ($4 OR id > $3)
 ORDER BY id LIMIT 101), page AS (SELECT * FROM items ORDER BY id LIMIT 100)
 SELECT json_build_object('sessions',coalesce(json_agg(page ORDER BY id),'[]'),
 'next_after_session',CASE WHEN (SELECT count(*) FROM items)>100 THEN (SELECT id FROM page ORDER BY id DESC LIMIT 1) END) FROM page`, w, in.Project, after, in.AfterSession == nil).Scan(&raw)
		return raw, err
	}
	if in.Object == uuid.Nil || in.AfterSession != nil || in.BeforeRevision < 0 || in.ExactRevision < 0 || in.ExactRevision != 0 && in.BeforeRevision != 0 {
		return nil, ErrHistoryPage
	}
	if in.HistoryPage == "document" && in.BeforeRevision == 0 {
		err := q.db.QueryRow(ctx, readOneDocument, w, in.Project, in.Object, in.ExactRevision).Scan(&raw)
		return raw, err
	}
	columns, limit := "revision,title,body_sha256,published_at", 50
	switch in.HistoryPage {
	case "index":
	case "revisions":
		columns, limit = "*", 2
	default:
		return nil, ErrHistoryPage
	}
	// Published revisions are immutable. Later publications cannot move the cursor.
	predicate := ""
	args := []any{w, in.Project, in.Object, limit}
	if in.ExactRevision > 0 {
		predicate = " AND revision=$5"
		args = append(args, in.ExactRevision)
	} else if in.BeforeRevision > 0 {
		predicate = " AND revision<$5"
		args = append(args, in.BeforeRevision)
	}
	err := q.db.QueryRow(ctx, `WITH items AS (SELECT `+columns+` FROM document_revisions
 WHERE workspace_id=$1 AND project_id=$2 AND document_id=$3`+predicate+`
 ORDER BY revision DESC LIMIT ($4::int+1)), page AS (SELECT * FROM items ORDER BY revision DESC LIMIT $4)
 SELECT json_build_object('revisions',coalesce(json_agg(page ORDER BY revision DESC),'[]'),
 'next_before_revision',CASE WHEN (SELECT count(*) FROM items)>$4 THEN min(revision) END) FROM page`, args...).Scan(&raw)
	return raw, err
}

// Only explicit audit requests may serialize all records. The cursor pins
// the result, not a grant. Recheck access and reject a changed snapshot.
func (q *Queries) HistoryExport(ctx context.Context, w, sid uuid.UUID, in remote.Request) (json.RawMessage, error) {
	if len(in.Task) == 0 {
		return q.ProjectHistory(ctx, w, in.Project, sid, uuid.Nil)
	}
	var page struct {
		Limit  int
		Cursor string
	}
	d := json.NewDecoder(bytes.NewReader(in.Task))
	d.DisallowUnknownFields()
	if len(in.Task) > 1024 || d.Decode(&page) != nil || page.Limit < 1 || page.Limit > 100 {
		return nil, ErrHistoryPage
	}
	var c struct {
		Hash   [32]byte
		Offset int
	}
	if page.Cursor != "" {
		tok, err := base64.RawURLEncoding.DecodeString(page.Cursor)
		if err != nil || json.Unmarshal(tok, &c) != nil || c.Offset <= 0 {
			return nil, ErrHistoryPage
		}
	}
	full, err := q.ProjectHistory(ctx, w, in.Project, sid, uuid.Nil)
	if err != nil {
		return nil, err
	}
	scope, _ := json.Marshal([]any{w, in.Project, sid, page.Limit, full})
	hash := sha256.Sum256(scope)
	if page.Cursor != "" && c.Hash != hash {
		return nil, ErrHistoryPage
	}
	c.Hash = hash
	var values map[string]json.RawMessage
	if err = json.Unmarshal(full, &values); err != nil {
		return nil, err
	}
	keys := []string{}
	for k, v := range values {
		if len(v) > 0 && v[0] == '[' {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	total, taken := 0, 0
	for _, k := range keys {
		var rows []json.RawMessage
		if err = json.Unmarshal(values[k], &rows); err != nil {
			return nil, err
		}
		start := min(len(rows), max(0, c.Offset-total))
		count := min(len(rows)-start, page.Limit-taken)
		values[k], err = json.Marshal(rows[start : start+count])
		if err != nil {
			return nil, err
		}
		total += len(rows)
		taken += count
	}
	if c.Offset > 0 && c.Offset >= total {
		return nil, ErrHistoryPage
	}
	c.Offset += taken
	next := ""
	if c.Offset < total {
		b, _ := json.Marshal(c)
		next = base64.RawURLEncoding.EncodeToString(b)
	}
	values["next_cursor"], _ = json.Marshal(next)
	return json.Marshal(values)
}
