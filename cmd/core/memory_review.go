package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// A saved revision is not consent to copy its report. Only the owner-supplied
// excerpt goes to project Memory. The source query never reads body or runs.
type reviewSource struct {
	ReviewID       string
	SourceRevision int64
}

func (m *workSession) reviewExcerpt(in memoryCommand) (any, error) {
	if !m.owner || !in.Confirm {
		return nil, deniedMemory
	}
	if in.ID == uuid.Nil || in.Revision < 1 || in.Scope != "" && in.Scope != "project" {
		return nil, badMemory
	}
	var revision int64
	var key string
	err := m.tx.QueryRow(m.ctx, `SELECT r.revision,coalesce(n.ticket_key,'')
 FROM retrospectives r LEFT JOIN ticket_numbers n ON n.workspace_id=r.workspace_id AND n.project_id=r.project_id
 AND n.ticket_id::text=r.report->>'ticket_id'
 WHERE r.workspace_id=$1 AND r.project_id=$2 AND r.id=$3 AND r.report->>'source' IN ('owner-board','agent')
 ORDER BY r.revision DESC LIMIT 1`, m.ws, m.scope, in.ID).Scan(&revision, &key)
	if err != nil {
		return nil, err
	}
	if revision != in.Revision {
		return nil, conflictMemory
	}
	source := reviewSource{in.ID.String(), revision}
	id := uuid.NewSHA1(m.scope, []byte("retrospective/"+source.ReviewID))
	var rev, previous int64
	var operation, commit, prior string
	err = m.tx.QueryRow(m.ctx, `SELECT w.revision,w.commit_sha,coalesce(a.result->>'Operation',''),
 coalesce((a.result->>'SourceRevision')::bigint,0),coalesce(a.result->>'ExcerptDigest','')
 FROM memory_writes w JOIN memory_actions a ON (a.workspace_id,a.scope_id,a.request_id,a.actor)=(w.workspace_id,w.project_id,w.request_id,w.actor)
 WHERE w.workspace_id=$1 AND w.project_id=$2 AND w.lesson=$3 ORDER BY w.revision DESC LIMIT 1`, m.ws, m.scope, id).Scan(&rev, &commit, &operation, &previous, &prior)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if rev > 0 && previous == 0 {
		return nil, conflictMemory
	}
	remove := in.Action == "withdraw_review"
	if remove && rev == 0 {
		return nil, pgx.ErrNoRows
	}
	fingerprint := digest([]string{in.Title, in.Body, in.Context, in.Evidence})
	if remove && operation == "withdraw_review" || !remove && previous == revision {
		if !remove && (operation != "publish_review" || prior != fingerprint) {
			return nil, conflictMemory
		}
		return map[string]any{"ID": id, "Revision": rev, "Commit": commit, "Status": "duplicate", "ReviewID": source.ReviewID, "SourceRevision": previous, "Operation": operation}, nil
	}
	action := in.Action
	ref := fmt.Sprintf("review:%s@%d", source.ReviewID, revision)
	if key != "" {
		ref = key + " · " + ref
	}
	entry := memoryCommand{Version: in.Version, Project: m.scope, Evidence: ref, Scope: "project"}
	entry.ID, entry.RequestID, entry.Revision = id, in.RequestID, rev
	if remove {
		entry.Action = "delete"
	} else {
		if strings.TrimSpace(in.Context) == "" || strings.TrimSpace(in.Evidence) == "" || strings.ContainsAny(in.Evidence, "\r\n") || strings.TrimSpace(in.Body) == "" {
			return nil, badMemory
		}
		entry.Action, entry.Category = "save", "lesson"
		entry.Title, entry.Context = in.Title, in.Context
		entry.Body = fmt.Sprintf("%s\n\n适用条件 · %s\n\n证据引用 · %s\n\n来源 · %s\n\n复盘结论不代表建议已实施或效果已验证。", in.Body, in.Context, in.Evidence, ref)
	}
	m.review = &source
	m.restoreReview = operation == "withdraw_review"
	result, err := m.lessons(entry)
	if err != nil {
		return nil, err
	}
	receipt, ok := result.(map[string]any)
	if !ok || receipt["Commit"] == nil {
		return nil, conflictMemory
	}
	receipt["Operation"], receipt["ReviewID"], receipt["SourceRevision"], receipt["ExcerptDigest"] = action, source.ReviewID, revision, fingerprint
	return receipt, nil
}
