package main

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"strings"
)

type overview struct {
	WishGoals              json.RawMessage `json:"wish_goals"`
	Rules                  json.RawMessage `json:"rule_basis,omitempty"`
	Guidance               guidance
	ID                     uuid.UUID
	Name, Goal, ProjectKey string
	InstructionRevision    string `json:"instruction_revision,omitempty"`
	TicketKeys             json.RawMessage
	Principles             json.RawMessage
	Repository             json.RawMessage
	Recent                 []changeRow
}

func (s *ownerServer) overview(ctx context.Context, id uuid.UUID) (overview, error) {
	var o overview
	err := s.store.Pool.QueryRow(ctx, `SELECT p.id,p.name,p.description,p.project_key,
 coalesce((SELECT json_object_agg(n.ticket_id,n.ticket_key) FROM ticket_numbers n JOIN ticket_work t
 ON (t.workspace_id,t.project_id,t.id)=(n.workspace_id,n.project_id,n.ticket_id)
 WHERE n.workspace_id=p.workspace_id AND n.project_id=p.id),'{}'),
 coalesce((SELECT json_agg(v ORDER BY v.slot) FROM (
 SELECT DISTINCT ON(c.slot) c.slot,c.version,c.source_project,c.document_id,c.revision,c.reason,d.title,d.body,d.body_sha256
 FROM project_charters c JOIN document_revisions d ON (d.workspace_id,d.project_id,d.document_id,d.revision)=(c.workspace_id,c.source_project,c.document_id,c.revision)
 WHERE c.workspace_id=p.workspace_id AND c.project_id=p.id ORDER BY c.slot,c.version DESC)v),'[]'),
 coalesce((SELECT json_build_object('name',b.full_name,'id',b.github_id,'branch',b.canonical_branch,'revision',b.revision,'cursor',s.cursor_at,'success',s.success_at,
 'deferred',(SELECT count(*) FROM delivery_inbox i WHERE i.workspace_id=b.workspace_id AND i.github_id=b.github_id AND i.completed_at IS NULL AND i.next_attempt_at>statement_timestamp()),
 'retry',(SELECT count(*) FROM delivery_inbox i WHERE i.workspace_id=b.workspace_id AND i.github_id=b.github_id AND i.completed_at IS NULL))
 FROM active_repository_bindings b LEFT JOIN delivery_sync s USING(workspace_id,project_id,revision) WHERE b.workspace_id=p.workspace_id AND b.project_id=p.id ORDER BY b.revision DESC LIMIT 1),(SELECT json_build_object('canonical_url',canonical_url,'branch',integration_branch) FROM effective_repositories WHERE workspace_id=p.workspace_id AND project_id=p.id))
 FROM projects p WHERE p.workspace_id=$1 AND p.id=$2 AND NOT p.archived`, s.store.Workspace, id).Scan(&o.ID, &o.Name, &o.Goal, &o.ProjectKey, &o.TicketKeys, &o.Principles, &o.Repository)
	if err != nil {
		return o, err
	}
	if err = s.store.Pool.QueryRow(ctx, `SELECT COALESCE((
 SELECT d.published::text FROM documents d
 WHERE d.workspace_id=$1 AND d.project_id=$2 AND d.kind='instruction'
   AND d.published IS NOT NULL AND NOT d.archived
 ORDER BY d.published DESC LIMIT 1), '')`, s.store.Workspace, id).Scan(&o.InstructionRevision); err != nil {
		return o, err
	}
	shared, _, err := s.spacePrinciples(ctx, id, nil)
	if err != nil {
		return o, err
	}
	if string(shared) != "[]" {
		var existing, spaces []json.RawMessage
		if err = json.Unmarshal(o.Principles, &existing); err != nil {
			return o, err
		}
		if err = json.Unmarshal(shared, &spaces); err != nil {
			return o, err
		}
		o.Principles, err = json.Marshal(append(spaces, existing...))
		if err != nil {
			return o, err
		}
	}
	o.Rules, err = db.New(s.store.Pool).RuleBasis(ctx, s.store.Workspace, id, s.charterSourceID(), json.RawMessage{}, false)
	if err != nil {
		return o, err
	}
	if err = s.store.Pool.QueryRow(ctx, sharedWishGoals, s.store.Workspace, id).Scan(&o.WishGoals); err != nil {
		return o, err
	}
	o.Guidance = suggestChecks(o.Name + " " + o.Goal)
	o.Recent, err = s.changes(ctx, id, 5)
	return o, err
}

func (s *ownerServer) adopt(ctx context.Context, owner uuid.UUID, c panelCommand) error {
	var src charterSource
	if json.Unmarshal([]byte(c.Body), &src) != nil || c.ID == uuid.Nil || src.Revision < 1 || strings.TrimSpace(c.Note) == "" {
		return db.ErrInvalidCommand
	}
	slot := "inherited"
	if src.Project == c.Project {
		slot = "local"
	}
	ws := s.store.Workspace
	return pgx.BeginFunc(ctx, s.store.Pool, func(tx pgx.Tx) error {
		var id uuid.UUID
		if err := tx.QueryRow(ctx, "SELECT id FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived FOR UPDATE", ws, c.Project).Scan(&id); err != nil {
			return err
		}
		if src.Space != "" {
			return s.adoptSpace(ctx, tx, owner, c, src)
		}
		var same bool
		err := tx.QueryRow(ctx, "SELECT source_project=$4 AND document_id=$5 AND revision=$6 AND reason=$7 FROM project_charters WHERE workspace_id=$1 AND project_id=$2 AND request_id=$3", ws, c.Project, c.ID, src.Project, src.Doc, src.Revision, c.Note).Scan(&same)
		if err == nil {
			if same {
				return nil
			}
			return pgx.ErrNoRows
		}
		if err != pgx.ErrNoRows {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO project_charters(workspace_id,project_id,request_id,actor_id,slot,source_project,document_id,revision,reason,version)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10::bigint+1 FROM documents d JOIN projects p ON (p.workspace_id,p.id)=(d.workspace_id,d.project_id)
 WHERE d.workspace_id=$1 AND d.project_id=$6 AND d.id=$7 AND d.published=$8 AND d.kind='spec' AND NOT d.archived AND NOT p.archived
 AND $10=coalesce((SELECT max(version) FROM project_charters WHERE workspace_id=$1 AND project_id=$2 AND slot=$5),0) RETURNING request_id`, ws, c.Project, c.ID, owner, slot, src.Project, src.Doc, src.Revision, c.Note, c.Version).Scan(&id)
	})
}
