package main

import (
	"bytes"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"net/http"
	"strings"
)

func validAssistantReport(raw json.RawMessage) bool {
	// A map alone accepts duplicate (including escaped) keys with last-write wins.
	if !json.Valid(raw) {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return false
	}
	data := make(map[string][]string, 5)
	for dec.More() {
		tok, err := dec.Token()
		key, ok := tok.(string)
		if err != nil || !ok || len(data) >= 5 {
			return false
		}
		if _, seen := data[key]; seen {
			return false
		}
		var entries []string
		if dec.Decode(&entries) != nil || entries == nil {
			return false
		}
		data[key] = entries
	}
	if len(data) != 5 || len(data["evidence"]) == 0 {
		return false
	}
	for _, k := range []string{"evidence", "issues", "impact", "suggestions", "unverified"} {
		if data[k] == nil || len(data[k]) > 20 {
			return false
		}
		for _, v := range data[k] {
			if strings.TrimSpace(v) == "" || len([]rune(v)) > 1500 {
				return false
			}
		}
	}
	return true
}
func (s *ownerServer) assistantReviews(w http.ResponseWriter, r *http.Request, tx pgx.Tx, in assistantInput, op string) {
	ctx, ws := r.Context(), s.store.Workspace
	p, d, id := in.ProjectID, in.DeviceID, in.TicketID
	q := db.New(tx)
	finish := func(data any) {
		if tx.Commit(ctx) != nil {
			w.WriteHeader(503)
			return
		}
		json.NewEncoder(w).Encode(data)
	}
	const key = "workspace_id=$1 AND project_id=$2 AND device_id=$3"
	var model string
	var modes map[string]string
	var bound *contextBinding
	var brief string
	if op != "history" {
		sql := "SELECT model,context_modes FROM assistant_devices WHERE " + key + " AND " + assistantLive + " AND lease_id=$4"
		args := []any{ws, p, d, in.LeaseID}
		if op != "review" {
			sql += " AND instance_id=$5 AND generation=$6"
			args = append(args, in.InstanceID, in.Generation)
		}
		if tx.QueryRow(ctx, sql+" FOR UPDATE", args...).Scan(&model, &modes) != nil {
			w.WriteHeader(409)
			return
		}
	}
	// Stale local-only clients cannot silently request a cloud review.
	if op == "review" && ((model == codexReviewModel) != in.ConfirmCodex || (customModel(model) && in.ConfirmEndpoint != model) || (!customModel(model) && in.ConfirmEndpoint != "")) {
		w.WriteHeader(409)
		return
	}
	var snapshot, review uuid.UUID
	if op == "result" {
		if !validAssistantReport(in.Report) {
			w.WriteHeader(400)
			return
		}
		// Resolve the original immutable scope, even for older senders that only
		// echo the review ID. Never attribute a stale result to the live ticket.
		err := tx.QueryRow(ctx, "SELECT ticket_id,snapshot_id,context_binding FROM assistant_reviews WHERE "+key+" AND review_id=$4 AND lease_id=$5 AND model=$6 AND taken_at IS NOT NULL AND NOT cancelled FOR UPDATE", ws, p, d, in.ReviewID, in.LeaseID, model).Scan(&id, &snapshot, &bound)
		if err != nil || (in.SnapshotID != uuid.Nil && in.SnapshotID != snapshot) || (in.TicketID != uuid.Nil && in.TicketID != id) {
			w.WriteHeader(409)
			return
		}
	}
	if op == "take" {
		err := tx.QueryRow(ctx, "SELECT ticket_id,snapshot_id,review_id,context_binding,clean_brief FROM assistant_reviews WHERE "+key+" AND lease_id=$4 AND model=$5 AND taken_at IS NULL AND NOT cancelled AND (context_binding IS NULL OR ($6=1 AND $7::jsonb->>(context_binding->>'key')=context_binding->>'version')) ORDER BY created_at LIMIT 1 FOR UPDATE", ws, p, d, in.LeaseID, model, in.ContextProtocol, modes).Scan(&id, &snapshot, &review, &bound, &brief)
		if err == pgx.ErrNoRows {
			finish(map[string]bool{"idle": true})
			return
		}
		if err != nil {
			w.WriteHeader(503)
			return
		}
	}
	if !bound.live(in, modes) {
		contextError(w)
		return
	}
	var visible bool
	if tx.QueryRow(ctx, "SELECT true FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id=$3 FOR SHARE", ws, p, id).Scan(&visible) != nil {
		w.WriteHeader(404)
		return
	}
	current, err := q.LiveContext(ctx, db.RemoteContextParams{WorkspaceID: ws, ProjectID: p, ID: id})
	if err != nil {
		w.WriteHeader(409)
		return
	}
	tool := "local"
	if model == codexReviewModel {
		tool = "codex"
	} else if customModel(model) {
		tool = "api"
	}
	switch op {
	case "result":
		if !matchesContext(bound, in.ContextReceipt) || !validContextReads(bound, in.ContextReads) {
			contextError(w)
			return
		}
		if current.SnapshotID != snapshot {
			w.WriteHeader(409)
			return
		}
		tag, err := tx.Exec(ctx, "UPDATE assistant_reviews SET report=$5,context_reads=$6,completed_at=coalesce(completed_at,clock_timestamp()) WHERE "+key+" AND review_id=$4 AND (report IS NULL OR (report=$5 AND context_reads IS NOT DISTINCT FROM $6))", ws, p, d, in.ReviewID, in.Report, in.ContextReads)
		if err != nil || tag.RowsAffected() != 1 {
			w.WriteHeader(409)
			return
		}
		finish(map[string]bool{"ok": true})
	case "history":
		var rows json.RawMessage
		err = tx.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object('reviewId',review_id,'context_binding',a.context_binding,'context_reads',a.context_reads,'effective_mode',CASE WHEN report IS NOT NULL THEN a.context_binding->>'mode' END,'deviceId',a.device_id,'model',a.model,'version',snapshot_id,'generatedAt',completed_at,'report',report,'state',CASE WHEN report IS NOT NULL THEN 'done' WHEN cancelled THEN 'stale' WHEN revoked_at IS NOT NULL OR expires_at IS NULL OR expires_at<=clock_timestamp() OR a.lease_id<>d.lease_id OR d.model<>a.model OR (a.context_binding IS NOT NULL AND d.context_modes->>(a.context_binding->>'key') IS DISTINCT FROM a.context_binding->>'version') OR (a.context_binding IS NOT NULL AND taken_at<clock_timestamp()-interval '3 minutes') THEN 'unknown' WHEN taken_at IS NULL THEN 'queued' ELSE 'running' END) ORDER BY created_at DESC),'[]') FROM assistant_reviews a JOIN assistant_devices d USING(workspace_id,project_id,device_id) WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3`, ws, p, id).Scan(&rows)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		var dispatch json.RawMessage
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT jsonb_build_object('id',a.request_id,'context_reads',a.context_reads,'context_binding',a.context_binding,'effective_mode',CASE WHEN a.context_effective THEN a.context_binding->>'mode' END,'snapshot',a.snapshot_id,'tokenBudget',a.token_budget,'device',a.device_id,'agent',a.agent,'tests',a.tests,'execution',a.execution,'codexThread',a.codex_thread,'sequence',a.seq,'question',a.question,'result',a.result,'events',a.events,'control',a.control,'updated',a.updated_at,'delivery',a.delivery,'transferring',CASE WHEN a.state='claimed' AND (a.transfer->>'until')::timestamptz>clock_timestamp() THEN a.transfer->>'device' END,'state',
 CASE WHEN $6='done' THEN 'done' WHEN a.phase IN ('needs_input','answered','waiting','paused','retryable','resuming') AND (d.revoked_at IS NOT NULL OR a.snapshot_id<>$4) THEN 'unknown' WHEN a.phase IN ('needs_input','answered','waiting','paused','retryable','resuming') THEN a.phase WHEN a.state='claimed' AND (a.updated_at<clock_timestamp()-interval '60 seconds' OR d.lease_id IS DISTINCT FROM a.lease_id OR d.expires_at<=clock_timestamp() OR d.revoked_at IS NOT NULL) THEN 'unknown' WHEN a.phase<>'' THEN a.phase WHEN a.state='queued' AND (a.expires_at<=clock_timestamp() OR a.snapshot_id<>$4 OR a.ticket_version<>$5 OR NOT d.development OR d.revoked_at IS NOT NULL OR d.expires_at IS NULL OR d.expires_at<=clock_timestamp() OR d.lease_id IS DISTINCT FROM a.lease_id OR (a.context_binding IS NOT NULL AND d.context_modes->>(a.context_binding->>'key') IS DISTINCT FROM a.context_binding->>'version')) THEN 'expired' ELSE a.state END)
 FROM assistant_dispatches a JOIN assistant_devices d USING(workspace_id,project_id,device_id) WHERE a.workspace_id=$1 AND a.project_id=$2 AND a.ticket_id=$3 ORDER BY a.created_at DESC LIMIT 1),'null')`, ws, p, id, current.SnapshotID, current.RowVersion, current.State).Scan(&dispatch); err != nil {
			w.WriteHeader(503)
			return
		}
		finish(map[string]any{"version": current.SnapshotID, "reviews": rows, "ticketVersion": current.RowVersion, "dispatch": dispatch, "code": codeDelivery(current.CanonicalJson), "ready": current.State == "todo" && developmentReady(current.CanonicalJson)})
	case "review":
		if current.SnapshotID != in.SnapshotID {
			w.WriteHeader(409)
			return
		}
		binding, _, err := buildContext(in.ContextMode, "review", tool, in.CleanBrief, modes, p, id, current)
		if err != nil {
			contextError(w)
			return
		}
		// Only unclaimed work on a superseded lease may be replaced.
		_, err = tx.Exec(ctx, `UPDATE assistant_reviews SET cancelled=true WHERE workspace_id=$1 AND project_id=$2 AND device_id=$3 AND ticket_id=$4 AND taken_at IS NULL AND (lease_id<>$5 OR model<>$6 OR (context_binding IS NOT NULL AND $7::jsonb->>(context_binding->>'key') IS DISTINCT FROM context_binding->>'version'))`, ws, p, d, id, in.LeaseID, model, modes)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		_, err = tx.Exec(ctx, `INSERT INTO assistant_reviews(workspace_id,project_id,device_id,ticket_id,snapshot_id,lease_id,model,review_id,context_binding,clean_brief) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT DO NOTHING`, ws, p, d, id, in.SnapshotID, in.LeaseID, model, in.RequestID, binding, in.CleanBrief)
		if err != nil || tx.QueryRow(ctx, "SELECT review_id FROM assistant_reviews WHERE "+key+" AND ticket_id=$4 AND snapshot_id=$5 AND lease_id=$6 AND review_id=$7 AND context_binding IS NOT DISTINCT FROM $8 AND clean_brief=$9 AND model=$10", ws, p, d, id, in.SnapshotID, in.LeaseID, in.RequestID, binding, in.CleanBrief, model).Scan(&review) != nil {
			w.WriteHeader(409)
			return
		}
		finish(map[string]any{"reviewId": review})
	case "take":
		var data struct{ Ticket, Instruction, Specs json.RawMessage }
		if snapshot != current.SnapshotID || json.Unmarshal([]byte(current.CanonicalJson), &data) != nil || data.Ticket == nil {
			_, err = tx.Exec(ctx, "UPDATE assistant_reviews SET cancelled=true WHERE review_id=$1", review)
			if err != nil || tx.Commit(ctx) != nil {
				w.WriteHeader(503)
				return
			}
			w.WriteHeader(409)
			return
		}
		_, err = tx.Exec(ctx, "UPDATE assistant_reviews SET taken_at=clock_timestamp() WHERE review_id=$1", review)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		if bound != nil {
			checked, material, e := buildContext(bound.Mode, "review", tool, brief, modes, p, id, current)
			if e != nil || !matchesContext(checked, bound) {
				contextError(w)
				return
			}
			finish(map[string]any{"reviewId": review, "version": snapshot, "context_binding": bound, "material": material})
			return
		}
		if model == codexReviewModel || customModel(model) {
			// Explicitly whitelist Ticket fields; never forward publications or other context.
			var source reviewFields
			if json.Unmarshal(data.Ticket, &source) != nil {
				w.WriteHeader(409)
				return
			}

			finish(map[string]any{"reviewId": review, "version": snapshot, "snapshot": map[string]any{"Ticket": source}})
			return
		}
		finish(map[string]any{"reviewId": review, "version": snapshot, "snapshot": data})
	default:
		w.WriteHeader(400)
	}
}
