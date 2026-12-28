package main

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

// WI-119 handoff contains no paths, credentials, tool output or conversation IDs.
type deviceCheck struct {
	Code      string `json:"code"`
	Operation string `json:"operation"`
	State     string `json:"state"`
	Observed  int64  `json:"observed_at"`
	Revision  int64  `json:"revision"`
}
type checkKey struct {
	Project, Device, Lease uuid.UUID
	Grant, Revision        int64
	Operation              string
}
type readinessCache struct {
	sync.Mutex
	items map[checkKey][]deviceCheck
}

func (s *ownerServer) receiveChecks(w http.ResponseWriter, r *http.Request, tx pgx.Tx, in assistantInput, respond func(any)) {
	if len(in.Handoff) == 0 || len(in.Handoff) > 4 || in.LeaseID == uuid.Nil {
		w.WriteHeader(400)
		return
	}
	now := time.Now().Unix()
	op := in.Handoff[0].Operation
	seen := map[string]bool{}
	for _, v := range in.Handoff {
		switch v.Code {
		case "PROJECT_MATCH", "TOOL_APPROVED", "CLIENT_COMPATIBLE", "HOOK_WORKING":
		default:
			w.WriteHeader(400)
			return
		}
		switch v.State {
		case "ready", "attention", "blocked", "unknown", "not_applicable":
		default:
			w.WriteHeader(400)
			return
		}
		if (op != "manual" && op != "development" && op != "hook") || v.Operation != op || v.Observed > now || now-v.Observed >= 60 || v.Observed <= 0 || seen[v.Code] || v.Revision != in.Handoff[0].Revision {
			w.WriteHeader(400)
			return
		}
		seen[v.Code] = true
	}
	k := checkKey{Project: in.ProjectID, Device: in.DeviceID, Lease: in.LeaseID, Operation: op}
	err := tx.QueryRow(r.Context(), `SELECT d.summary_version,coalesce(e.binding_revision,0)
 FROM assistant_devices d JOIN projects p ON p.workspace_id=d.workspace_id AND p.id=d.project_id
 LEFT JOIN effective_repositories e ON e.workspace_id=p.workspace_id AND e.project_id=p.id
 WHERE d.workspace_id=$1 AND d.project_id=$2 AND d.device_id=$3 AND d.instance_id=$4 AND d.lease_id=$5
 AND d.expires_at>clock_timestamp() AND d.summary_read AND d.revoked_at IS NULL AND NOT p.archived`,
		s.store.Workspace, k.Project, k.Device, in.InstanceID, k.Lease).Scan(&k.Grant, &k.Revision)
	if err != nil || k.Revision != in.Handoff[0].Revision {
		w.WriteHeader(403)
		return
	}
	// Keep the summary only in the running process, for at most one minute of use.
	c := &s.readiness
	c.Lock()
	if c.items == nil {
		c.items = make(map[checkKey][]deviceCheck)
	}
	for id, list := range c.items {
		if now-list[0].Observed >= 60 {
			delete(c.items, id)
		}
	}
	if previous := c.items[k]; len(previous) > 0 && previous[0].Observed > in.Handoff[0].Observed {
		c.Unlock()
		w.WriteHeader(409)
		return
	}
	c.items[k] = in.Handoff
	c.Unlock()
	respond(map[string]bool{"accepted": true})
}

type healthCheck struct {
	deviceCheck
	Scope  string `json:"scope"`
	Source string `json:"source"`
	Reason string `json:"reason"`
	Next   string `json:"next_action"`
}

