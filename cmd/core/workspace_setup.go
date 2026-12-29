package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/zxy920319/WuMode-Hub/internal/compat"
)

type workspacePreferences struct {
	Name     string `json:"name"`
	Language string `json:"language"`
	Zone     string `json:"zone"`
	Version  int64  `json:"version"`
}

func (s *ownerServer) workspaceSetup(w http.ResponseWriter, r *http.Request) {
	ctx, ws, pool := r.Context(), s.store.Workspace, s.store.Pool
	w.Header().Set("Cache-Control", "private, no-store")
	var p workspacePreferences
	if r.Method == "GET" {
		var hasProjects bool
		err := pool.QueryRow(ctx, `SELECT coalesce(display_name,''),coalesce(language,''),coalesce(calendar_zone,''),coalesce(version,0),
   EXISTS (SELECT FROM projects WHERE workspace_id=$1)
   FROM workspaces w LEFT JOIN workspace_preferences p ON p.workspace_id=w.id WHERE w.id=$1`, ws).
			Scan(&p.Name, &p.Language, &p.Zone, &p.Version, &hasProjects)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		auth := "password"
		if s.tailnet != nil {
			auth = "tailnet"
		}
		w.Header().Set("Content-Type", "application/json")
		var origins []string
		if n := s.moveNotice; n != nil && time.Now().Before(n.Until) {
			origins = n.Origins
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"preferences": p, "has_projects": hasProjects, "authentication": auth, "move_candidates": origins, "services": s.setupServices()})
		return
	}
	if !readBody(w, r, &p) {
		w.WriteHeader(400)
		return
	}
	p.Name = strings.TrimSpace(p.Name)
	if p.Version < 0 || p.Name == "" || utf8.RuneCountInString(p.Name) > 100 || strings.IndexFunc(p.Name, unicode.IsControl) >= 0 ||
		(p.Language != "en" && p.Language != "zh") || p.Zone == "" || p.Zone == "Local" || len(p.Zone) > 100 || strings.ContainsAny(p.Zone, "\\\x00") {
		w.WriteHeader(400)
		return
	}
	if _, err := time.LoadLocation(p.Zone); err != nil {
		w.WriteHeader(400)
		return
	}
	// A stale edit must never turn into an insert or overwrite a newer revision.
	statement := `INSERT INTO workspace_preferences(workspace_id,display_name,language,calendar_zone,version)
 VALUES($1,$2,$3,$4,$5::bigint+1) ON CONFLICT DO NOTHING`
	if p.Version != 0 {
		statement = `UPDATE workspace_preferences SET display_name=$2,language=$3,calendar_zone=$4,version=version+1
    WHERE workspace_id=$1 AND version=$5`
	}
	result, err := pool.Exec(ctx, statement, ws, p.Name, p.Language, p.Zone, p.Version)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	if result.RowsAffected() != 1 {
		w.WriteHeader(409)
		return
	}
	w.WriteHeader(204)
}

// Only report configuration known to this process. These flags do not
// establish reachability, project access or installation on another host.
func (s *ownerServer) setupServices() map[string]bool {
	return map[string]bool{
		"git":       s.github != nil,
		"memory":    s.localMemory != nil || s.memorySource != nil,
		"reminders": s.messengerRunning.Load(),
		"mqtt":      s.monitor != nil || compat.Getenv("WUMODE_MONITOR_ADDRESS") != "",
		"files":     compat.Getenv("WUMODE_FILE_LOCAL") != "" || compat.Getenv("WUMODE_FILE_CUSTOM") != "" || compat.Getenv("WUMODE_FILE_NAS") != "" || compat.Getenv("WUMODE_FILE_ROOT") != "" || compat.Getenv("WUMODE_FILE_WEBDAV") != "",
	}
}
