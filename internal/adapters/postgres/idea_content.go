package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Content is bound to the caller's authorized workspace and command transaction.
type IdeaContent interface {
	Current(context.Context, uuid.UUID) (IdeaView, error)
	Revision(context.Context, uuid.UUID, int64) (IdeaView, error)
	History(context.Context, uuid.UUID, int64, int64) (json.RawMessage, error)
	Save(context.Context, Command, remote.Request) (Reply, []Message, error)
}

type pgContent struct {
	q         *Queries
	workspace uuid.UUID
}

func (q *Queries) Content(w uuid.UUID) IdeaContent { return pgContent{q, w} }
func (p pgContent) Current(ctx context.Context, id uuid.UUID) (IdeaView, error) {
	return p.q.ReadIdea(ctx, p.workspace, id)
}
func (p pgContent) Revision(ctx context.Context, id uuid.UUID, version int64) (IdeaView, error) {
	var v IdeaView
	err := p.q.db.QueryRow(ctx, "SELECT snapshot FROM idea_events WHERE workspace_id=$1 AND idea_id=$2 AND version=$3", p.workspace, id, version).Scan(&v)
	return v, err
}
func (p pgContent) Save(ctx context.Context, c Command, in remote.Request) (Reply, []Message, error) {
	if p.workspace != c.WorkspaceID {
		return Reply{}, nil, ErrInvalidCommand
	}
	return p.q.WriteIdea(ctx, c, in)
}
func (p pgContent) History(ctx context.Context, id uuid.UUID, version, before int64) (json.RawMessage, error) {
	var data json.RawMessage
	err := p.q.db.QueryRow(ctx, `SELECT coalesce(jsonb_agg(e ORDER BY version DESC),'[]') FROM (
 SELECT id,version,kind,actor_id,session_id,recorded_at,
 coalesce(snapshot->'last_note'->'occurred',to_jsonb(recorded_at)) occurred,
 coalesce(snapshot->'last_note'->>'attribution',actor_id::text) attribution,
 snapshot->'last_note' note FROM idea_events
 WHERE workspace_id=$1 AND idea_id=$2 AND version<=$3 AND ($4::bigint=0 OR version<$4)
 ORDER BY version DESC LIMIT 25) e`, p.workspace, id, version, before).Scan(&data)
	return data, err
}

type backgroundItem struct {
	ID        uuid.UUID           `json:"id"`
	Title     string              `json:"title"`
	Version   int64               `json:"content_version"`
	Linked    int64               `json:"linked_version"`
	Status    string              `json:"status"`
	Sections  map[string][]string `json:"sections"`
	Truncated bool                `json:"truncated"`
}
type IdeaBackground struct {
	Items []backgroundItem `json:"items"`
	Next  *int             `json:"next_offset,omitempty"`
}

func (q *Queries) TicketIdeas(ctx context.Context, w, p, t uuid.UUID, offset int) (*IdeaBackground, error) {
	if offset < 0 {
		return nil, ErrInvalidCommand
	}
	refs, err := QueryRows(ctx, q.db, func(row pgx.CollectableRow) (backgroundItem, error) {
		var ref backgroundItem
		err := row.Scan(&ref.ID, &ref.Linked)
		return ref, err
	}, `SELECT id,max(ver) FROM (
 SELECT idea_id id,idea_version ver FROM idea_provenance a WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3 AND removed_at IS NULL
 AND NOT EXISTS(SELECT FROM idea_provenance b WHERE b.workspace_id=$1 AND b.project_id=$2 AND b.replaces=a.id)
 UNION ALL SELECT src,since_version FROM idea_links WHERE workspace_id=$1 AND project_id=$2 AND target=$3 AND kind='ticket' AND until_version IS NULL
 ) x GROUP BY id ORDER BY id LIMIT 5 OFFSET $4`, w, p, t, offset)
	if err != nil || len(refs) == 0 {
		return nil, err
	}
	out := &IdeaBackground{}
	size := 0
	for _, ref := range refs {
		if len(out.Items) == 4 {
			next := offset + 4
			out.Next = &next
			break
		}
		v, e := q.Content(w).Current(ctx, ref.ID)
		if e != nil {
			return nil, e
		}
		ref.Version = v.Version
		ref.Status = string(v.Status)
		cut := func(s string, n int) string {
			r := []rune(s)
			if len(r) > n {
				ref.Truncated = true
				return string(r[:n]) + "…"
			}
			return s
		}
		ref.Title = cut(v.Title, 80)
		ref.Sections = map[string][]string{}
		if ref.Status != "Archived" {
			brief := v.Context.Brief()
			ref.Truncated = ref.Truncated || brief["truncated"].(bool)
			for _, key := range []string{"origin", "understanding", "decisions", "insights", "questions", "resume"} {
				lines := brief[key].([]string)
				if lines[0] == "未知" {
					continue
				}
				if len(lines) > 2 {
					ref.Truncated = true
				}
				for _, line := range lines[:min(2, len(lines))] {
					ref.Sections[key] = append(ref.Sections[key], cut(line, 120))
				}
			}
			if len(ref.Sections["origin"]) == 0 {
				ref.Sections["origin"] = []string{cut(v.Original, 120)}
			}
			if v.Summary != "" {
				ref.Sections["summary"] = []string{cut(v.Summary, 180)}
			}
		}
		b, _ := json.Marshal(ref)
		if size+len(b) > 8192 {
			if len(out.Items) > 0 {
				next := offset + len(out.Items)
				out.Next = &next
				break
			}
			ref.Sections = nil
			ref.Truncated = true
		}
		size += len(b)
		out.Items = append(out.Items, ref)
	}
	return out, nil
}
func (q *Queries) WithTicketIdeas(ctx context.Context, w, p, t uuid.UUID, offset int, formal json.RawMessage) (json.RawMessage, error) {
	bg, err := q.TicketIdeas(ctx, w, p, t, offset)
	if err != nil || bg == nil {
		return formal, err
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(formal, &obj) != nil || obj == nil {
		return nil, errors.New("invalid ticket context")
	}
	obj["idea_background"], _ = json.Marshal(bg)
	return json.Marshal(obj)
}
