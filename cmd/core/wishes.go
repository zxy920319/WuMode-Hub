package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Only explicit fields of the latest grant may leave the owner's history.
// Select the last event *before* filtering revocations.
const sharedWishGoals = `SELECT coalesce(json_agg(json_build_object(
 'revision',revision,'summary',payload->>'Summary','contribution',payload->>'Contribution',
 'verification',payload->>'Verification') ORDER BY recorded_at),'[]')
 FROM (SELECT DISTINCT ON(owner_id,wish_id) revision,kind,payload,recorded_at
 FROM wish_events WHERE workspace_id=$1 AND project_id=$2 AND kind IN ('share','revoke')
 ORDER BY owner_id,wish_id,seq DESC) g WHERE kind='share'`

type wishGoal struct {
	Beneficiary, Pain, Vision, Boundaries, AI string
	Signs                                     []wishSign
	Idea                                      *uuid.UUID
}

type wishContribution struct {
	Summary, Contribution, Verification string
}

func (c wishContribution) valid() bool {
	return strings.TrimSpace(c.Summary) != "" && strings.TrimSpace(c.Contribution) != "" && strings.TrimSpace(c.Verification) != "" && len(c.Summary)+len(c.Contribution)+len(c.Verification) <= 16000
}

type wishCommand struct {
	Evidence                                              *wishEvidence
	Decision                                              string
	ID, Request                                           uuid.UUID
	Expected                                              int64
	Action, Original, Source, Reason, Affected, Effective string
	Goal                                                  *wishGoal
	Project                                               *uuid.UUID
	wishContribution
}

var errWishDenied = errors.New("owner only")
var errWishConflict = errors.New("refresh wish history")
var errWishInput = errors.New("invalid wish change")

func (s *ownerServer) wishes(w http.ResponseWriter, r *http.Request, owner uuid.UUID) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx, pool, ws := r.Context(), s.store.Pool, s.store.Workspace
	if owner == uuid.Nil {
		w.WriteHeader(403)
		return
	}
	if r.Method == http.MethodGet {
		var data []byte
		err := pool.QueryRow(ctx, `SELECT coalesce(json_agg(payload||jsonb_build_object(
  'Seq',seq,'Revision',revision,'At',recorded_at) ORDER BY wish_id,seq),'[]')
  FROM wish_events WHERE workspace_id=$1 AND owner_id=$2`, ws, owner).Scan(&data)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		_, _ = w.Write(data)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	var c wishCommand
	if !readLimited(w, r, &c, 32768) || c.ID == uuid.Nil || c.Request == uuid.Nil || c.Expected < 0 || c.Action == "prepare" {
		w.WriteHeader(400)
		return
	}
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return appendWish(ctx, tx, ws, owner, c) })
	switch {
	case err == nil:
		w.WriteHeader(204)
	case errors.Is(err, errWishDenied):
		w.WriteHeader(403)
	case errors.Is(err, errWishConflict):
		w.WriteHeader(409)
	case errors.Is(err, errWishInput):
		w.WriteHeader(400)
	default:
		w.WriteHeader(503)
	}
}

func appendWish(ctx context.Context, tx pgx.Tx, ws, owner uuid.UUID, c wishCommand) error {
	// Serialize the short owner write, including first creation and request replay.
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT role='owner' FROM actors WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, ws, owner).Scan(&ok); errors.Is(err, pgx.ErrNoRows) || err == nil && !ok {
		return errWishDenied
	} else if err != nil {
		return err
	}
	raw, err := json.Marshal(c)
	if err != nil || strings.Contains(string(raw), `\u0000`) {
		return errWishInput
	}
	err = tx.QueryRow(ctx, `SELECT payload=$4::jsonb FROM wish_events WHERE workspace_id=$1 AND owner_id=$2 AND request_id=$3`, ws, owner, c.Request, raw).Scan(&ok)
	if err == nil {
		if ok {
			return nil
		}
		return errWishConflict
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var seq, rev int64
	err = tx.QueryRow(ctx, `SELECT coalesce(max(seq),0),coalesce(max(revision),0) FROM wish_events
 WHERE workspace_id=$1 AND owner_id=$2 AND wish_id=$3`, ws, owner, c.ID).Scan(&seq, &rev)
	if err != nil {
		return err
	}
	if seq != c.Expected || (seq == 0) != (c.Action == "create") {
		return errWishConflict
	}
	if c.Action != "create" && (c.Original != "" || c.Source != "") {
		return errWishInput
	}
	if (c.Action == "observe") != (c.Evidence != nil) || (c.Action == "decide") != (c.Decision != "") {
		return errWishInput
	}
	switch c.Action {
	case "observe", "decide":
		if c.Goal != nil || c.Project != nil || c.wishContribution != (wishContribution{}) {
			return errWishInput
		}
		if err = checkWishOutcome(ctx, tx, ws, owner, c, rev); err != nil {
			return err
		}
	case "create", "revise":
		if c.Project != nil || c.wishContribution != (wishContribution{}) {
			return errWishInput
		}
		if c.Action == "create" {
			if strings.TrimSpace(c.Original) == "" {
				return errWishInput
			}
		} else if c.Goal == nil || strings.TrimSpace(c.Reason) == "" || strings.TrimSpace(c.Affected) == "" {
			return errWishInput
		}
		if c.Effective != "" {
			if _, err = time.Parse(time.DateOnly, c.Effective); err != nil {
				return errWishInput
			}
		}
		if c.Goal != nil && c.Goal.Idea != nil {
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM ideas WHERE workspace_id=$1 AND id=$2)`, ws, *c.Goal.Idea).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return errWishInput
			}
		}
		if c.Goal != nil && !validSigns(c.Goal.Signs) {
			return errWishInput
		}
		rev++
	case "prepare", "share", "revoke":
		if c.Project == nil || c.Goal != nil || (c.Action != "revoke" && !c.wishContribution.valid()) || (c.Action == "revoke" && c.wishContribution != (wishContribution{})) {
			return errWishInput
		}
		if c.Action != "revoke" {
			err = tx.QueryRow(ctx, `SELECT true FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived FOR SHARE`, ws, *c.Project).Scan(&ok)
		} else {
			err = tx.QueryRow(ctx, `SELECT kind IN ('prepare','share') FROM wish_events WHERE workspace_id=$1 AND owner_id=$2 AND wish_id=$3 AND project_id=$4 AND kind IN ('prepare','share','revoke') ORDER BY seq DESC LIMIT 1`, ws, owner, c.ID, *c.Project).Scan(&ok)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return errWishInput
		}
		if err != nil {
			return err
		}
		if !ok {
			return errWishInput
		}
	default:
		return errWishInput
	}
	_, err = tx.Exec(ctx, `INSERT INTO wish_events(workspace_id,owner_id,wish_id,seq,revision,request_id,kind,project_id,payload)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, ws, owner, c.ID, seq+1, rev, c.Request, c.Action, c.Project, raw)
	return err
}
