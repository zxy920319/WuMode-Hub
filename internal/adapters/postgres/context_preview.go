package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	cp "github.com/zxy920319/WuMode-Hub/internal/core/contextpack"
)

// PreviewFacts runs in the owner's read-only transaction. An unclaimed ticket
// may have no stored snapshot. Do not materialize one or treat evidence against
// an old snapshot as current. A preview digest is never a lifecycle UUID.
func (q *Queries) PreviewFacts(ctx context.Context, t RemoteContextParams) (json.RawMessage, cp.Facts, error) {
	r, err := q.resolveContext(ctx, t, false)
	if errors.Is(err, pgx.ErrNoRows) && r.CanonicalJson == "" {
		// A quick capture can predate the first board edit and formal definition.
		err = q.db.QueryRow(ctx, `SELECT w.state,w.row_version,
    json_build_object('ticket',json_build_object('id',w.id,'title',c.title))::text
    FROM ticket_work w JOIN owner_captures c USING(workspace_id,project_id,id)
    WHERE w.workspace_id=$1 AND w.project_id=$2 AND w.id=$3`, t.WorkspaceID, t.ProjectID, t.ID).Scan(&r.State, &r.RowVersion, &r.CanonicalJson)
	} else if errors.Is(err, pgx.ErrNoRows) {
		err = nil // resolved definition, digest has not been materialized yet
	}
	if err != nil {
		return nil, cp.Facts{}, err
	}
	f, err := q.factsForRow(ctx, t, r, uuid.Nil)
	if err != nil {
		return nil, cp.Facts{}, err
	}
	if r.SnapshotID == uuid.Nil {
		f.SnapshotID = "preview:" + digestFact(r.CanonicalJson)
		f.Revision = digestFact(f.SnapshotID + f.Revision)
	}
	return json.RawMessage(r.CanonicalJson), f, nil
}
