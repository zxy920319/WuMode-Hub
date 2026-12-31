package postgres

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zxy920319/WuMode-Hub/internal/core/evidence"
)

type fixtureVerifier struct{ v evidence.Verification }

func (f fixtureVerifier) Verify(context.Context, evidence.Subject, evidence.Dimension) (evidence.Verification, error) {
	return f.v, nil
}
func testLedger(t *testing.T, ctx context.Context, pool *pgxpool.Pool, w, p, ticket, snapshot uuid.UUID, digest string) {
	q := New(pool)
	b, err := q.CurrentBinding(ctx, w, p)
	check(t, err)
	s := evidence.Subject{ProjectID: p.String(), TicketID: ticket.String(), SnapshotID: snapshot.String(), SnapshotSHA256: digest, RepositoryID: b.ID, ConfigurationRevision: b.Revision, Ref: "refs/heads/main", Commit: strings.Repeat("a", 40)}
	o := evidence.Observation{Subject: s, Dimension: evidence.Checks, Outcome: evidence.Pass, Digest: digest, ObservedAt: time.Now()}
	v := fixtureVerifier{evidence.Verification{Provider: "github", ExternalID: "run/1", Observation: o}}
	l := q.Ledger(w, p, v)
	r := evidence.Report{ID: "test", ActorID: "agent", Observation: o}
	for _, kind := range []evidence.ReportSource{evidence.ProviderVerified, evidence.OwnerConfirmation, evidence.LegacyRecord, evidence.RuntimeObservation} {
		r.Source = kind
		if l.Report(ctx, "agent", s, r) != evidence.ErrInvalid {
			t.Fatal(kind)
		}
	}
	r.Source = evidence.LocalTest
	if l.Report(ctx, "other", s, r) != evidence.ErrInvalid {
		t.Fatal("impersonation")
	}
	bad := s
	bad.Commit = "abc"
	r.Observation.Subject = bad
	if l.Report(ctx, "agent", bad, r) != evidence.ErrInvalid {
		t.Fatal("partial SHA")
	}
	if l.Verify(ctx, "ci", bad, evidence.Checks) != evidence.ErrInvalid {
		t.Fatal("wrong commit")
	}
	r.Observation = o
	for range 2 {
		check(t, l.Report(ctx, "agent", s, r))
		check(t, l.Verify(ctx, "ci", s, evidence.Checks))
	}
	r.Observation.Outcome = evidence.Fail
	if l.Report(ctx, "agent", s, r) != evidence.ErrReplay {
		t.Fatal("changed replay")
	}
	rows, err := q.Evidence(ctx, w, p, ticket)
	check(t, err)
	if len(rows) != 2 || rows[0].Source != evidence.LocalTest || rows[1].ExternalID != "run/1" || rows[1].Source != evidence.ProviderVerified || rows[0].RecordedAt.IsZero() {
		t.Fatal(rows)
	}
	_, err = pool.Exec(ctx, "DELETE FROM evidence_ledger")
	expectState(t, err, "23514")
	_, err = pool.Exec(ctx, "UPDATE evidence_ledger SET outcome='fail'")
	expectState(t, err, "23514")
	_, err = pool.Exec(ctx, "INSERT INTO legacy_imports VALUES ($1,now(),$2,'{}')", w, digest)
	check(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO workspace_evidence SELECT $1,'results',0,'old',raw::json,encode(sha256(convert_to(raw,'UTF8')),'hex') FROM (VALUES ('{"source":"provider_verified"}')) AS v(raw)`, w)
	check(t, err)
	old, err := q.LegacyEvidence(ctx, w, "results", 0)
	check(t, err)
	if old.Source() != evidence.LegacyRecord || old.Outcome() != evidence.Unknown || old.SourceID != "old" || len(old.Digest) != 64 {
		t.Fatal(old)
	}
}
