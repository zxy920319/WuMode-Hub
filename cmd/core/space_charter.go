package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

type charterSource struct {
	Project, Doc uuid.UUID
	Revision     int64
	Space        string
}

// Serialize a space change against both concurrent editors and index activation.
func (s *ownerServer) adoptSpace(ctx context.Context, tx pgx.Tx, owner uuid.UUID, c panelCommand, src charterSource) error {
	m := s.memorySource
	if m == nil || src.Project != c.Project {
		return db.ErrInvalidCommand
	}
	ws := s.store.Workspace
	var source uuid.UUID
	err := tx.QueryRow(ctx, `SELECT a.source_id FROM memory_source_state a JOIN memory_sources r
 ON (r.workspace_id,r.id)=(a.workspace_id,a.source_id)
 WHERE a.workspace_id=$1 AND r.repository_id=$2 AND r.branch=$3 FOR UPDATE OF a`, ws, m.RepositoryID, m.Branch).Scan(&source)
	if err != nil {
		return err
	}
	var valid bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM charter_members m JOIN documents d USING(workspace_id,project_id)
 WHERE m.workspace_id=$1 AND m.source_id=$2 AND m.space_id=$3 AND m.project_id=$4
 AND d.id=$5 AND d.kind='spec' AND NOT d.archived AND d.published=$6)`, ws, source, src.Space, c.Project, src.Doc, src.Revision).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return db.ErrInvalidCommand
	}
	var same bool
	err = tx.QueryRow(ctx, `SELECT source_id=$3 AND space_id=$4 AND source_project=$5 AND document_id=$6 AND revision=$7 AND reason=$8 AND actor_id=$9
 FROM space_charters WHERE workspace_id=$1 AND request_id=$2`, ws, c.ID, source, src.Space, c.Project, src.Doc, src.Revision, c.Note, owner).Scan(&same)
	if err == nil {
		if same {
			return nil
		}
		return db.ErrInvalidCommand
	}
	if err != pgx.ErrNoRows {
		return err
	}
	var version int64
	err = tx.QueryRow(ctx, `SELECT version,source_project=$4 AND document_id=$5 FROM space_charters WHERE workspace_id=$1 AND source_id=$2 AND space_id=$3 ORDER BY version DESC LIMIT 1`, ws, source, src.Space, c.Project, src.Doc).Scan(&version, &same)
	if err != nil && err != pgx.ErrNoRows {
		return err
	}
	if same {
		return nil
	}
	if version != c.Version {
		return pgx.ErrNoRows
	}
	_, err = tx.Exec(ctx, `INSERT INTO space_charters(workspace_id,source_id,space_id,version,request_id,actor_id,source_project,document_id,revision,reason)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, ws, source, src.Space, version+1, c.ID, owner, c.Project, src.Doc, src.Revision, c.Note)
	return err
}

func (s *ownerServer) charterOptions(ctx context.Context, id uuid.UUID) (json.RawMessage, error) {
	m := s.memorySource
	if m == nil {
		return json.RawMessage("[]"), nil
	}
	var raw json.RawMessage
	err := s.store.Pool.QueryRow(ctx, `SELECT coalesce(json_agg(json_build_object('id',m.space_id,'version',
 (SELECT coalesce(max(version),0) FROM space_charters b WHERE (b.workspace_id,b.source_id,b.space_id)=(m.workspace_id,m.source_id,m.space_id))) ORDER BY m.space_id),'[]')
 FROM charter_members m WHERE m.workspace_id=$1 AND m.project_id=$2 AND m.repository_id=$3 AND m.branch=$4`, s.store.Workspace, id, m.RepositoryID, m.Branch).Scan(&raw)
	return raw, err
}