func (s *ownerServer) projectHealth(w http.ResponseWriter, r *http.Request, tx pgx.Tx, in assistantInput, respond func(any)) {
	ctx, ws, p, d, op := r.Context(), s.store.Workspace, in.ProjectID, in.DeviceID, in.Operation
	w.Header().Set("Cache-Control", "private, no-store")
	var ref repository.Remote
	var branch string
	var rev int64
	err := tx.QueryRow(ctx, `SELECT coalesce(b.github_id,0),coalesce(b.full_name,''),coalesce(e.integration_branch,''),coalesce(e.binding_revision,0)
 FROM projects p LEFT JOIN effective_repositories e ON e.workspace_id=p.workspace_id AND e.project_id=p.id
 LEFT JOIN repository_bindings b ON (b.workspace_id,b.project_id,b.revision)=(e.workspace_id,e.project_id,e.binding_revision)
 WHERE p.workspace_id=$1 AND p.id=$2 AND NOT p.archived`, ws, p).Scan(&ref.ID, &ref.FullName, &branch, &rev)
	if err != nil {
		w.WriteHeader(404)
		return
	}
	now := time.Now().Unix()
	checks := []healthCheck{}
	expires := now + 30
	add := func(code, state, scope, source, reason, next string) {
		checks = append(checks, healthCheck{deviceCheck{code, op, state, now, rev}, scope, source, reason, next})
	}
	switch op {
	case "repository":
		if ref.ID == 0 {
			for _, code := range []string{"PR_ENFORCED", "TICKET_ENFORCED"} {
				add(code, "not_applicable", "repository", "Hub", "unbound_repo", "record")
			}
			break
		}
		readCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		facts := s.github.Protection(readCtx, ref, branch)
		for _, item := range []struct{ code, reason string }{{"PR_ENFORCED", facts.PR}, {"TICKET_ENFORCED", facts.Ticket}} {
			state, next := "attention", "review_rules"
			switch item.reason {
			case "unknown":
				state, next = "unknown", "check_access"
			case "active":
				state, next = "ready", "review_exceptions"
			case "configured":
				next = "verify_source"
			}
			add(item.code, state, branch, "GitHub", item.reason, next)
		}
	case "record":
		add("PROJECT_RECORD", "ready", "project", "Hub", "available", "record")
	case "manual", "development", "hook":
		if d == uuid.Nil {
			add("DEVICE_LEASE", "unknown", "device", "Hub", "no_device", "manual")
			break
		}
		k := checkKey{Project: p, Device: d, Revision: rev, Operation: op}
		var live, allowed, review bool
		var until int64
		err = tx.QueryRow(ctx, `SELECT coalesce(lease_id,$4),summary_version,coalesce(expires_at>clock_timestamp(),false),summary_read,coalesce(model<>'',false),coalesce(floor(extract(epoch from expires_at))::bigint,0)
 FROM assistant_devices WHERE workspace_id=$1 AND project_id=$2 AND device_id=$3 AND revoked_at IS NULL`, ws, p, d, uuid.Nil).Scan(&k.Lease, &k.Grant, &live, &allowed, &review, &until)
		if err == pgx.ErrNoRows {
			w.WriteHeader(403)
			return
		}
		if err != nil {
			w.WriteHeader(503)
			return
		}
		if !live {
			add("DEVICE_LEASE", "attention", "device", "Hub", "expired", "reconnect")
			break
		}
		expires = min(expires, until)
		add("DEVICE_LEASE", "ready", "device", "Hub", "connected", "inspect")
		if review {
			add("REVIEW", "ready", "device", "Hub", "review_available", "open_task")
		} else {
			add("REVIEW", "unknown", "device", "Hub", "no_review", "manual")
		}
		if !allowed {
			add("SUMMARY_ACCESS", "blocked", "device", "Hub", "no_access", "manual")
			break
		}
		s.readiness.Lock()
		list := s.readiness.items[k]
		s.readiness.Unlock()
		codes := []string{"PROJECT_MATCH", "CLIENT_COMPATIBLE", "TOOL_APPROVED"}
		if op == "hook" {
			codes = []string{"HOOK_WORKING"}
		}
		if op == "manual" {
			codes = []string{"PROJECT_MATCH"}
		}
		for _, code := range codes {
			add(code, "unknown", "device", "Deck", "not_reported", "manual")
			for _, v := range list {
				if v.Code != code {
					continue
				}
				row := &checks[len(checks)-1]
				row.Observed = v.Observed
				if v.Observed > now || now-v.Observed >= 60 {
					row.Reason = "expired"
					row.Next = "recheck"
					break
				}
				expires = min(expires, v.Observed+60)
				row.State, row.Reason, row.Next = v.State, v.State, "recheck"
				if v.State == "ready" {
					row.Next = "open_task"
				}
				break
			}
		}
	default:
		w.WriteHeader(400)
		return
	}
	respond(map[string]any{"project_id": p, "device_id": d, "operation": op, "checks": checks, "expires_at": expires})
}
