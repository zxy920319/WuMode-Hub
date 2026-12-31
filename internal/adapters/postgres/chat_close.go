package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// ChatMove records an authorized agent's attestation, never an owner login
// or a verified completion. No descendants or execution records are changed.
func (q *Queries) ChatMove(ctx context.Context, c Command, in remote.Request) (Reply, []Message, error) {
	bad := func(err error) (Reply, []Message, error) { return Reply{}, nil, err }
	w, p, id := c.WorkspaceID, c.ProjectID, in.Object
	if id == uuid.Nil || in.Version < 1 || in.Execution != uuid.Nil || len(in.Merges) != 0 || len(in.Evidence) != 0 || in.Ticket != uuid.Nil || c.SessionID == nil {
		return bad(ErrInvalidCommand)
	}
	if err := q.LockTicketProject(ctx, w, p, true); err != nil {
		return bad(err)
	}
	action, lane := "force_close", "done"
	continuing := in.Kind == "continue_work" || in.Kind == "continue_work_preview"
	if continuing {
		action, lane = "continue_work", "in_progress"
	}
	var key string
	err := q.db.QueryRow(ctx, `SELECT n.ticket_key FROM ticket_work t JOIN ticket_numbers n USING(workspace_id,project_id)
 WHERE t.workspace_id=$1 AND t.project_id=$2 AND t.id=$3 AND n.ticket_id=t.id AND t.row_version=$4 AND ($5 OR t.state<>'done') FOR UPDATE OF t`, w, p, id, in.Version, continuing).Scan(&key)
	if err != nil {
		return bad(err)
	}
	e := BoardEdit{Project: p, ID: id, Version: in.Version, Placement: &Placement{Lane: lane}}
	state, warnings, err := q.ownerWarnings(ctx, w, e)
	if err != nil {
		return bad(err)
	}
	var impact *ReopenRequired
	if continuing {
		if state != "done" && state != "in_progress" {
			return bad(pgx.ErrNoRows)
		}
		impact, err = q.lockReopenChain(ctx, w, e, nil)
		if err != nil {
			return bad(err)
		}
		for _, item := range impact.Ancestors {
			warnings = append(warnings, fmt.Sprintf("%s:reopen_ancestor:%d", item.ID, item.Version))
		}
		if err := q.checkContinuation(ctx, w, e, impact); err != nil {
			return bad(err)
		}
	}
	sort.Strings(warnings)
	preview := in.Kind == action+"_preview"
	audit := map[string]any{"kind": in.Kind, "ticket_key": key, "previous_state": state, "version": in.Version, "warnings": warnings, "verified": false, "cascade": false}
	if continuing {
		audit["ancestors"] = impact.Ancestors
	}
	if preview {
		if in.Source != "" || in.Summary != "" || len(in.Task) != 0 {
			return bad(ErrInvalidCommand)
		}
		audit["preview"] = c.Key
	} else {
		var attestation struct {
			TicketKey  string `json:"ticket_key"`
			Authorized bool   `json:"owner_authorized"`
		}
		if json.Unmarshal(in.Task, &attestation) != nil || !attestation.Authorized || attestation.TicketKey != key {
			return bad(ErrInvalidCommand)
		}
		prior, err := uuid.Parse(in.Source)
		note := strings.TrimSpace(in.Summary)
		if in.Kind != action || err != nil || note == "" || len(note) > 1024 || strings.ContainsRune(note, 0) {
			return bad(ErrInvalidCommand)
		}
		// The ticket version and freshly computed effects below determine
		// freshness, including ancestor changes while the owner considered it.
		var raw []byte
		err = q.db.QueryRow(ctx, `SELECT response FROM command_receipts WHERE workspace_id=$1 AND project_id=$2 AND actor_id=$3 AND session_id=$4 AND request_key=$5
 AND operation=$6`, w, p, c.ActorID, *c.SessionID, prior, "POST /remote/v1/manage/"+action+"_preview/"+id.String()).Scan(&raw)
		if err != nil {
			return bad(err)
		}
		var old struct {
			Context struct {
				Version  int64
				Warnings []string
				Key      string `json:"ticket_key"`
			}
		}
		if json.Unmarshal(raw, &old) != nil || old.Context.Version != in.Version || old.Context.Key != key || !slices.Equal(old.Context.Warnings, warnings) {
			return bad(pgx.ErrNoRows)
		}
		audit["confirmation"] = note
		audit["authorization_kind"] = "agent_relayed"
		audit["preview"] = prior
		if continuing {
			// A manual move would mark the card as owner work again. Release
			// the historical assignment and claim atomically instead.
			if err = q.reopenAncestors(ctx, w, p, impact); err != nil {
				return bad(err)
			}
			_, err = q.db.Exec(ctx, `UPDATE ticket_work SET state='in_progress',row_version=row_version+1,session_id=NULL
 WHERE workspace_id=$1 AND project_id=$2 AND id=$3`, w, p, id)
			if err != nil {
				return bad(err)
			}
			_, err = q.ClaimTicket(ctx, ClaimTicketParams{WorkspaceID: w, ProjectID: p, TicketID: id, SessionID: *c.SessionID, ExpectedVersion: in.Version + 1})
			if err != nil {
				return bad(err)
			}
			if err = q.StartAncestors(ctx, w, p, id); err != nil {
				return bad(err)
			}
			in.Version++
		} else {
			label := fmt.Sprintf("Chat authorization relayed by agent %s · not verified · %s · %s", c.SessionID, note, strings.Join(warnings, ", "))
			if err = q.recordOwnerMove(ctx, w, c.ActorID, e, state, label); err != nil {
				return bad(err)
			}
		}
		state = lane
		in.Version++
	}
	data, _ := json.Marshal(audit)
	body, err := json.Marshal(remote.Response{Session: *c.SessionID, Assigned: continuing && !preview, Ticket: &id, TicketKey: key, Version: in.Version, State: state, Context: data})
	return Reply{Status: 200, Body: body}, nil, err
}

// Only completed work or the current manual In progress decision can be
// delegated. A closed card can still hide an active execution.
func (q *Queries) checkContinuation(ctx context.Context, w uuid.UUID, e BoardEdit, impact *ReopenRequired) error {
	ids := []uuid.UUID{e.ID}
	for _, a := range impact.Ancestors {
		ids = append(ids, a.ID)
	}
	var ok bool
	err := q.db.QueryRow(ctx, BoardView+`
 SELECT bool_and((w.state='done' OR (w.state='in_progress' AND EXISTS (
 SELECT FROM owner_board_moves m WHERE (m.workspace_id,m.project_id,m.ticket_id,m.version,m.state)
 = (w.workspace_id,w.project_id,w.id,`+BoardStateVersion+`,w.state))))
 AND (w.session_id IS NULL OR completed_assignment(w))
 AND NOT EXISTS (SELECT FROM executions x WHERE (x.workspace_id,x.project_id,x.ticket_id)=(w.workspace_id,w.project_id,w.id) AND x.state='active'))
 FROM ticket_work w WHERE w.workspace_id=$1 AND w.project_id=$2 AND w.id=ANY($3)`, w, e.Project, ids).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return pgx.ErrNoRows
	}
	return nil
}