// Compare with immutable start references without changing execution gates.
// A removed member must never receive the former document or its identifiers.
func (s *ownerServer) spacePrinciples(ctx context.Context, id uuid.UUID, run *uuid.UUID) (json.RawMessage, bool, error) {
	m := s.memorySource
	if m == nil {
		return json.RawMessage("[]"), false, nil
	}
	var raw json.RawMessage
	var changed bool
	err := s.store.Pool.QueryRow(ctx, `WITH live AS (
 SELECT * FROM effective_space_charters WHERE workspace_id=$1 AND project_id=$2 AND repository_id=$3 AND branch=$4
 ), initial AS (
 SELECT e.* FROM execution_charters e JOIN memory_sources r ON (r.workspace_id,r.id)=(e.workspace_id,e.source_id)
 WHERE e.workspace_id=$1 AND e.project_id=$2 AND r.repository_id=$3 AND r.branch=$4 AND e.execution_id=$5
 )
 SELECT coalesce((SELECT json_agg(v ORDER BY v.space_id) FROM (
 SELECT 'space:'||l.space_id AS slot,l.space_id,l.version,l.source_project,l.document_id,l.revision,l.reason,
 d.title,d.body,d.body_sha256,d.change_note,i.revision AS start_revision,
 CASE WHEN $5::uuid IS NULL THEN NULL WHEN i.revision IS NULL THEN 'new'
 WHEN (l.version,l.revision) IS DISTINCT FROM (i.version,i.revision) THEN 'changed' ELSE 'same' END AS comparison
 FROM live l LEFT JOIN initial i ON (l.source_id,l.space_id,l.source_project,l.document_id)=(i.source_id,i.space_id,i.source_project,i.document_id)
 JOIN document_revisions d
 ON (d.workspace_id,d.project_id,d.document_id,d.revision)=(l.workspace_id,l.source_project,l.document_id,l.revision))v),'[]'),
 $5::uuid IS NOT NULL AND EXISTS(SELECT 1 FROM live l FULL JOIN initial i USING(source_id,space_id)
 WHERE (l.version,l.revision) IS DISTINCT FROM (i.version,i.revision))`, s.store.Workspace, id, m.RepositoryID, m.Branch, run).Scan(&raw, &changed)
	return raw, changed, err
}

func (s *ownerServer) withSpaceReview(ctx context.Context, id uuid.UUID, run *uuid.UUID, canonical string) (json.RawMessage, error) {
	principles, changed, err := s.spacePrinciples(ctx, id, run)
	if err != nil {
		return nil, err
	}
	if !changed && string(principles) == "[]" {
		return json.RawMessage(canonical), nil
	}
	var result map[string]json.RawMessage
	if err = json.Unmarshal([]byte(canonical), &result); err != nil {
		return nil, err
	}
	result["space_principles"] = principles
	if hints := charterHints(result["ticket"], principles); len(hints) > 0 {
		result["charter_hints"], _ = json.Marshal(hints)
	}
	result["charter_changed_since_start"], _ = json.Marshal(changed)
	if changed {
		// Flag for review only. Natural-language changes cannot automatically
		// invalidate existing evidence. Never reveal a removed membership.
		var ticket struct {
			Definition struct{ Acceptance []struct{ ID string } }
		}
		if err := json.Unmarshal(result["ticket"], &ticket); err != nil {
			return nil, err
		}
		var ids []string
		for _, criterion := range ticket.Definition.Acceptance {
			if criterion.ID != "" {
				ids = append(ids, criterion.ID)
			}
		}
		result["charter_review_candidates"], _ = json.Marshal(ids)
	}
	result["charter_review"], _ = json.Marshal("Compare applicable clauses with this task. Cite conflicts and suggest corrections. Record the impact of changes. Continue unaffected work and preserve explicit human acceptance.")
	return json.Marshal(result)
}

// Only flag explicit opposing phrases. The agent reviews the actual clause,
// including exceptions. These suggestions never decide acceptance.
func charterHints(ticket, principles json.RawMessage) []string {
	var docs []struct {
		Body, Title string
		Revision    int
	}
	var task struct {
		Title      string
		Definition struct {
			Description string
			Acceptance  []struct{ Text string }
		}
	}
	if json.Unmarshal(ticket, &task) != nil || json.Unmarshal(principles, &docs) != nil {
		return nil
	}
	text := task.Title + " " + task.Definition.Description
	for _, ac := range task.Definition.Acceptance {
		text += " " + ac.Text
	}
	var hints []string
	for _, rule := range []struct{ task, principle, advice string }{
		{"必须建票", "无需建票", "核对是否允许直接交付，按需建票并保留交付证据。"},
		{"必须建票", "无票", "核对是否允许直接交付，按需建票并保留交付证据。"},
		{"全部重新验收", "无实质影响", "先记录差异，只复核受影响部分，保留明确人工验收。"},
		{"跳过人工验收", "人工验收", "保留已约定的人工验收步骤。"},
	} {
		if !strings.Contains(text, rule.task) {
			continue
		}
		for _, d := range docs {
			if strings.Contains(d.Body, rule.principle) {
				hints = append(hints, fmt.Sprintf("「%s」可能与《%s》v%d 中的「%s」冲突。%s", rule.task, d.Title, d.Revision, rule.principle, rule.advice))
				break
			}
		}
	}
	return hints
}
