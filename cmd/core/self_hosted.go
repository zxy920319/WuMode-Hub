package main

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"time"

	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/filestore"
)

// Set by the offline builder. Never infer the running version from a client.
var kitRevision string
var maintenanceSHA = regexp.MustCompile("^[0-9a-f]{40}$")

type maintenanceReport struct {
	Checked     time.Time  `json:"checked_at"`
	Revision    string     `json:"revision,omitempty"`
	Files       string     `json:"files"`
	Memory      string     `json:"memory"`
	Certificate string     `json:"certificate"`
	Expires     *time.Time `json:"expires_at,omitempty"`
	Backup      string     `json:"backup"`
}

func maintenanceMemory(p localProgress, idx db.MemorySyncStatus) string {
	switch {
	case p.Head == "" || p.GitHead == "" || idx.Status == "failed":
		return "unavailable"
	case p.Pending != "" || p.Head != p.GitHead || idx.Active != p.Head || idx.Target != p.Head || idx.Status != "succeeded":
		return "pending"
	case !p.Writable:
		return "read_only"
	default:
		return "indexed"
	}
}

func (s *ownerServer) maintenanceBase(now time.Time) maintenanceReport {
	// Archive files and keys are intentionally outside the Core container.
	m := maintenanceReport{Checked: now.UTC(), Files: "unavailable", Memory: "unavailable", Certificate: "unknown", Backup: "check_on_host"}
	if maintenanceSHA.MatchString(kitRevision) {
		m.Revision = kitRevision
	}
	if !s.certUntil.IsZero() && !s.certFrom.IsZero() {
		end := s.certUntil.UTC()
		m.Expires = &end
		switch {
		case now.Before(s.certFrom) || !now.Before(end):
			m.Certificate = "outside_validity"
		case end.Sub(now) <= 14*24*time.Hour:
			m.Certificate = "renew_soon"
		default:
			m.Certificate = "within_validity"
		}
	}
	return m
}

func (s *ownerServer) maintenanceSnapshot(ctx context.Context, now time.Time) maintenanceReport {
	m := s.maintenanceBase(now)
	if !s.hasLibrary() {
		m.Memory = "not_configured"
	} else if s.memoryDir != "" {
		if s.memoryReadiness(ctx, s.libraryIndex()) == nil {
			m.Memory = "ready"
		} else {
			m.Memory = "unavailable"
		}
	} else if s.localMemory == nil {
		m.Memory = "external"
	} else if p, err := s.localProgress(ctx); err == nil {
		index := s.store.MemoryIndex(s.memorySource.RepositoryID, s.memorySource.Branch)
		if idx, err := index.Status(ctx); err == nil {
			m.Memory = maintenanceMemory(p, idx)
		}
	}
	// Marker probe only. No path, filesystem inventory or write test.
	f, err := readStorage(ctx, s.store.Pool, s.store.Workspace)
	if err == nil && filestore.Probe(f.current(), false) == nil {
		m.Files = "reachable"
	}
	return m
}

func (s *ownerServer) maintenance(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	m := s.maintenanceSnapshot(ctx, time.Now())
	if ctx.Err() != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(m)
}
