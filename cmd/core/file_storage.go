package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/compat"
	"github.com/zxy920319/WuMode-Hub/internal/filestore"
)

type location struct {
	ID   string `json:"id"`
	Path string `json:"path,omitempty"`
	disk filestore.Backend
}
type fileSettings struct {
	Locations []location `json:"locations"`
	Active    string     `json:"active"`
	Revision  int64      `json:"revision"`
	Versions  int64      `json:"versions"`
	Bytes     int64      `json:"bytes"`
	Available bool       `json:"available"`
	Proof     string     `json:"proof,omitempty"`
	binding   string
}
type storageAction struct {
	Action   string `json:"action"`
	Target   string `json:"target"`
	Revision int64  `json:"revision"`
	Proof    string `json:"proof"`
}

var storageBusy = errors.New("storage_busy")
var storageChanged = errors.New("storage_changed")
var unknownStorage = errors.New("storage_not_authorized")

// Only operators can grant paths. The owner selects a fixed ID. Existing
// deployments retain WebDAV precedence even if its secret cannot be read.
func configuredFiles(ctx context.Context, ws uuid.UUID) fileSettings {
	f := fileSettings{Active: "local", Locations: []location{}}
	add := func(id, root, volume string) {
		if filepath.IsAbs(root) && (id == "existing" || filepath.Clean(root) == root && filepath.Dir(root) != root) {
			display := root
			if id == "nas" || id == "custom" {
				if host := compat.Getenv("WUMODE_FILE_" + strings.ToUpper(id) + "_HOST"); host != "" && !strings.Contains(host, "://") {
					display = host
				}
			}
			f.Locations = append(f.Locations, location{id, display, filestore.Store{Root: root, Volume: volume}})
		}
	}
	add("local", compat.Getenv("WUMODE_FILE_LOCAL"), "local-"+ws.String())
	if root, ok := compat.LookupEnv("WUMODE_FILE_ROOT"); ok || compat.Getenv("WUMODE_FILE_VOLUME") != "" {
		f.Active = "existing"
		add("existing", root, compat.Getenv("WUMODE_FILE_VOLUME"))
	}
	if file, ok := compat.LookupEnv("WUMODE_FILE_WEBDAV"); ok {
		f.Active = "webdav"
		f.Locations = append(f.Locations, location{ID: "webdav", disk: filestore.WebDAV(ctx, file)})
	}
	add("custom", compat.Getenv("WUMODE_FILE_CUSTOM"), compat.Getenv("WUMODE_FILE_CUSTOM_VOLUME"))
	add("nas", compat.Getenv("WUMODE_FILE_NAS"), compat.Getenv("WUMODE_FILE_NAS_VOLUME"))
	return f
}
func (f fileSettings) find(id string) filestore.Backend {
	for _, l := range f.Locations {
		if l.ID == id {
			return l.disk
		}
	}
	return nil
}
func (f fileSettings) current() filestore.Backend {
	b := f.find(f.Active)
	if b == nil || f.binding != "" && filestore.Identity(b) != f.binding {
		return filestore.Store{}
	}
	return b
}

type fileQuery interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func readStorage(ctx context.Context, q fileQuery, ws uuid.UUID) (fileSettings, error) {
	f := configuredFiles(ctx, ws)
	err := q.QueryRow(ctx, "SELECT location,binding,revision FROM workspace_file_storage WHERE workspace_id=$1", ws).Scan(&f.Active, &f.binding, &f.Revision)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return f, err
}

// Held through the upload receipt commit, across Core processes. Ordinary
// project edits and downloads do not acquire this lock.
func lockStorage(ctx context.Context, tx pgx.Tx, ws uuid.UUID, exclusive bool) error {
	sql := "SELECT pg_try_advisory_xact_lock_shared(hashtextextended($1, 569))"
	if exclusive {
		sql = "SELECT pg_try_advisory_xact_lock(hashtextextended($1, 569))"
	}
	var acquired bool
	if err := tx.QueryRow(ctx, sql, ws.String()).Scan(&acquired); err != nil {
		return err
	}
	if !acquired {
		return storageBusy
	}
	return nil
}

