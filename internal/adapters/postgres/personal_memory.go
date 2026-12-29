package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type PersonalMemory struct {
	ID                    uuid.UUID
	Revision              int64
	Category, Title, Body string
	Disabled              bool
	Context, Origin       string
	SavedAt               time.Time
}

var ErrPersonalConflict = errors.New("personal memory version or request conflict")

// The two unique keys arbitrate concurrent writers. A revision can only be
// appended after its predecessor, so a stale base always hits an existing key.
func (s Owners) SavePersonal(ctx context.Context, key uuid.UUID, m PersonalMemory) (PersonalMemory, error) {
	return New(s.Pool).WritePersonal(ctx, s.Workspace, key, m)
}

func (q *Queries) WritePersonal(ctx context.Context, workspace, key uuid.UUID, m PersonalMemory) (PersonalMemory, error) {
	var at time.Time
	err := q.db.QueryRow(ctx, `INSERT INTO personal_memory_versions
		(workspace_id,id,revision,request_id,category,title,body,disabled,context_hint,origin)
		SELECT $1,$2,$3::bigint+1,$4,$5,$6,$7,$8,$9,$10
		WHERE $3::bigint=0 OR EXISTS (SELECT FROM personal_memory_versions
			WHERE workspace_id=$1 AND id=$2 AND revision=$3)
		ON CONFLICT DO NOTHING RETURNING saved_at`,
		workspace, m.ID, m.Revision, key, m.Category, m.Title, m.Body, m.Disabled, m.Context, m.Origin).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		// A separate statement observes the winner even if it committed while
		// this request waited on the unique index. Match the entire operation.
		err = q.db.QueryRow(ctx, `SELECT saved_at FROM personal_memory_versions
			WHERE workspace_id=$1 AND id=$2 AND revision=$3::bigint+1 AND request_id=$4
			AND category=$5 AND title=$6 AND body=$7 AND disabled=$8 AND context_hint=$9 AND origin=$10`,
			workspace, m.ID, m.Revision, key, m.Category, m.Title, m.Body, m.Disabled, m.Context, m.Origin).Scan(&at)
		if errors.Is(err, pgx.ErrNoRows) {
			return PersonalMemory{}, ErrPersonalConflict
		}
	}
	if err != nil {
		return PersonalMemory{}, err
	}
	m.Revision++
	m.SavedAt = at
	return m, nil
}

// Filter only after selecting the current revision. Searching for an old
// phrase must never bring back a corrected or disabled entry.
func (s Owners) PersonalMemories(ctx context.Context, id uuid.UUID, query string, disabled bool, offset int) ([]PersonalMemory, error) {
	return New(s.Pool).ReadPersonal(ctx, s.Workspace, id, query, disabled, offset)
}

func (q *Queries) ReadPersonal(ctx context.Context, workspace, id uuid.UUID, query string, disabled bool, offset int) ([]PersonalMemory, error) {
	if id != uuid.Nil {
		return QueryRows(ctx, q.db, pgx.RowToStructByPos[PersonalMemory], `SELECT id,revision,category,title,body,disabled,context_hint,origin,saved_at
			FROM personal_memory_versions WHERE workspace_id=$1 AND id=$2
			ORDER BY revision DESC LIMIT 26 OFFSET $3`, workspace, id, offset)
	}
	return QueryRows(ctx, q.db, pgx.RowToStructByPos[PersonalMemory], `SELECT * FROM (
			SELECT DISTINCT ON (id) id,revision,category,title,body,disabled,context_hint,origin,saved_at
			FROM personal_memory_versions WHERE workspace_id=$1 ORDER BY id,revision DESC
		) current_entries WHERE disabled=$2
		AND (strpos(lower(title),lower($3))>0 OR strpos(lower(body),lower($3))>0)
		ORDER BY saved_at DESC,id LIMIT 26 OFFSET $4`, workspace, disabled, query, offset)
}
