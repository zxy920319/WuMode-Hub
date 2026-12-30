package main

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"net/http"
	"slices"
	"time"
)

// A pointer to the Client journal in the existing assistant event ledger.
// No commands, credentials, paths, observations or model text are accepted.
type doctorSummary struct {
	Run      uuid.UUID `json:"run_id"`
	Command  uuid.UUID `json:"command_id"`
	State    string    `json:"state"`
	Rollback string    `json:"rollback"`
	Reason   string    `json:"reason"`
	At       int64     `json:"observed_at"`
}
type doctorEvent struct {
	doctorSummary
	Action string    `json:"action"`
	Grant  int64     `json:"grant"`
	Lease  uuid.UUID `json:"lease"`
	Issued int64     `json:"issued"`
}

func (v doctorSummary) valid() bool {
	return v.Run != uuid.Nil && v.Command != uuid.Nil && v.At > 0 && v.At <= time.Now().Unix()+5 &&
		slices.Contains([]string{"ready", "failed", "unknown", "healthy", "verified", "waiting", "blocked", "awaiting_event", "cancelled", "authorization_required", "unverified", "running", "not_applicable"}, v.State) &&
		slices.Contains([]string{"none", "restored", "failed", "pending", "skipped_changed", "authorization_required"}, v.Rollback) &&
		slices.Contains([]string{"verified", "event", "permission", "changed", "unavailable", "pending", "cancelled", "unknown"}, v.Reason)
}

const latestDoctor = `SELECT response FROM assistant_events WHERE workspace_id=$1 AND project_id=$2 AND device_id=$3 AND operation='doctor' ORDER BY created_at DESC LIMIT 1`

func (s *ownerServer) doctorOffer(ctx context.Context, tx pgx.Tx, p, d, instance uuid.UUID) *doctorEvent {
	var e doctorEvent
	err := tx.QueryRow(ctx, `SELECT a.response FROM (`+latestDoctor+`) a JOIN assistant_devices d ON d.workspace_id=$1 AND d.project_id=$2 AND d.device_id=$3
 JOIN projects p ON p.workspace_id=d.workspace_id AND p.id=d.project_id WHERE d.instance_id=$4 AND d.lease_id::text=a.response->>'lease' AND d.summary_read AND d.summary_version::text=a.response->>'grant' AND d.revoked_at IS NULL AND NOT p.archived AND d.expires_at>clock_timestamp()`, s.store.Workspace, p, d, instance).Scan(&e)
	if err != nil || e.State != "pending" || time.Now().Unix()-e.Issued > 60 {
		return nil
	}
	return &e
}
func (s *ownerServer) doctorEvent(w http.ResponseWriter, r *http.Request, tx pgx.Tx, in assistantInput, native bool, respond func(any)) {
	ctx, ws, p, d := r.Context(), s.store.Workspace, in.ProjectID, in.DeviceID
	var lease, instance uuid.UUID
	var grant int64
	var available bool
	err := tx.QueryRow(ctx, `SELECT lease_id,instance_id,summary_version,coalesce((SELECT response->>'doctorVersion'='1' FROM assistant_events WHERE workspace_id=$1 AND project_id=$2 AND device_id=$3 AND operation IN ('register','renew') ORDER BY created_at DESC LIMIT 1),false)
 FROM assistant_devices d JOIN projects p ON d.workspace_id=p.workspace_id AND d.project_id=p.id
 WHERE d.workspace_id=$1 AND d.project_id=$2 AND d.device_id=$3 AND d.revoked_at IS NULL AND d.expires_at>clock_timestamp() AND d.summary_read AND NOT p.archived FOR UPDATE OF d`, ws, p, d).Scan(&lease, &instance, &grant, &available)
	if err != nil || !available {
		w.WriteHeader(403)
		return
	}
	var v doctorEvent
	err = tx.QueryRow(ctx, latestDoctor, ws, p, d).Scan(&v)
	if err != nil && err != pgx.ErrNoRows {
		w.WriteHeader(503)
		return
	}
	if v.Grant != grant {
		v = doctorEvent{}
	}
	now := time.Now().Unix()
	if native {
		a := in.Doctor
		if in.InstanceID != instance || in.LeaseID != lease || lease != v.Lease || a == nil || !a.valid() || a.Run != v.Run || a.Command != v.Command {
			w.WriteHeader(403)
			return
		}
		if v.State != "pending" {
			if *a != v.doctorSummary {
				w.WriteHeader(409)
				return
			}
			respond(v)
			return
		}
		v.doctorSummary = *a
	} else {
		if in.Action == "doctorStatus" {
			if v.State == "pending" && (v.Lease != lease || now-v.Issued > 60) {
				v.State = "unknown"
				v.Reason = "unknown"
			}
			respond(v)
			return
		}
		if in.RequestID == uuid.Nil || in.Dispatch == uuid.Nil {
			w.WriteHeader(400)
			return
		}
		if in.Dispatch == v.Command && in.RequestID == v.Run && in.Action == v.Action {
			respond(v)
			return
		}
		if v.State == "pending" && now-v.Issued <= 60 && v.Lease == lease && in.Action != "doctorCancel" {
			w.WriteHeader(409)
			return
		}
		switch in.Action {
		case "doctorCheck", "doctorRepair":
			if v.Run == in.RequestID {
				w.WriteHeader(409)
				return
			}
			v = doctorEvent{doctorSummary: doctorSummary{Run: in.RequestID}}
		case "doctorRefresh", "doctorResume", "doctorCancel":
			if in.RequestID != v.Run || v.Action == "doctorCheck" {
				w.WriteHeader(409)
				return
			}
		default:
			w.WriteHeader(400)
			return
		}
		v.Grant = grant
		v.Lease = lease
		v.Command = in.Dispatch
		v.Issued = now
		v.State = "pending"
		v.Action = in.Action
		v.Reason = "pending"
		v.At = 0
		if in.Action == "doctorCheck" || in.Action == "doctorRepair" {
			raw, _ := json.Marshal(v)
			if _, err = tx.Exec(ctx, `INSERT INTO assistant_events(workspace_id,project_id,device_id,request_id,operation,digest,response) VALUES($1,$2,$3,$4,'doctor',$5,$6)`, ws, p, d, v.Run, v.Command[:], raw); err != nil {
				w.WriteHeader(409)
				return
			}
			respond(v)
			return
		}
	}
	tag, err := tx.Exec(ctx, `UPDATE assistant_events SET response=$5 WHERE workspace_id=$1 AND project_id=$2 AND device_id=$3 AND request_id=$4 AND operation='doctor'`, ws, p, d, v.Run, v)
	if err != nil || tag.RowsAffected() != 1 {
		w.WriteHeader(409)
		return
	}
	respond(v)
}
