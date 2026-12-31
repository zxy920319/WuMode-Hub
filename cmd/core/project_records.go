package main

import (
	"context"
	"encoding/base64"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"strings"
)

const recordList = `SELECT json_build_object(
 'items',(SELECT coalesce(json_agg(r ORDER BY created_at DESC),'[]') FROM project_records r WHERE workspace_id=$1 AND project_id=$2 AND recipient IS NULL),
 'tasks',(SELECT coalesce(json_agg(json_build_object('id',t.id,'title',coalesce(e.ticket->>'title',l.record->>'title',c.title,t.id::text),'state',t.state)),'[]')
 FROM ticket_work t LEFT JOIN edits e ON e.ticket_id=t.id LEFT JOIN owner_captures c USING(workspace_id,project_id,id)
 LEFT JOIN workspace_evidence l ON l.workspace_id=$1 AND l.collection='tickets' AND l.source_id=t.id::text
 WHERE t.workspace_id=$1 AND t.project_id=$2))`

func writeRecord(ctx context.Context, tx pgx.Tx, w, actor uuid.UUID, c panelCommand) error {
	p := c.Project
	if c.ID == uuid.Nil || strings.TrimSpace(c.Title) == "" || strings.TrimSpace(c.Note) == "" || len(c.Note) > 2048 {
		return db.ErrInvalidCommand
	}
	var lock uuid.UUID
	if err := tx.QueryRow(ctx, "SELECT id FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived FOR UPDATE", w, p).Scan(&lock); err != nil {
		return err
	}
	var prior, title, source string
	var version int64
	err := tx.QueryRow(ctx, "SELECT kind,title,source,version FROM project_records WHERE workspace_id=$1 AND project_id=$2 AND id=$3 ORDER BY version DESC LIMIT 1", w, p, c.ID).Scan(&prior, &title, &source, &version)
	if err != nil && err != pgx.ErrNoRows {
		return err
	}
	if version != c.Version {
		return pgx.ErrNoRows
	}
	switch c.Kind {
	case "attachment", "reference", "tool":
		if version != 0 && prior != c.Kind {
			return db.ErrInvalidCommand
		}
		if c.Kind == "attachment" {
			data, e := base64.StdEncoding.DecodeString(c.Body)
			if e != nil || len(data) == 0 {
				return db.ErrInvalidCommand
			}
		}
		if c.Kind == "tool" && c.Body != "ready" && c.Body != "missing" {
			return db.ErrInvalidCommand
		}
	case "candidate":
		if version != 0 || strings.TrimSpace(c.Body) == "" {
			return db.ErrInvalidCommand
		}
		if err = tx.QueryRow(ctx, "SELECT id FROM retrospectives WHERE workspace_id=$1 AND project_id=$2 AND id::text||'@'||revision::text=$3", w, p, c.Note).Scan(&lock); err != nil {
			return err
		}
		if scope := strings.TrimSpace(c.AppliesTo); scope != "" {
			c.Body = "Scope: " + scope + "\n" + c.Body
		}
	case "approved", "rejected", "deferred":
		if (prior != "candidate" && prior != "deferred") || (prior == "deferred" && c.Kind == "deferred") || c.Note != source || title != c.Title || strings.TrimSpace(c.Body) == "" {
			return db.ErrInvalidCommand
		}
		// References are descriptive. Only local ticket targets are resolved,
		// and approving a recommendation never edits the referenced original.
		if c.Kind == "approved" && (c.TargetKind != "" || c.TargetRef != "") {
			ref := strings.TrimSpace(c.TargetRef)
			if ref == "" || strings.ContainsAny(ref, "\r\n") {
				return db.ErrInvalidCommand
			}
			switch c.TargetKind {
			case "Ticket":
				if err = tx.QueryRow(ctx, "SELECT id FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id::text=$3", w, p, ref).Scan(&lock); err != nil {
					return err
				}
			case "Charter", "Instructions", "Skill", "Spec", "Memory", "Project":
			default:
				return db.ErrInvalidCommand
			}
			c.Body = c.TargetKind + ": " + ref + "\n" + c.Body
		}
	case "action":
		if prior != "approved" || title != c.Title {
			return db.ErrInvalidCommand
		}
		if err = tx.QueryRow(ctx, "SELECT id FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id::text=$3", w, p, c.Note).Scan(&lock); err != nil {
			return err
		}
	case "implemented":
		// The source is the actual change revision, the body describes the expected improvement.
		if prior != "action" || title != c.Title || strings.TrimSpace(c.Body) == "" {
			return db.ErrInvalidCommand
		}
	case "effective", "unchanged", "regressed", "unknown":
		switch prior {
		case "implemented", "effective", "unchanged", "regressed", "unknown":
		default:
			return db.ErrInvalidCommand
		}
		if title != c.Title || strings.TrimSpace(c.Body) == "" {
			return db.ErrInvalidCommand
		}
		// Require a separate case. An action completing is not proof of its effect.
		if err = tx.QueryRow(ctx, `SELECT id FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id::text=$3
   AND NOT EXISTS(SELECT FROM project_records WHERE workspace_id=$1 AND project_id=$2 AND id=$4 AND kind='action' AND source=$3)`, w, p, c.Note, c.ID).Scan(&lock); err != nil {
			return err
		}
	default:
		return db.ErrInvalidCommand
	}
	_, err = tx.Exec(ctx, "INSERT INTO project_records(workspace_id,project_id,id,version,kind,actor_id,title,body,source) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)", w, p, c.ID, version+1, c.Kind, actor, c.Title, c.Body, c.Note)
	return err
}
