package postgres

import (
	"context"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/core/board"
	"github.com/zxy920319/WuMode-Hub/internal/core/evidence"
	"time"
)

// These evidence adapters are separate from the remote completion gate (CompleteRemote).
// CompletionReader composes the existing criterion and integration
// checks with a complete ledger read in the authenticated workspace.
type CompletionReader struct {
	board.CompletionEvidence
	Queries   *Queries
	Workspace uuid.UUID
	Context   context.Context
}

func (r CompletionReader) Entries(s evidence.Subject) ([]evidence.Entry, error) {
	p, err := uuid.Parse(s.ProjectID)
	if err != nil {
		return nil, evidence.ErrInvalid
	}
	t, err := uuid.Parse(s.TicketID)
	if err != nil {
		return nil, evidence.ErrInvalid
	}
	return r.Queries.Evidence(r.Context, r.Workspace, p, t)
}

// Confirm records the authenticated Owner decision over a frozen submission.
// The digest covers acceptance results, artifacts and tests as well as SHA.
func (s Owners) Confirm(ctx context.Context, token, id string, subject evidence.Subject, submission board.Submission, revision uint64, decision evidence.Outcome) error {
	if subject.ExecutionID == "" || subject.Commit == "" || subject.SnapshotID != submission.SnapshotID || subject.RepositoryID != submission.Result.RepositoryID || subject.Commit != submission.Result.ResultCommit || revision == 0 || decision != evidence.Pass && decision != evidence.Fail {
		return evidence.ErrInvalid
	}
	return s.recordDecision(ctx, token, id, evidence.Observation{Subject: subject, Dimension: evidence.Acceptance, PolicyRevision: revision, Digest: board.SubmissionDigest(submission), Outcome: decision})
}
func (s Owners) recordDecision(ctx context.Context, token, id string, o evidence.Observation) error {
	actor, err := s.Resolve(ctx, token)
	if err != nil {
		return err
	}
	p, err := uuid.Parse(o.Subject.ProjectID)
	if err != nil {
		return evidence.ErrInvalid
	}
	o.ObservedAt = time.Now().UTC()
	return (evidenceStore{s.Pool, s.Workspace, p}).append(ctx, evidence.Report{ID: id, Source: evidence.OwnerConfirmation, ActorID: actor.ActorID, Observation: o}, "")
}
