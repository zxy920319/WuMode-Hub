package main

import (
	"context"
	"encoding/hex"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

// The business guard already holds this actor's live consent. Never select by
// display name or take over a standalone receiver or a different live instance.
func resumeDeck(ctx context.Context, tx pgx.Tx, ws, p, d uuid.UUID, input json.RawMessage) (any, error) {
	var request struct {
		Registration, Workspace uuid.UUID
		Fingerprint             string
	}
	if !strictBusiness(input, &request) {
		return nil, db.ErrInvalidCommand
	}
	if request.Registration != d || request.Workspace != ws {
		return nil, businessHTTPError(403)
	}
	fp, err := hex.DecodeString(request.Fingerprint)
	if err != nil || len(fp) != 32 {
		return nil, db.ErrInvalidCommand
	}
	var root uuid.UUID
	err = tx.QueryRow(ctx, `SELECT project_id FROM assistant_devices WHERE workspace_id=$1 AND device_id=$2
 AND project_id=workspace_root FOR UPDATE`, ws, d).Scan(&root)
	if err == pgx.ErrNoRows {
		err = tx.QueryRow(ctx, `INSERT INTO assistant_devices(workspace_id,project_id,device_id,approved_by,fingerprint,workspace_root,registration)
    SELECT workspace_id,project_id,device,owner_session,$4,project_id,device FROM live_deck_projects
    WHERE workspace_id=$1 AND project_id=$2 AND device=$3 ON CONFLICT DO NOTHING RETURNING project_id`, ws, p, d, fp).Scan(&root)
	} else if err == nil {
		err = tx.QueryRow(ctx, `UPDATE assistant_devices a SET fingerprint=$4
    WHERE a.workspace_id=$1 AND a.project_id=$2 AND a.registration=$3 AND a.revoked_at IS NULL
    AND (a.fingerprint=$4 OR NOT EXISTS(SELECT FROM assistant_devices x
      WHERE x.workspace_id=$1 AND x.device_id=$3 AND x.revoked_at IS NULL AND x.expires_at>clock_timestamp()))
    RETURNING a.project_id`, ws, root, d, fp).Scan(&root)
	}
	if err != nil {
		return nil, err
	}
	return map[string]uuid.UUID{"device": d, "workspace": ws, "root": root}, nil
}

// Check the parent on every native operation, including after a lost reply.
// Discovery can use another live project if the original anchor was archived.
func deckAllowed(ctx context.Context, tx pgx.Tx, ws, d, p uuid.UUID, discovery bool) bool {
	var id uuid.UUID
	return tx.QueryRow(ctx, `SELECT project_id FROM live_deck_projects WHERE workspace_id=$1 AND device=$2
 AND (project_id=$3 OR $4) LIMIT 1 FOR SHARE`, ws, d, p, discovery).Scan(&id) == nil
}
