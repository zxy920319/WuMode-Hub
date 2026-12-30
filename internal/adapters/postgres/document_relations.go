package postgres

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// An inherited link names only the adoption slot version in this project.
// It confers no right to read the other project or alter the adoption.
type DocumentRelation struct {
	Action         string    `json:"action"`
	Document       uuid.UUID `json:"document"`
	Revision       int64     `json:"revision"`
	Target         uuid.UUID `json:"target"`
	TargetRevision int64     `json:"target_revision,omitempty"`
	Inherited      int64     `json:"inherited,omitempty"`
	Clause         string    `json:"clause,omitempty"`
	Undo           int64     `json:"undo,omitempty"`
	Reason         string    `json:"reason"`
	Version        int64     `json:"version"`
	Actor          uuid.UUID `json:"actor"`
	At             time.Time `json:"at"`
}

type DocumentRelations struct {
	Version int64              `json:"version"`
	History []DocumentRelation `json:"history"`
	Active  []DocumentRelation `json:"active"`
}

func (q *Queries) DocumentRelations(ctx context.Context, w, p, doc uuid.UUID) (DocumentRelations, error) {
	var view DocumentRelations
	rows, err := q.db.Query(ctx, `SELECT version,detail,recorded_at FROM document_relations WHERE workspace_id=$1 AND project_id=$2 ORDER BY version`, w, p)
	if err != nil {
		return view, err
	}
	defer rows.Close()
	undone := map[int64]bool{}
	for rows.Next() {
		var e DocumentRelation
		if err := rows.Scan(&view.Version, &e, &e.At); err != nil {
			return view, err
		}
		if doc != uuid.Nil && e.Document != doc && e.Target != doc {
			continue
		}
		view.History = append(view.History, e)
		undone[e.Undo] = true
	}
	for _, e := range view.History {
		if e.Undo == 0 && !undone[e.Version] {
			view.Active = append(view.Active, e)
		}
	}
	return view, rows.Err()
}

func (view DocumentRelations) reaches(from, to uuid.UUID) bool {
	seen := map[uuid.UUID]bool{}
	stack := []uuid.UUID{from}
	for len(stack) > 0 {
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if v == to {
			return true
		}
		if seen[v] {
			continue
		}
		seen[v] = true
		for _, e := range view.Active {
			if e.Document == v && e.Action == "replace" {
				stack = append(stack, e.Target)
			}
		}
	}
	return false
}

// ManageProject holds the project lock. Check the graph and both publications
// under that lock, then commit the event together with the command receipt.
func (q *Queries) changeDocumentRelation(ctx context.Context, c Command, in remote.Request) (Reply, []Message, error) {
	fail := func(err error) (Reply, []Message, error) { return Reply{}, nil, err }
	var a struct {
		Action                    string
		Revision, Inherited, Undo int64
		Target                    uuid.UUID
		TargetRevision            int64 `json:"target_revision"`
		Clause                    string
	}
	if json.Unmarshal(in.Task, &a) != nil || strings.TrimSpace(in.Summary) == "" || len(in.Summary) > 2048 || len(a.Clause) > 2048 || strings.ContainsRune(a.Clause, 0) {
		return fail(ErrInvalidCommand)
	}
	w, p := c.WorkspaceID, c.ProjectID
	view, err := q.DocumentRelations(ctx, w, p, uuid.Nil)
	if err != nil {
		return fail(err)
	}
	if view.Version != in.Version {
		return fail(pgx.ErrNoRows)
	}
	e := DocumentRelation{Document: in.Object, Revision: a.Revision, Action: a.Action, Version: view.Version + 1, Actor: c.ActorID, Reason: in.Summary}
	if a.Action == "unlink" {
		if a.Undo < 1 {
			return fail(ErrInvalidCommand)
		}
		for _, old := range view.Active {
			if old.Document == in.Object && old.Version == a.Undo {
				e.Undo, e.Revision, e.Target = old.Version, old.Revision, old.Target
			}
		}
		if e.Undo == 0 {
			return fail(pgx.ErrNoRows)
		}
	} else {
		var body string
		if err = q.db.QueryRow(ctx, `SELECT r.body FROM documents d JOIN document_revisions r
 ON (r.workspace_id,r.project_id,r.document_id,r.revision)=(d.workspace_id,d.project_id,d.id,d.published)
 WHERE d.workspace_id=$1 AND d.project_id=$2 AND d.id=$3 AND d.published=$4 AND NOT d.archived`, w, p, e.Document, e.Revision).Scan(&body); err != nil {
			return fail(err)
		}
		switch a.Action {
		case "link":
			if a.Inherited < 1 || a.Target != uuid.Nil || a.Clause != "" {
				return fail(ErrInvalidCommand)
			}
			if err = q.db.QueryRow(ctx, `SELECT version FROM project_charters WHERE workspace_id=$1 AND project_id=$2 AND slot='inherited' ORDER BY version DESC LIMIT 1`, w, p).Scan(&e.Inherited); err != nil {
				return fail(err)
			}
			if a.Inherited != e.Inherited {
				return fail(pgx.ErrNoRows)
			}
		case "replace":
			if a.Target == uuid.Nil || a.TargetRevision < 1 || strings.TrimSpace(a.Clause) == "" || strings.Index(body, a.Clause) < 0 || strings.Index(body, a.Clause) != strings.LastIndex(body, a.Clause) || view.reaches(a.Target, e.Document) {
				return fail(ErrInvalidCommand)
			}
			e.Target, e.Clause = a.Target, a.Clause
			if err = q.db.QueryRow(ctx, `SELECT published FROM documents WHERE workspace_id=$1 AND project_id=$2 AND id=$3 AND published=$4 AND NOT archived`, w, p, e.Target, a.TargetRevision).Scan(&e.TargetRevision); err != nil {
				return fail(err)
			}
		default:
			return fail(ErrInvalidCommand)
		}
		for _, old := range view.Active {
			if old.Document != e.Document || old.Revision != e.Revision || old.Action != e.Action {
				continue
			}
			start, prior := strings.Index(body, e.Clause), strings.Index(body, old.Clause)
			if e.Action == "link" || start < prior+len(old.Clause) && prior < start+len(e.Clause) {
				return fail(pgx.ErrNoRows)
			}
		}
	}
	raw, err := json.Marshal(e)
	if err != nil {
		return fail(err)
	}
	err = q.db.QueryRow(ctx, `INSERT INTO document_relations(workspace_id,project_id,document_id,revision,version,actor_id,detail)
 VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING recorded_at`, w, p, e.Document, e.Revision, e.Version, c.ActorID, raw).Scan(&e.At)
	if err != nil {
		return fail(err)
	}
	raw, _ = json.Marshal(e)
	body, _ := json.Marshal(remote.Response{Session: *c.SessionID, Version: e.Version, State: e.Action, Context: raw})
	return Reply{Status: 200, Body: body}, nil, nil
}