func copyVersions(ctx context.Context, tx pgx.Tx, ws uuid.UUID, from, to filestore.Backend) error {
	rows, err := tx.Query(ctx, "SELECT project_id,file_id,id,sha256,bytes FROM file_versions WHERE workspace_id=$1 ORDER BY project_id,file_id,id", ws)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var k filestore.Key
		var hash string
		var size int64
		if err = rows.Scan(&k.Project, &k.File, &k.Version, &hash, &size); err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		// A retry can reuse a previous, independently verified immutable object.
		if data, e := to.Get(k, hash); e == nil && int64(len(data)) == size {
			continue
		}
		data, e := from.Get(k, hash)
		if e != nil {
			return e
		}
		if int64(len(data)) != size {
			return filestore.Corrupt
		}
		if e = to.Put(k, data, hash); e != nil {
			return e
		}
		check, e := to.Get(k, hash)
		if e != nil {
			return e
		}
		if int64(len(check)) != size {
			return filestore.Corrupt
		}
	}
	return rows.Err()
}

func (s *ownerServer) storageOperation(ctx context.Context, a storageAction) (fileSettings, error) {
	ws := s.store.Workspace
	var f fileSettings
	err := pgx.BeginFunc(ctx, s.store.Pool, func(tx pgx.Tx) error {
		if a.Action == "apply" {
			if err := lockStorage(ctx, tx, ws, true); err != nil {
				return err
			}
		}
		var err error
		f, err = readStorage(ctx, tx, ws)
		if err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, "SELECT count(*),coalesce(sum(bytes),0) FROM file_versions WHERE workspace_id=$1", ws).Scan(&f.Versions, &f.Bytes); err != nil {
			return err
		}
		if a.Action == "status" {
			f.Available = filestore.Probe(f.current(), false) == nil
			return nil
		}
		to := f.find(a.Target)
		if to == nil {
			return unknownStorage
		}
		if a.Revision != f.Revision {
			return storageChanged
		}
		if err = filestore.Probe(to, true); err != nil {
			return err
		}
		from := f.current()
		if f.Versions > 0 {
			if err = filestore.Probe(from, false); err != nil {
				return err
			}
		}
		proof := filestore.Digest([]byte(fmt.Sprint(ws, "/", f.Revision, "/", f.Versions, "/", a.Target, "/", filestore.Identity(from), "/", filestore.Identity(to))))
		if a.Action == "test" {
			f.Proof = proof
			return nil
		}
		if a.Proof != proof {
			return storageChanged
		}
		if err = copyVersions(ctx, tx, ws, from, to); err != nil {
			return err
		}
		if err = filestore.Probe(to, true); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO workspace_file_storage(workspace_id,location,binding,revision) VALUES($1,$2,$3,1)
  ON CONFLICT (workspace_id) DO UPDATE SET location=excluded.location,binding=excluded.binding,revision=workspace_file_storage.revision+1`, ws, a.Target, filestore.Identity(to))
		if err == nil {
			f.Revision++
			f.Active = a.Target
			f.Available = true
		}
		return err
	})
	return f, err
}

func (s *ownerServer) storageSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/json")
	a := storageAction{Action: "status"}
	if r.Method == "POST" && (!readBody(w, r, &a) || (a.Action != "test" && a.Action != "apply")) {
		w.WriteHeader(400)
		return
	}
	// Copy times vary with the volume. A cancelled request rolls back the
	// selection. Committed content on either side is never removed.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	f, err := s.storageOperation(r.Context(), a)
	if err == nil {
		_ = json.NewEncoder(w).Encode(f)
		return
	}
	switch err {
	case storageChanged, storageBusy:
		w.WriteHeader(409)
	case unknownStorage:
		w.WriteHeader(403)
	case filestore.Offline, filestore.Corrupt, filestore.Full, filestore.ReadOnly:
		w.WriteHeader(503)
	default:
		w.WriteHeader(503)
		err = filestore.Offline
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"code": err.Error()})
}
