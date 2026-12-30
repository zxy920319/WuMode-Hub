package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/compat"
)

type installedCalendar struct {
	root    string
	project uuid.UUID
}

func (s *ownerServer) installApp(root, pin string) error {
	app := &installedCalendar{root: root}
	if pin != "" {
		id, err := uuid.Parse(pin)
		if err != nil || id == uuid.Nil {
			return errors.New("invalid calendar project")
		}
		app.project = id
	} else if _, err := os.Stat(filepath.Join(root, "index.html")); err != nil {
		// A standalone Owner API without packaged assets stays API-only.
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	s.app = app
	return nil
}

// Only an explicit pin is protected against archival. Resolve the implicit
// default from committed rows so concurrent requests and restarts agree.
func (s *ownerServer) defaultProject(ctx context.Context) (uuid.UUID, error) {
	if s.app.project != uuid.Nil {
		return s.app.project, nil
	}
	var id uuid.UUID
	err := s.store.Pool.QueryRow(ctx, `SELECT coalesce((SELECT id FROM projects
        WHERE workspace_id=$1 AND NOT archived ORDER BY created_at,id LIMIT 1), $2::uuid)`,
		s.store.Workspace, uuid.Nil).Scan(&id)
	return id, err
}

func (s *ownerServer) requestProject(w http.ResponseWriter, r *http.Request, required bool) (uuid.UUID, bool) {
	id, err := s.defaultProject(r.Context())
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return uuid.Nil, false
	}
	if required && id == uuid.Nil {
		http.Error(w, "Create a project first", http.StatusConflict)
		return uuid.Nil, false
	}
	return id, true
}

var shellFiles = map[string]string{
	"/app/runtime.js": "assets/runtime.js", "/app/g6.js": "assets/g6.js",
	"/app/": "index.html", "/app/calendar.js": "assets/calendar.js",
	"/app/calendar.css": "calendar.css", "/app/manifest.webmanifest": "manifest.webmanifest",
	"/app/192.png": "192.png", "/app/512.png": "512.png", "/app/sw.js": "sw.js",
}

func (s *ownerServer) shell(w http.ResponseWriter, r *http.Request) bool {
	// Redirect bookmarks without a fragment in Location so the browser retains
	// any project and ticket hash. Never alias data endpoints under this path.
	if s.app != nil && r.Method == http.MethodGet && (r.URL.Path == "/app/classic/" || r.URL.Path == "/app/classic") {
		http.Redirect(w, r, "/app/", http.StatusPermanentRedirect)
		return true
	}
	file, ok := shellFiles[r.URL.Path]
	if !ok || s.app == nil || r.Method != "GET" {
		return false
	}
	w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self' http://127.0.0.1:49371/v1/waza/copy; img-src 'self' data: blob:; media-src 'self' blob:; frame-src 'self' blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'")
	if file == "manifest.webmanifest" {
		w.Header().Set("Content-Type", "application/manifest+json")
	}
	http.ServeFile(w, r, filepath.Join(s.app.root, file))
	return true
}
func (s *ownerServer) appData(w http.ResponseWriter, r *http.Request, owner uuid.UUID) {
	v := calendarView{messengerRunning: s.messengerRunning.Load(), pool: s.store.Pool, workspace: s.store.Workspace, owner: owner}
	if r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/app/data/agenda/") {
		v.ownerDay(w, r, strings.TrimPrefix(r.URL.Path, "/app/data/agenda/"))
		return
	}
	if key := compat.Header(r, compat.ProjectHeader, compat.LegacyProjectHeader); key != "" {
		id, err := uuid.Parse(key)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		var visible bool
		if err = s.store.Pool.QueryRow(r.Context(), "SELECT EXISTS(SELECT FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived)", s.store.Workspace, id).Scan(&visible); err != nil {
			w.WriteHeader(503)
			return
		}
		if !visible {
			w.WriteHeader(409)
			return
		}
		v.project = id
	} else {
		id, ok := s.requestProject(w, r, r.Method != "GET")
		if !ok {
			return
		}
		if id == uuid.Nil {
			// The Owner session has already been checked. No project data
			// may be queried before the first project exists.
			from, err := time.Parse(time.DateOnly, strings.TrimPrefix(r.URL.Path, "/app/data/"))
			if err != nil || from.Year() < 1 || from.Year() > 9998 {
				w.WriteHeader(400)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]calendarRow{})
			return
		}
		v.project = id
	}
	w.Header().Set("X-WuMode-Project", v.project.String())
	v.authorized(w, r, strings.TrimPrefix(r.URL.Path, "/app/data/"))
}
