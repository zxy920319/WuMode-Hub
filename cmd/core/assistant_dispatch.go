package main

import (
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"net/http"
	"slices"
	"strings"
)

type developmentResult struct {
	Checkpoint *developmentCheckpoint `json:"checkpoint,omitempty"`
	Summary    string                 `json:"summary"`
	Changes    string                 `json:"changes"`
	Commit     string                 `json:"commit"`
	PR         string                 `json:"pr"`
	Stage      string                 `json:"stage"`
}
type developmentQuestion struct {
	Text        string   `json:"text"`
	Options     []string `json:"options,omitempty"`
	Recommended string   `json:"recommended,omitempty"`
	Context     string   `json:"context,omitempty"`
}

func (q *developmentQuestion) valid() bool {
	if q == nil || strings.TrimSpace(q.Text) == "" || len(q.Text) > 900 || len(q.Context) > 900 || len(q.Options) > 5 {
		return false
	}
	found := q.Recommended == ""
	for _, s := range q.Options {
		if strings.TrimSpace(s) == "" || len(s) > 400 {
			return false
		}
		found = found || q.Recommended == s
	}
	return found
}

// A dispatch is permission to request one specific revision, never an execution.
// A future consumer must recheck the same conditions before claiming work.
func codeDelivery(raw string) bool {
	var req db.Requirements
	return json.Unmarshal([]byte(raw), &req) == nil && req.Ticket.Type == "code"
}
func developmentReady(raw string) bool {
	var req db.Requirements
	return json.Unmarshal([]byte(raw), &req) == nil && req.Ready != nil && *req.Ready && req.Leaf &&
		(req.Ticket.Type == "general" || req.Ticket.Type == "code") && len(req.Ticket.Definition.Acceptance) > 0
}

// The authenticated workspace owner may intervene on a delegated dispatch.
// An interactive Agent can only manage its own requests. Preserve requested_by
// and attribute subsequent interventions to the actual caller in events.
const dispatchAuthority = `(requested_by=$5 OR EXISTS (
 SELECT FROM actors WHERE workspace_id=$1 AND id=$5 AND role='owner' AND NOT disabled))`

