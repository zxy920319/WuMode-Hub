package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/compat"
	"github.com/zxy920319/WuMode-Hub/internal/filestore"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"net/http"
	"time"
)

func fileRead(kind string) bool { return kind == "list" || kind == "get" || kind == "artifacts" }
func (s *ownerServer) files(w http.ResponseWriter, r *http.Request, in remote.Request, actor uuid.UUID, out remote.Response, check func(context.Context, *db.Queries) error) {
	w.Header().Set("Content-Type", "application/json")
	if _, ok := compat.LookupEnv("WUMODE_FILE_WEBDAV"); ok {
		// Only WebDAV transfers need a longer response window than ordinary RPCs.
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		r = r.WithContext(ctx)
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(50 * time.Second))
	}
	ctx, pool, ws := r.Context(), s.store.Pool, s.store.Workspace
	var err error
	if fileRead(in.Kind) {
		var f fileSettings
		if in.Kind == "get" {
			f, err = readStorage(ctx, pool, ws)
		}
		if err == nil {
			out.Context, err = db.New(pool).ReadFiles(ctx, f.current(), ws, in)
		}
	} else {
		raw, _ := json.Marshal(in)
		cmd := db.Command{WorkspaceID: ws, ProjectID: in.Project, ActorID: actor, Key: in.Key, Operation: "POST " + r.URL.Path, Payload: raw}
		if check != nil {
			cmd.SessionID = &out.Session
		}
		var reply db.Reply
		reply, _, err = db.ExecuteCheckedTx(ctx, pool, cmd, check, func(ctx context.Context, tx pgx.Tx) (db.Reply, []db.Message, error) {
			var f fileSettings
			if in.Kind == "put" || in.Kind == "derive" {
				if e := lockStorage(ctx, tx, ws, false); e != nil {
					return db.Reply{}, nil, e
				}
				var e error
				f, e = readStorage(ctx, tx, ws)
				if e != nil {
					return db.Reply{}, nil, e
				}
			}
			return db.New(tx).ChangeFile(ctx, f.current(), cmd, in)
		})
		if err == nil {
			var receipt remote.Response
			err = json.Unmarshal(reply.Body, &receipt)
			if receipt.Session != out.Session {
				err = db.ErrInvalidCommand
			}
			out.State, out.Context, out.Version = receipt.State, receipt.Context, receipt.Version
		}
	}
	switch {
	case errors.Is(err, db.ErrInvalidCommand):
		w.WriteHeader(400)
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, db.ErrKeyReused):
		if fileRead(in.Kind) {
			w.WriteHeader(404)
		} else {
			w.WriteHeader(409)
		}
	case err == storageBusy || err == filestore.Offline || err == filestore.ReadOnly || err == filestore.Full || err == filestore.Corrupt:
		w.WriteHeader(503)
		_ = json.NewEncoder(w).Encode(map[string]string{"code": err.Error()})
	case err != nil:
		w.WriteHeader(503)
	default:
		_ = json.NewEncoder(w).Encode(out)
	}
}
