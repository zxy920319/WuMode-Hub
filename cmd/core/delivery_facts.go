package main

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type changeFact struct {
	Kind, Subject, Criterion, Coverage, Summary, Evidence, SHA, Environment string
	Version                                                                 int64
	Ticket, Reverts, Previous                                               uuid.UUID
}
type factRevision struct {
	ID, Actor uuid.UUID
	At        time.Time
	Fact      changeFact
}

var shaPattern = regexp.MustCompile("^[0-9a-f]{40}$")

func (f changeFact) valid() bool {
	if strings.TrimSpace(f.Summary) == "" || len(f.Summary) > 10000 {
		return false
	}
	if f.Kind == "unlink" {
		return f.Ticket != uuid.Nil && f.Previous != uuid.Nil
	}
	u, e := url.Parse(f.Evidence)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" {
		return false
	}
	switch f.Kind {
	case "link":
		return f.Ticket != uuid.Nil && (f.Coverage == "full" || f.Coverage == "partial" || f.Coverage == "none")
	case "archive_only", "include_change":
		return shaPattern.MatchString(f.SHA)
	case "rollback":
		return f.Reverts != uuid.Nil
	case "check", "review", "release", "deployment", "runtime":
		return shaPattern.MatchString(f.SHA) && (f.Coverage == "pass" || f.Coverage == "fail" || f.Coverage == "unknown") &&
			((f.Kind != "deployment" && f.Kind != "runtime") || strings.TrimSpace(f.Environment) != "")
	}
	return false
}
func (s *ownerServer) recordFact(ctx context.Context, owner uuid.UUID, c panelCommand) error {
	return s.recordFactIn(ctx, s.store.Pool, owner, c)
}
func (s *ownerServer) recordFactIn(ctx context.Context, pool businessStore, owner uuid.UUID, c panelCommand) error {
	var f changeFact
	id, err := uuid.Parse(c.Body)
	if err != nil || c.ID == uuid.Nil || len(c.Note) > 20000 || json.Unmarshal([]byte(c.Note), &f) != nil || !f.valid() {
		return db.ErrInvalidCommand
	}
	ws := s.store.Workspace
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var merged string
		if err := tx.QueryRow(ctx, `SELECT d.sha FROM projects p JOIN project_deliveries d ON (p.workspace_id,p.id)=(d.workspace_id,d.project_id)
 WHERE p.workspace_id=$1 AND p.id=$2 AND NOT p.archived AND d.id=$3 AND d.status='merged' FOR UPDATE OF p,d`, ws, c.Project, id).Scan(&merged); err != nil {
			return err
		}
		var same bool
		err := tx.QueryRow(ctx, "SELECT id=$4 AND source='fact' AND body->>'Input'=$5 FROM delivery_history WHERE workspace_id=$1 AND project_id=$2 AND request_id=$3", ws, c.Project, c.ID, id, c.Note).Scan(&same)
		if err == nil {
			if same {
				return nil
			}
			return pgx.ErrNoRows
		}
		if err != pgx.ErrNoRows {
			return err
		}
		if f.Kind == "archive_only" || f.Kind == "include_change" {
			if f.SHA != merged {
				return db.ErrInvalidCommand
			}
			var allowed bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM actors WHERE workspace_id=$1 AND id=$2 AND role='owner' AND NOT disabled)", ws, owner).Scan(&allowed); err != nil {
				return err
			}
			if !allowed {
				return db.ErrInvalidCommand
			}
		}
		if f.Kind == "rollback" {
			if f.Reverts == id {
				return db.ErrInvalidCommand
			}
			if err = tx.QueryRow(ctx, "SELECT id FROM project_deliveries WHERE workspace_id=$1 AND project_id=$2 AND id=$3 AND status='merged'", ws, c.Project, f.Reverts).Scan(&f.Reverts); err != nil {
				return err
			}
		}
		if f.Kind == "link" || f.Kind == "unlink" {
			var prev uuid.UUID
			var kind string
			err = tx.QueryRow(ctx, `SELECT request_id,body->'Fact'->>'Kind' FROM delivery_history WHERE workspace_id=$1 AND project_id=$2 AND id=$3 AND source='fact' AND body->'Fact'->>'Ticket'=$4 AND body->'Fact'->>'Criterion'=$5 AND body->'Fact'->>'Kind' IN ('link','unlink') ORDER BY recorded_at DESC,request_id DESC LIMIT 1`, ws, c.Project, id, f.Ticket.String(), f.Criterion).Scan(&prev, &kind)
			if err != nil && err != pgx.ErrNoRows {
				return err
			}
			if prev != f.Previous || f.Kind == "unlink" && kind != "link" {
				return pgx.ErrNoRows
			}
			if f.Kind == "link" {
				var criteria []struct {
					ID string `json:"id"`
				}
				err = tx.QueryRow(ctx, db.BoardView+`SELECT (SELECT ticket_key FROM ticket_numbers WHERE workspace_id=w.workspace_id AND project_id=w.project_id AND ticket_id=w.id),coalesce((coalesce(ed.ticket,lr.record)->>'task_version')::bigint,1),coalesce(coalesce(ed.ticket,lr.record)->'definition'->'acceptance','[]')
 FROM ticket_work w LEFT JOIN edits ed ON ed.ticket_id=w.id
 LEFT JOIN legacy_records lr ON lr.workspace_id=w.workspace_id AND lr.collection='tickets' AND lr.source_id=w.id::text AND lr.record->>'project_id'=w.project_id::text
 LEFT JOIN owner_captures c ON (c.workspace_id,c.project_id,c.id)=(w.workspace_id,w.project_id,w.id)
 WHERE w.workspace_id=$1 AND w.project_id=$2 AND w.id=$3`, ws, c.Project, f.Ticket).Scan(&f.Subject, &f.Version, &criteria)
				if err != nil {
					return err
				}
				found := f.Criterion == ""
				for _, ac := range criteria {
					if ac.ID == f.Criterion {
						found = true
					}
				}
				if !found {
					return db.ErrInvalidCommand
				}
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO delivery_history(workspace_id,project_id,id,request_id,actor,source,body) VALUES($1,$2,$3,$4,$5,'fact',$6)`, ws, c.Project, id, c.ID, owner, map[string]any{"Fact": f, "Input": c.Note})
		return err
	})
}
