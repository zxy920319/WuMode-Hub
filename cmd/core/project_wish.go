package main

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

type wishSetup struct {
	ID       uuid.UUID
	Expected int64
	wishContribution
}

// Creation records private intent only. A second owner action grants read
// access. Replaying creation must never resurrect a withdrawn permission.
func saveWishSetup(ctx context.Context, tx pgx.Tx, ws, owner uuid.UUID, c panelCommand, replay bool) error {
	var intent wishCommand
	if v := c.SetupWish; v != nil {
		if v.ID == uuid.Nil || v.Expected < 1 || !v.valid() {
			return db.ErrInvalidCommand
		}
		intent = wishCommand{ID: v.ID, Project: &c.Project, Expected: v.Expected, Request: c.Project, Action: "prepare", wishContribution: v.wishContribution}
	}
	if replay {
		raw, err := json.Marshal(intent)
		if err != nil {
			return err
		}
		var same bool
		err = tx.QueryRow(ctx, `SELECT payload=$4::jsonb FROM wish_events WHERE workspace_id=$1 AND owner_id=$2 AND project_id=$3 AND kind='prepare'`, ws, owner, c.Project, raw).Scan(&same)
		if errors.Is(err, pgx.ErrNoRows) && c.SetupWish == nil {
			return nil
		}
		if err != nil {
			return err
		}
		if !same {
			return pgx.ErrNoRows
		}
		return nil
	}
	if c.SetupWish == nil {
		return nil
	}
	err := appendWish(ctx, tx, ws, owner, intent)
	if errors.Is(err, errWishConflict) {
		return pgx.ErrNoRows
	}
	if errors.Is(err, errWishInput) {
		return db.ErrInvalidCommand
	}
	return err
}
