package main

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type collaborationPolicy struct {
	Revision int64  `json:"revision"`
	Ticket   string `json:"ticket"`
	Delivery string `json:"delivery"`
}

func (p collaborationPolicy) valid() bool {
	return p.Revision >= 0 && (p.Ticket == "optional" || p.Ticket == "recommended" || p.Ticket == "required") &&
		(p.Delivery == "pull_request" || p.Delivery == "inherit" && p.Ticket != "required")
}

// Device reads have already passed assistantAccess, including the pairing,
// fingerprint and any workspace revocation. Enumeration alone is insufficient.
func (s *ownerServer) projectSummary(w http.ResponseWriter, r *http.Request, tx pgx.Tx, in assistantInput, owner uuid.UUID, op string, respond func(any)) {
	ctx, ws, p := r.Context(), s.store.Workspace, in.ProjectID
	if op != "project-summary" && (owner == uuid.Nil || in.RequestID == uuid.Nil) {
		w.WriteHeader(403)
		return
	}
	if op == "summaryAccess" {
		if in.SummaryRead == nil || in.DeviceID == uuid.Nil {
			w.WriteHeader(400)
			return
		}
		var revision int64
		err := tx.QueryRow(ctx, `UPDATE assistant_devices d SET summary_read=$4,summary_version=summary_version+1
   WHERE workspace_id=$1 AND project_id=$2 AND device_id=$3 AND revoked_at IS NULL AND summary_version=$5
    AND EXISTS(SELECT FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived)
   RETURNING summary_version`, ws, p, in.DeviceID, *in.SummaryRead, in.SummaryVersion).Scan(&revision)
		if err != nil {
			w.WriteHeader(409)
			return
		}
		respond(map[string]any{"summaryRead": *in.SummaryRead, "summaryVersion": revision})
		return
	}
	if op == "savePolicy" {
		policy := in.Policy
		if policy == nil || !policy.valid() {
			w.WriteHeader(400)
			return
		}
		var project uuid.UUID
		if tx.QueryRow(ctx, "SELECT id FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived FOR UPDATE", ws, p).Scan(&project) != nil {
			w.WriteHeader(403)
			return
		}
		var revision int64
		err := tx.QueryRow(ctx, `INSERT INTO project_collaboration_policies AS saved(workspace_id,project_id,revision,request_id,actor_id,ticket,delivery)
  SELECT $1,$2,$3::bigint+1,$4,$5,$6,$7 WHERE
  (SELECT coalesce(max(revision),0) FROM project_collaboration_policies WHERE workspace_id=$1 AND project_id=$2)=$3
  OR EXISTS(SELECT FROM project_collaboration_policies WHERE workspace_id=$1 AND project_id=$2 AND request_id=$4)
  ON CONFLICT(workspace_id,project_id,request_id) DO UPDATE SET request_id=excluded.request_id
  WHERE (saved.actor_id,saved.revision,saved.ticket,saved.delivery)=(excluded.actor_id,excluded.revision,excluded.ticket,excluded.delivery)
  RETURNING revision`, ws, p, policy.Revision, in.RequestID, owner, policy.Ticket, policy.Delivery).Scan(&revision)
		if err != nil {
			w.WriteHeader(409)
			return
		}
	}
	var value json.RawMessage
	err := tx.QueryRow(ctx, `SELECT jsonb_build_object('schema_version',1,'project_id',p.id,'name',p.name,
 'instruction_revision',coalesce((SELECT published FROM documents WHERE workspace_id=$1 AND project_id=p.id AND kind='instruction' AND NOT archived),0),
 'repository',CASE WHEN b.github_id IS NOT NULL THEN jsonb_build_object('provider','github','id',b.github_id,'full_name',b.full_name,'target',e.integration_branch,'binding_revision',b.revision) END,
 'policy',(SELECT jsonb_build_object('revision',revision,'ticket',ticket,'delivery',delivery)
 FROM project_collaboration_policies WHERE workspace_id=$1 AND project_id=p.id ORDER BY revision DESC LIMIT 1))
 FROM projects p LEFT JOIN effective_repositories e ON (e.workspace_id,e.project_id)=(p.workspace_id,p.id)
 LEFT JOIN repository_bindings b ON (b.workspace_id,b.project_id,b.revision)=(e.workspace_id,e.project_id,e.binding_revision)
 WHERE p.workspace_id=$1 AND p.id=$2 AND NOT p.archived AND ($3::boolean OR EXISTS(
 SELECT FROM assistant_devices WHERE workspace_id=$1 AND project_id=$2 AND device_id=$4 AND summary_read AND revoked_at IS NULL))`, ws, p, owner != uuid.Nil, in.DeviceID).Scan(&value)
	if err == pgx.ErrNoRows {
		w.WriteHeader(403)
		return
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	respond(value)
}
