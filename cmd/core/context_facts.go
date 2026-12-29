package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	cp "github.com/zxy920319/WuMode-Hub/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

func (s *ownerServer) remoteFacts(ctx context.Context, w http.ResponseWriter, in remote.Request, out remote.Response, t db.RemoteContextParams, allowed func() bool) {
	w.Header().Set("Cache-Control", "no-store")
	expected := remote.Request{Project: in.Project, Native: in.Native, Ticket: in.Ticket, Snapshot: in.Snapshot, Version: in.Version}
	if in.Kind == "report" && in.Object != uuid.Nil {
		expected.Kind = in.Kind
		expected.Object = in.Object
	}
	if in.Ticket == uuid.Nil || in.Snapshot == uuid.Nil || in.Version <= 0 || !reflect.DeepEqual(in, expected) {
		w.WriteHeader(400)
		return
	}
	var body []byte
	err := pgx.BeginTxFunc(ctx, s.store.Pool, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		f, e := db.New(tx).ContextFacts(ctx, t, in.Snapshot, in.Version, in.Object)
		if e != nil {
			return e
		}
		out.TicketKey = ""
		out.Context, e = json.Marshal(f)
		if e != nil {
			return e
		}
		body, e = json.Marshal(out)
		if len(body) > cp.FactsLimit {
			return db.ErrFactsLimit
		}
		return e
	})
	if !allowed() {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	switch {
	case errors.Is(err, db.ErrFactsChanged):
		w.WriteHeader(409)
		_, _ = w.Write([]byte(`{"error":"source_changed"}`))
	case errors.Is(err, db.ErrFactsLimit):
		w.WriteHeader(422)
		_, _ = w.Write([]byte(`{"error":"facts_too_large"}`))
	case errors.Is(err, pgx.ErrNoRows):
		w.WriteHeader(404)
	case err != nil:
		w.WriteHeader(503)
	default:
		_, _ = w.Write(body)
	}
}
