package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/core/evidence"
)

type evidenceStore struct {
	db   DBTX
	w, p uuid.UUID
}

func (q *Queries) Ledger(w, p uuid.UUID, v evidence.ProviderVerifier) evidence.Ledger {
	return evidence.New(evidenceStore{q.db, w, p}, v)
}
func (s evidenceStore) AppendReport(ctx context.Context, r evidence.Report) error {
	if r.Source != evidence.AgentReport && r.Source != evidence.LocalTest {
		return evidence.ErrInvalid
	}
	return s.append(ctx, r, "")
}
func (s evidenceStore) AppendVerification(ctx context.Context, id string, v evidence.Verification) error {
	return s.append(ctx, evidence.Report{ID: id, Source: evidence.ProviderVerified, ActorID: v.Provider, Observation: v.Observation}, v.ExternalID)
}
func (s evidenceStore) append(ctx context.Context, r evidence.Report, external string) error {
	o := r.Observation
	b := o.Subject
	if b.ProjectID != s.p.String() || o.Validate() != nil || r.ID == "" || r.ActorID == "" || r.ID == o.SupersedesID {
		return evidence.ErrInvalid
	}
	r.Observation.ObservedAt = o.ObservedAt.UTC()
	payload, err := json.Marshal(r)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `INSERT INTO evidence_ledger
 (workspace_id,project_id,ticket_id,snapshot_id,evidence_id,dimension,source_kind,source_identity,external_id,observed_at,digest,outcome,payload)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13
 FROM context_snapshots c WHERE c.workspace_id=$1 AND c.project_id=$2 AND c.ticket_id=$3 AND c.id=$4 AND c.digest=$14
 AND ($15::text='' OR EXISTS(SELECT FROM executions x WHERE x.workspace_id=$1 AND x.project_id=$2 AND x.ticket_id=$3 AND x.snapshot_id=$4 AND x.id::text=$15))
 AND ($16::text='' OR EXISTS(SELECT FROM repository_bindings b WHERE b.workspace_id=$1 AND b.project_id=$2 AND b.binding_id::text=$16 AND b.revision=$17))
 AND ($18::text='' OR EXISTS(SELECT FROM evidence_ledger e WHERE e.workspace_id=$1 AND e.project_id=$2 AND e.ticket_id=$3 AND e.dimension=$6 AND e.evidence_id=$18))
 ON CONFLICT DO NOTHING`, s.w, s.p, b.TicketID, b.SnapshotID, r.ID, o.Dimension, r.Source, r.ActorID, external, o.ObservedAt, o.Digest, o.Outcome, payload, b.SnapshotSHA256, b.ExecutionID, b.RepositoryID, b.ConfigurationRevision, o.SupersedesID)
	if err != nil || tag.RowsAffected() == 1 {
		return err
	}
	var same bool
	err = s.db.QueryRow(ctx, `SELECT payload=$4::jsonb AND external_id=$5 FROM evidence_ledger WHERE workspace_id=$1 AND project_id=$2 AND evidence_id=$3`, s.w, s.p, r.ID, payload, external).Scan(&same)
	if errors.Is(err, pgx.ErrNoRows) {
		return evidence.ErrInvalid
	}
	if err != nil {
		return err
	}
	if !same {
		return evidence.ErrReplay
	}
	return nil
}
func (q *Queries) Evidence(ctx context.Context, w, p, t uuid.UUID) ([]evidence.Entry, error) {
	rows, err := q.db.Query(ctx, `SELECT payload,external_id,recorded_at FROM evidence_ledger WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3 ORDER BY recorded_at,evidence_id`, w, p, t)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (evidence.Entry, error) {
		var r evidence.Report
		var external string
		var at time.Time
		err := row.Scan(&r, &external, &at)
		return evidence.Entry{Report: r, ExternalID: external, RecordedAt: at}, err
	})
}

// LegacyEvidence resolves an import reference without interpreting its
// raw JSON, which may contain unsupported or untrusted verification claims.
func (q *Queries) LegacyEvidence(ctx context.Context, w uuid.UUID, collection string, ordinal int) (evidence.Legacy, error) {
	var l evidence.Legacy
	err := q.db.QueryRow(ctx, `SELECT collection,ordinal,coalesce(source_id,''),sha256 FROM workspace_evidence WHERE workspace_id=$1 AND collection=$2 AND ordinal=$3`, w, collection, ordinal).Scan(&l.Collection, &l.Ordinal, &l.SourceID, &l.Digest)
	return l, err
}