func (s *ownerServer) dispatch(w http.ResponseWriter, r *http.Request, tx pgx.Tx, in assistantInput, actor uuid.UUID) {
	ctx := r.Context()
	ws, p, t := s.store.Workspace, in.ProjectID, in.TicketID
	fail := func(reason string) {
		w.WriteHeader(409)
		json.NewEncoder(w).Encode(map[string]string{"reason": reason})
	}
	done := func(state string) {
		if tx.Commit(ctx) != nil {
			w.WriteHeader(503)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"requestId": in.RequestID, "state": state})
	}
	if in.TokenBudget != nil && (*in.TokenBudget < 0 || *in.TokenBudget > 1_000_000_000_000 ||
		!(in.Action == "develop" && in.Agent == "codex" || in.Action == "controlDevelopment" && in.Control == "resume")) {
		w.WriteHeader(400)
		return
	}
	if t == uuid.Nil || in.RequestID == uuid.Nil || actor == uuid.Nil {
		w.WriteHeader(400)
		return
	}
	if in.Action == "controlDevelopment" {
		if in.Control == "removeBudget" {
			// Removing the source cap is a separate owner decision. Never wake
			// the original device or implicitly authorize a handoff.
			if in.Sequence < 1 || in.Execution == uuid.Nil || in.Reply != "" || !in.ConfirmDevelopment {
				w.WriteHeader(400)
				return
			}
			tag, err := tx.Exec(ctx, `UPDATE assistant_dispatches a SET token_budget=0,
 events=events||jsonb_build_array(jsonb_build_object('actor',$5::uuid,'action','removeBudget','tokenBudget',0,'at',clock_timestamp()))
 WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3 AND request_id=$4 AND seq=$6 AND execution=$7
 AND state='claimed' AND phase IN ('paused','retryable','needs_input') AND control='' AND transfer IS NULL AND token_budget>0
 AND EXISTS(SELECT FROM actors WHERE workspace_id=$1 AND id=$5 AND role='owner' AND NOT disabled)
 AND EXISTS(SELECT FROM executions WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3 AND id=$7 AND state='active' AND snapshot_id=a.snapshot_id)`, ws, p, t, in.RequestID, actor, in.Sequence, in.Execution)
			if err != nil || tag.RowsAffected() != 1 {
				fail("changed")
				return
			}
			done(in.Control)
			return
		}
		note := strings.TrimSpace(in.Reply)
		if in.Sequence < 1 || (in.Control != "pause" && in.Control != "stop" && in.Control != "resume" && in.Control != "note") || (in.Control == "note") != (note != "") || len(note) > 4000 {
			w.WriteHeader(400)
			return
		}
		current, err := db.New(tx).LiveContext(ctx, db.RemoteContextParams{WorkspaceID: ws, ProjectID: p, ID: t})
		if err != nil {
			fail("changed")
			return
		}
		tag, err := tx.Exec(ctx, `UPDATE assistant_dispatches a SET transfer=NULL,
        token_budget=coalesce($10::bigint,token_budget), control=CASE WHEN $7='resume' THEN control ELSE $7 END, note=CASE WHEN $7='resume' THEN note ELSE $8 END,
        phase=CASE WHEN $7='resume' THEN 'resuming' WHEN $7='stop' AND phase IN ('paused','retryable','waiting','needs_input') THEN 'stopped' ELSE phase END,
        state=CASE WHEN $7='stop' AND phase IN ('paused','retryable','waiting','needs_input') THEN 'reported' ELSE state END,
        events=events||jsonb_build_array(jsonb_build_object('actor',$5::uuid,'action',$7::text,'text',$8::text,'tokenBudget',$10::bigint,'at',clock_timestamp())),
        updated_at=clock_timestamp()
        WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3 AND request_id=$4 AND `+dispatchAuthority+` AND seq=$6 AND state='claimed'
          AND (control='' OR ($7='stop' AND control IN ('pause','note')) OR ($7='resume' AND control='note'))
          AND (($7='resume' AND phase IN ('paused','retryable')) OR ($7 IN ('note','pause','stop') AND phase='running') OR ($7='stop' AND phase IN ('paused','retryable','waiting','needs_input')))
          AND ($7='stop' OR snapshot_id=$9)
          AND ($10::bigint IS NULL OR (a.agent='codex' AND a.token_budget>0 AND ($10=0 OR $10>=a.token_budget)
           AND EXISTS(SELECT FROM actors WHERE workspace_id=$1 AND id=$5 AND role='owner' AND NOT disabled)))
          AND EXISTS(SELECT FROM assistant_devices d WHERE d.workspace_id=$1 AND d.project_id=$2 AND d.device_id=a.device_id AND d.revoked_at IS NULL AND ($7 IN ('pause','stop') OR ((a.token_budget=0 OR d.budget_version=1) AND (a.context_binding IS NULL OR d.context_modes->>(a.context_binding->>'key')=a.context_binding->>'version') AND d.development AND d.expires_at>clock_timestamp() AND a.agent=ANY(d.development_agents) AND (NOT a.delivery OR d.can_deliver))))`, ws, p, t, in.RequestID, actor, in.Sequence, in.Control, note, current.SnapshotID, in.TokenBudget)
		if err != nil || tag.RowsAffected() != 1 {
			fail("changed")
			return
		}
		done(in.Control)
		return
	}
	if in.Action == "answerDevelopment" {
		current, err := db.New(tx).LiveContext(ctx, db.RemoteContextParams{WorkspaceID: ws, ProjectID: p, ID: t})
		if err != nil {
			fail("changed")
			return
		}
		reply := strings.TrimSpace(in.Reply)
		if reply == "" || len(reply) > 4096 || in.Sequence <= 0 {
			w.WriteHeader(400)
			return
		}
		tag, err := tx.Exec(ctx, `UPDATE assistant_dispatches a SET transfer=NULL,phase='answered',reply=$7,events=events||jsonb_build_array(jsonb_build_object('actor',$5::uuid,'action','answer','question',question->>'text','text',$7::text,'at',clock_timestamp())),updated_at=clock_timestamp()
 WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3 AND request_id=$4 AND `+dispatchAuthority+` AND seq=$6 AND snapshot_id=$8 AND state='claimed' AND phase='needs_input' AND reply IS NULL
 AND EXISTS(SELECT FROM executions e WHERE e.workspace_id=$1 AND e.project_id=$2 AND e.ticket_id=$3 AND e.id=a.execution AND e.snapshot_id=a.snapshot_id AND e.state='active')
 AND EXISTS(SELECT FROM assistant_devices d WHERE d.workspace_id=$1 AND d.project_id=$2 AND d.device_id=a.device_id AND d.revoked_at IS NULL AND (a.token_budget=0 OR d.budget_version=1) AND (a.context_binding IS NULL OR d.context_modes->>(a.context_binding->>'key')=a.context_binding->>'version') AND d.development AND d.expires_at>clock_timestamp() AND a.agent=ANY(d.development_agents) AND (NOT a.delivery OR d.can_deliver))`, ws, p, t, in.RequestID, actor, in.Sequence, reply, current.SnapshotID)
		if err != nil || tag.RowsAffected() != 1 {
			fail("changed")
			return
		}
		done("answered")
		return
	}
	if in.Action == "cancelDevelopment" {
		tag, err := tx.Exec(ctx, `UPDATE assistant_dispatches SET state='cancelled',events=CASE WHEN state='cancelled' THEN events ELSE events||jsonb_build_array(jsonb_build_object('actor',$5::uuid,'action','cancel','at',clock_timestamp())) END WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3 AND request_id=$4 AND `+dispatchAuthority+` AND state IN ('queued','cancelled')`, ws, p, t, in.RequestID, actor)
		if err != nil || tag.RowsAffected() != 1 {
			fail("changed")
			return
		}
		done("cancelled")
		return
	}
	if !in.ConfirmDevelopment || (in.Agent != "codex" && in.Agent != "dsh" && in.Agent != "agy" && in.Agent != "grok" && in.Agent != "codebuddy") || in.LeaseID == uuid.Nil || in.DeviceID == uuid.Nil || in.SnapshotID == uuid.Nil {
		w.WriteHeader(400)
		return
	}
	// This only permits applying a separately confirmed local policy. Legacy
	// dispatches and API clients never inherit permission from saved delivery.
	if in.PermitProjectMerge {
		var owner bool
		if !in.Delivery || tx.QueryRow(ctx, "SELECT role='owner' AND NOT disabled FROM actors WHERE workspace_id=$1 AND id=$2", ws, actor).Scan(&owner) != nil || !owner {
			w.WriteHeader(400)
			return
		}
	}
	var online bool
	var modes map[string]string
	err := tx.QueryRow(ctx, `SELECT development AND (coalesce($7::bigint,0)=0 OR budget_version=1) AND $6=ANY(development_agents) AND (NOT $5::boolean OR can_deliver) AND revoked_at IS NULL AND expires_at>clock_timestamp() AND lease_id=$4,context_modes FROM assistant_devices WHERE workspace_id=$1 AND project_id=$2 AND device_id=$3 FOR UPDATE`, ws, p, in.DeviceID, in.LeaseID, in.Delivery, in.Agent, in.TokenBudget).Scan(&online, &modes)
	if err != nil || !online {
		fail("offline")
		return
	}
	var version int64
	err = tx.QueryRow(ctx, `SELECT row_version FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id=$3 AND session_id IS NULL AND state='todo' AND EXISTS(SELECT FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived) FOR UPDATE`, ws, p, t).Scan(&version)
	if err != nil || version != in.TicketVersion {
		fail("changed")
		return
	}
	current, err := db.New(tx).LiveContext(ctx, db.RemoteContextParams{WorkspaceID: ws, ProjectID: p, ID: t})
	if err != nil || current.SnapshotID != in.SnapshotID {
		fail("changed")
		return
	}
	binding, _, err := buildContext(in.ContextMode, "develop", in.Agent, "", modes, p, t, current)
	if err != nil {
		contextError(w)
		return
	}
	if in.Delivery && !codeDelivery(current.CanonicalJson) {
		fail("blocked")
		return
	}
	if !developmentReady(current.CanonicalJson) {
		fail("blocked")
		return
	}
	_, err = tx.Exec(ctx, `UPDATE assistant_dispatches a SET state='expired' WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3 AND state='queued' AND (expires_at<=clock_timestamp() OR snapshot_id<>$4 OR ticket_version<>$5 OR NOT EXISTS(SELECT FROM assistant_devices d WHERE d.workspace_id=$1 AND d.project_id=$2 AND d.device_id=a.device_id AND d.lease_id=a.lease_id AND a.agent=ANY(d.development_agents) AND (a.context_binding IS NULL OR d.context_modes->>(a.context_binding->>'key')=a.context_binding->>'version') AND d.development AND d.revoked_at IS NULL AND d.expires_at>clock_timestamp()))`, ws, p, t, in.SnapshotID, version)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	var state string
	err = tx.QueryRow(ctx, `INSERT INTO assistant_dispatches AS a(request_id,workspace_id,project_id,ticket_id,device_id,lease_id,snapshot_id,ticket_version,requested_by,agent,delivery,token_budget,context_binding,events)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$11,$10,coalesce($13::bigint,0),$14,
 CASE WHEN $12::boolean THEN jsonb_build_array(jsonb_build_object('actor',$9::uuid,'action','permitProjectMerge','at',clock_timestamp())) ELSE '[]'::jsonb END
 FROM assistant_devices WHERE workspace_id=$2 AND project_id=$3 AND device_id=$5 AND lease_id=$6 AND expires_at>clock_timestamp() AND development AND revoked_at IS NULL
 ON CONFLICT(request_id) DO UPDATE SET request_id=a.request_id
 WHERE (a.workspace_id,a.project_id,a.ticket_id,a.device_id,a.lease_id,a.snapshot_id,a.ticket_version,a.requested_by,a.delivery) = ($2,$3,$4,$5,$6,$7,$8,$9,$10)
 AND a.context_binding IS NOT DISTINCT FROM $14 AND a.agent=$11 AND a.token_budget=coalesce($13::bigint,0) AND (a.events @> '[{"action":"permitProjectMerge"}]')=$12
	RETURNING state`, in.RequestID, ws, p, t, in.DeviceID, in.LeaseID, in.SnapshotID, version, actor, in.Delivery, in.Agent, in.PermitProjectMerge, in.TokenBudget, binding).Scan(&state)
	if err != nil {
		fail("duplicate")
		return
	}
	done(state)
}

