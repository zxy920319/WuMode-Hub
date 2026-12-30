package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

// Offline maintenance only. Never accept the target workspace from stdin
// without checking it against this installation's configuration.
func reconcileParents(ctx context.Context) error {
	var batch struct {
		Workspace uuid.UUID           `json:"workspace"`
		Project   uuid.UUID           `json:"project"`
		Decisions []db.ParentDecision `json:"decisions"`
	}
	const limit = 128 << 10
	data, err := io.ReadAll(io.LimitReader(os.Stdin, limit+1))
	if err != nil || len(data) > limit {
		return errors.New("invalid acceptance input")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&batch) != nil || dec.Decode(new(any)) != io.EOF {
		return errors.New("invalid acceptance batch")
	}
	store, err := ownerStore(ctx)
	if err != nil {
		return err
	}
	defer store.Pool.Close()
	if batch.Workspace != store.Workspace || batch.Project.String() != os.Getenv("WUMODE_OWNER_PROJECT") {
		return errors.New("target mismatch")
	}
	return store.ReconcileParents(ctx, batch.Project, batch.Decisions)
}