// The device credential only reserves a dispatch. WuMode claim/start remains
// mandatory and uses the separately authorized execution identity.
func (s *ownerServer) development(w http.ResponseWriter, r *http.Request, tx pgx.Tx, in assistantInput, op string, finish func(any)) {
	ctx := r.Context()
	ws, p, d := s.store.Workspace, in.ProjectID, in.DeviceID
	var valid, canDeliver, canBudget bool
	var allowed []string
	var modes map[string]string
	if tx.QueryRow(ctx, `SELECT development AND revoked_at IS NULL AND instance_id=$4 AND generation=$5 AND lease_id=$6 AND expires_at>clock_timestamp(), development_agents,can_deliver,budget_version=1,context_modes FROM assistant_devices WHERE workspace_id=$1 AND project_id=$2 AND device_id=$3 FOR UPDATE`, ws, p, d, in.InstanceID, in.Generation, in.LeaseID).Scan(&valid, &allowed, &canDeliver, &canBudget, &modes) != nil || !valid {
		w.WriteHeader(409)
		return
	}
	if op == "reserve" {
		if offer, err := developmentTransferOffer(ctx, tx, ws, in); err == nil {
			finish(offer)
			return
		} else if err != pgx.ErrNoRows {
			w.WriteHeader(503)
			return
		}
		// Reoffer until the same computer acknowledges the saved checkpoint.
		var resume map[string]json.RawMessage
		var bound *contextBinding
		var t, id, snap uuid.UUID
		errResume := tx.QueryRow(ctx, `SELECT jsonb_build_object('ticket',ticket_id,'request',request_id,'snapshot',snapshot_id,'version',ticket_version,'sequence',seq,'reply',reply,'delivery',delivery,'agent',agent,'tokenBudget',token_budget),context_binding,ticket_id,snapshot_id
 FROM assistant_dispatches a WHERE workspace_id=$1 AND project_id=$2 AND device_id=$3 AND state='claimed' AND agent=ANY($4::text[]) AND (NOT delivery OR $5) AND (token_budget=0 OR $6)
 AND (context_binding IS NULL OR ($7=1 AND $8::jsonb->>(context_binding->>'key')=context_binding->>'version'))
 AND (phase IN ('answered','resuming') OR (phase='waiting' AND updated_at<=clock_timestamp()-interval '30 seconds'))
 AND ((phase='resuming' AND execution IS NULL) OR EXISTS(SELECT FROM executions e WHERE e.workspace_id=$1 AND e.project_id=$2 AND e.ticket_id=a.ticket_id AND e.id=a.execution AND e.snapshot_id=a.snapshot_id AND e.state='active'))
 ORDER BY updated_at LIMIT 1 FOR UPDATE`, ws, p, d, allowed, canDeliver, canBudget, in.ContextProtocol, modes).Scan(&resume, &bound, &t, &snap)
		if errResume == nil {
			if bound != nil {
				current, e := db.New(tx).LiveContext(ctx, db.RemoteContextParams{WorkspaceID: ws, ProjectID: p, ID: t})
				if e != nil || current.SnapshotID != snap {
					contextError(w)
					return
				}
				checked, material, e := buildContext(bound.Mode, "develop", "codex", "", modes, p, t, current)
				if e != nil || !matchesContext(checked, bound) {
					contextError(w)
					return
				}
				resume["context_binding"], _ = json.Marshal(bound)
				resume["material"], _ = json.Marshal(material)
			}
			finish(resume)
			return
		}
		if errResume != pgx.ErrNoRows {
			w.WriteHeader(503)
			return
		}

		var version int64
		var delivery, permitProjectMerge bool
		var agent string
		var budget int64
		err := tx.QueryRow(ctx, `SELECT ticket_id,request_id,snapshot_id,ticket_version,delivery,agent,token_budget,context_binding,events @> '[{"action":"permitProjectMerge"}]' FROM assistant_dispatches WHERE workspace_id=$1 AND project_id=$2 AND device_id=$3 AND lease_id=$4 AND expires_at>clock_timestamp() AND state='queued' AND agent=ANY($5::text[]) AND (NOT delivery OR $6) AND (token_budget=0 OR $7) AND (context_binding IS NULL OR ($8=1 AND $9::jsonb->>(context_binding->>'key')=context_binding->>'version')) ORDER BY created_at LIMIT 1 FOR UPDATE`, ws, p, d, in.LeaseID, allowed, canDeliver, canBudget, in.ContextProtocol, modes).Scan(&t, &id, &snap, &version, &delivery, &agent, &budget, &bound, &permitProjectMerge)
		if err == pgx.ErrNoRows {
			finish(map[string]bool{"idle": true})
			return
		}
		if err != nil {
			w.WriteHeader(503)
			return
		}
		current, err := db.New(tx).LiveContext(ctx, db.RemoteContextParams{WorkspaceID: ws, ProjectID: p, ID: t})
		if err != nil || current.SnapshotID != snap || current.RowVersion != version || current.State != "todo" || !developmentReady(current.CanonicalJson) {
			w.WriteHeader(409)
			return
		}
		tag, err := tx.Exec(ctx, `UPDATE assistant_dispatches SET state='claimed',phase='reserved',updated_at=clock_timestamp() WHERE request_id=$1 AND expires_at>clock_timestamp() AND EXISTS(SELECT FROM ticket_work WHERE workspace_id=$2 AND project_id=$3 AND id=$4 AND session_id IS NULL AND row_version=$5)`, id, ws, p, t, version)
		if err != nil || tag.RowsAffected() != 1 {
			w.WriteHeader(409)
			return
		}
		offer := map[string]any{"request": id, "ticket": t, "snapshot": snap, "version": version, "delivery": delivery, "agent": agent, "tokenBudget": budget, "permitProjectMerge": permitProjectMerge}
		if bound != nil {
			checked, material, e := buildContext(bound.Mode, "develop", agent, "", modes, p, t, current)
			if e != nil || !matchesContext(checked, bound) {
				contextError(w)
				return
			}
			offer["context_binding"], offer["material"] = bound, material
		}
		finish(offer)
		return
	}
	if op == "progress" {
		if in.ContextReads != nil {
			if in.ContextReceipt == nil || in.ContextReceipt.Mode != "native" || len(in.ContextReads) > 5 {
				w.WriteHeader(400)
				return
			}
			for i, key := range in.ContextReads {
				if !slices.Contains([]string{"ticket", "instruction", "specs", "ancestors", "dependencies"}, key) || slices.Contains(in.ContextReads[:i], key) {
					w.WriteHeader(400)
					return
				}
			}
		}
		if in.Result != nil && in.Result.Checkpoint != nil && !in.Result.Checkpoint.valid(in) {
			w.WriteHeader(400)
			return
		}
		if v := in.Result; v != nil && (len(v.Summary) > 1600 || len(v.Changes) > 4096 || len(v.Commit) > 40 || len(v.PR) > 512 || len(v.Stage) > 100) {
			w.WriteHeader(400)
			return
		}
		if (in.Phase == "needs_input" && !in.Question.valid()) || (in.Phase != "needs_input" && in.Question != nil) {
			w.WriteHeader(400)
			return
		}
		if in.Phase != "paused" && in.Phase != "retryable" && in.Phase != "publishing" && in.Phase != "needs_input" && in.Phase != "waiting" && in.Phase != "running" && in.Phase != "review" && in.Phase != "failed" && in.Phase != "stopped" && in.Phase != "unknown" || in.Tests != "passed" && in.Tests != "failed" && in.Tests != "unverified" || in.Sequence <= 0 {
			w.WriteHeader(400)
			return
		}
		if in.Phase == "needs_input" || in.Phase == "waiting" || in.Phase == "paused" || in.Phase == "retryable" || in.Phase == "review" || in.Phase == "stopped" || in.Phase == "failed" {
			// A failed destination preflight must not stop or reassign the
			// original task. A committed transfer no longer matches this offer.
			if in.Execution == uuid.Nil && in.Sequence == 1 && (in.Phase == "failed" || in.Phase == "retryable") {
				tag, err := tx.Exec(ctx, `UPDATE assistant_dispatches SET transfer=NULL,
 events=events||jsonb_build_array(jsonb_build_object('action','transferFailed','text',$3::uuid,'at',clock_timestamp()))
 WHERE workspace_id=$1 AND project_id=$2 AND state='claimed' AND transfer->>'device'=$3::uuid::text
 AND transfer->>'lease'=$4::uuid::text AND transfer->>'id'=$5::uuid::text AND transfer ? 'key'`, ws, p, d, in.LeaseID, in.Dispatch)
				if err != nil {
					w.WriteHeader(503)
					return
				}
				if tag.RowsAffected() == 1 {
					finish(map[string]bool{"ok": true, "declined": true})
					return
				}
			}
			var recorded bool
			if tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM assistant_dispatches WHERE workspace_id=$1 AND project_id=$2 AND device_id=$3 AND request_id=$4 AND seq=$5 AND execution IS NOT DISTINCT FROM nullif($6::uuid,'00000000-0000-0000-0000-000000000000'::uuid) AND phase=$7 AND question IS NOT DISTINCT FROM $8::jsonb)`, ws, p, d, in.Dispatch, in.Sequence, in.Execution, in.Phase, in.Question).Scan(&recorded) == nil && recorded {
				finish(map[string]bool{"ok": true})
				return
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE assistant_dispatches a SET context_reads=coalesce($19::text[],context_reads),context_effective=context_effective OR $16::jsonb IS NOT NULL,result=coalesce($13::jsonb,a.result-'checkpoint'),control=CASE WHEN $6 IN ('paused','stopped') OR $14='ack' THEN '' ELSE control END,note=CASE WHEN $14='ack' OR $6='stopped' THEN '' ELSE note END,codex_thread=coalesce(a.codex_thread,nullif($12::uuid,$10)),lease_id=$5,question=$11,reply=NULL,phase=$6,seq=$7,tests=$8,execution=nullif($9::uuid,$10),updated_at=clock_timestamp(),
 state=CASE WHEN $6 IN ('review','failed','stopped') THEN 'reported' ELSE 'claimed' END
 WHERE workspace_id=$1 AND project_id=$2 AND device_id=$3 AND request_id=$4 AND state='claimed' AND seq<$7
 AND (($16::jsonb IS NULL AND (context_binding IS NULL OR $6 NOT IN ('review','publishing'))) OR ($9::uuid<>$10::uuid AND context_binding=$16))
 AND (context_binding IS NULL OR ($17=1 AND $18::jsonb->>(context_binding->>'key')=context_binding->>'version') OR $6 IN ('stopped','failed','unknown'))
 AND (control='' OR (control='pause' AND $6 IN ('running','paused')) OR (control='stop' AND $6 IN ('running','stopped')) OR (control='note' AND $6 IN ('running','retryable') AND ($14<>'ack' OR note=$15)))
 AND phase NOT IN ('needs_input','paused','retryable') AND ((phase NOT IN ('answered','waiting','resuming') AND (lease_id=$5 OR (phase IN ('running','publishing','reserved') AND $6 IN ('needs_input','waiting','paused','retryable','review','stopped','failed') AND seq=$7-1)))
 OR (phase IN ('answered','waiting','resuming') AND seq=$7-1 AND $6 IN ('running','failed','retryable') AND (phase IN ('answered','resuming') OR updated_at<=clock_timestamp()-interval '30 seconds')))
 AND (execution IS NULL OR execution=$9) AND ($12::uuid=$10::uuid OR ($9::uuid<>$10::uuid AND (codex_thread IS NULL OR codex_thread=$12)))
 AND (($9=$10 AND $6 IN ('failed','unknown','retryable','running','stopped') AND $8='unverified') OR EXISTS(SELECT FROM executions e WHERE e.workspace_id=$1 AND e.project_id=$2 AND e.ticket_id=a.ticket_id AND e.id=$9 AND e.snapshot_id=a.snapshot_id AND e.state='active'))`, ws, p, d, in.Dispatch, in.LeaseID, in.Phase, in.Sequence, in.Tests, in.Execution, uuid.Nil, in.Question, in.CodexThread, in.Result, in.Control, in.Reply, in.ContextReceipt, in.ContextProtocol, modes, in.ContextReads)
		if err != nil || tag.RowsAffected() != 1 {
			w.WriteHeader(409)
			return
		}
		var command json.RawMessage
		if tx.QueryRow(ctx, `SELECT jsonb_build_object('ok',true,'control',control,'note',note) FROM assistant_dispatches WHERE request_id=$1`, in.Dispatch).Scan(&command) != nil {
			w.WriteHeader(503)
			return
		}
		finish(command)
		return
	}
	var status json.RawMessage
	if tx.QueryRow(ctx, `SELECT jsonb_build_object('context_binding',context_binding,'context_effective',context_effective,'phase',phase,'control',control,'note',note,'sequence',seq,'execution',execution,'currentLease',lease_id=$5) FROM assistant_dispatches WHERE workspace_id=$1 AND project_id=$2 AND device_id=$3 AND request_id=$4`, ws, p, d, in.Dispatch, in.LeaseID).Scan(&status) != nil {
		w.WriteHeader(404)
		return
	}
	finish(status)
}
