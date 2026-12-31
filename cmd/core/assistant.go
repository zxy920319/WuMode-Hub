package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
	"net/http"
	"strings"
	"time"
)

const codexReviewModel = "Codex (OpenAI)"

func customModel(model string) bool { return strings.HasPrefix(model, "API · ") }

type assistantInput struct {
	DoctorVersion                                       int                  `json:"doctorVersion,omitempty"`
	Doctor                                              *doctorSummary       `json:"doctor,omitempty"`
	ContextMode                                         contextMode          `json:"context_mode,omitempty"`
	CleanBrief                                          string               `json:"clean_brief,omitempty"`
	ContextModes                                        map[string]string    `json:"context_modes,omitempty"`
	ContextProtocol                                     int                  `json:"context_protocol,omitempty"`
	ContextReceipt                                      *contextBinding      `json:"context_receipt,omitempty"`
	ContextReads                                        []string             `json:"context_reads,omitempty"`
	BudgetVersion                                       int                  `json:"budgetVersion,omitempty"`
	TokenBudget                                         *int64               `json:"tokenBudget,omitempty"`
	TransferClient                                      uuid.UUID            `json:"transferClient,omitzero"`
	Operation                                           string               `json:"operation,omitempty"`
	Handoff                                             []deviceCheck        `json:"handoff,omitempty"`
	AutomationVersion                                   int                  `json:"automationVersion,omitempty"`
	Automation                                          json.RawMessage      `json:"automation,omitempty"`
	DevelopmentAgents                                   []string             `json:"developmentAgents,omitempty"`
	SummaryRead                                         *bool                `json:"summaryRead,omitempty"`
	SummaryVersion                                      int64                `json:"summaryVersion,omitempty"`
	Policy                                              *collaborationPolicy `json:"policy,omitempty"`
	Control                                             string               `json:",omitempty"`
	Result                                              *developmentResult   `json:",omitempty"`
	Delivery                                            bool                 `json:",omitempty"`
	PermitProjectMerge                                  bool                 `json:"permitProjectMerge,omitempty"`
	Computer, Reply                                     string               `json:",omitempty"`
	Question                                            *developmentQuestion `json:",omitempty"`
	Dispatch, Execution, CodexThread                    uuid.UUID            `json:",omitzero"`
	Phase, Tests                                        string               `json:",omitempty"`
	Sequence                                            int64                `json:",omitempty"`
	Agent                                               string               `json:",omitempty"`
	TicketVersion                                       int64                `json:",omitempty"`
	Development                                         bool                 `json:",omitempty"`
	ConfirmDevelopment                                  bool                 `json:",omitempty"`
	ConfirmEndpoint                                     string
	ConfirmCodex                                        bool
	TicketID, SnapshotID, ReviewID                      uuid.UUID
	Report                                              json.RawMessage
	ProjectID, DeviceID, InstanceID, RequestID, LeaseID uuid.UUID
	Action, Fingerprint, Provider, Model                string
	Generation, Version                                 int64
	Ready                                               bool
	Capabilities                                        []string
}
type assistantDevice struct {
	ContextModes      map[string]string `json:"context_modes,omitempty"`
	BudgetVersion     int               `json:"budgetVersion,omitempty"`
	CanTransfer       bool              `json:"canTransfer"`
	SummaryRead       bool              `json:"summaryRead"`
	SummaryVersion    int64             `json:"summaryVersion"`
	DevelopmentAgents []string          `json:"developmentAgents"`
	CanDeliver        bool              `json:"canDeliver"`
	Computer          string            `json:"computer"`
	Workspace         bool              `json:"workspace"`
	Development       bool              `json:"development"`
	DeviceID          uuid.UUID         `json:"deviceId"`
	LeaseID           uuid.UUID         `json:"leaseId"`
	Model             string            `json:"model"`
	Available         bool              `json:"available"`
	Online            bool              `json:"online"`
	LastReport        *time.Time        `json:"lastReport,omitempty"`
}

const receiverAllowed = "(registration IS NULL OR EXISTS (SELECT FROM live_deck_projects l WHERE (l.workspace_id,l.device,l.project_id)=(assistant_devices.workspace_id,assistant_devices.registration,assistant_devices.project_id)))"
const assistantLive = "revoked_at IS NULL AND expires_at>clock_timestamp() AND model<>'' AND " + receiverAllowed

func (s *ownerServer) assistant(w http.ResponseWriter, r *http.Request, owner uuid.UUID) {
	var in assistantInput
	if r.Method != "POST" || !readLimited(w, r, &in, 262144) || (in.ProjectID == uuid.Nil && (owner == uuid.Nil || in.Action != "presence")) {
		w.WriteHeader(400)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	ctx := r.Context()
	tx, err := s.store.Pool.Begin(ctx)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer tx.Rollback(ctx)
	s.assistantOperation(w, r, tx, owner, in)
}
func (s *ownerServer) assistantOperation(w http.ResponseWriter, r *http.Request, tx pgx.Tx, owner uuid.UUID, in assistantInput) {
	ctx, ws := r.Context(), s.store.Workspace
	var err error
	p, d := in.ProjectID, in.DeviceID
	op := in.Action
	if !validAssistantContextFields(in, owner == uuid.Nil) {
		w.WriteHeader(400)
		return
	}
	native := owner == uuid.Nil
	respond := func(value any) {
		if tx.Commit(ctx) != nil {
			w.WriteHeader(503)
			return
		}
		if op == "unregister" {
			w.WriteHeader(204)
			return
		}
		json.NewEncoder(w).Encode(value)
	}
	const key = "workspace_id=$1 AND project_id=$2 AND device_id=$3"
	if !native && strings.HasPrefix(op, "doctor") {
		if r.URL.Path != "/owner/assistant" {
			w.WriteHeader(403)
			return
		}
		s.doctorEvent(w, r, tx, in, false, respond)
		return
	}
	if !native && op == "projectHealth" {
		s.projectHealth(w, r, tx, in, respond)
		return
	}
	if !native && (op == "project-summary" || op == "savePolicy" || op == "summaryAccess") {
		s.projectSummary(w, r, tx, in, owner, op, respond)
		return
	}
	if !native && op == "presence" {
		var rows json.RawMessage
		err = tx.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object(
   'project',p.id,'name',p.name,'device',d.device_id,'model',d.model,
   'needs', (SELECT coalesce(jsonb_agg(n.ticket_key ORDER BY a.updated_at),'[]') FROM assistant_dispatches a JOIN ticket_numbers n USING(workspace_id,project_id,ticket_id) JOIN executions e ON e.workspace_id=a.workspace_id AND e.project_id=a.project_id AND e.id=a.execution AND e.state='active' WHERE a.workspace_id=d.workspace_id AND a.project_id=d.project_id AND a.device_id=d.device_id AND a.state='claimed' AND a.phase IN ('needs_input','retryable','paused')),
   'online',coalesce(d.expires_at>clock_timestamp(),false)) ORDER BY p.name,d.device_id),'[]')
   FROM assistant_devices d JOIN projects p ON p.workspace_id=d.workspace_id AND p.id=d.project_id
   WHERE d.workspace_id=$1 AND d.revoked_at IS NULL AND NOT p.archived
   AND (d.registration IS NULL OR EXISTS (SELECT FROM live_deck_projects l WHERE (l.workspace_id,l.device,l.project_id)=(d.workspace_id,d.registration,d.project_id)))`, ws).Scan(&rows)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		respond(rows)
		return
	}
	if !native && op == "list" {
		list, e := db.QueryRows(ctx, tx, pgx.RowToStructByPos[assistantDevice], `SELECT CASE WHEN expires_at>clock_timestamp() THEN context_modes ELSE '{}'::jsonb END,budget_version,transfer_client IS NOT NULL,summary_read,summary_version,
 CASE WHEN development AND expires_at>clock_timestamp() THEN development_agents ELSE ARRAY[]::text[] END,
 can_deliver,COALESCE((SELECT COALESCE(NULLIF(m.label,''),NULLIF(d.label,''))
   FROM execution_devices d LEFT JOIN execution_devices m
     ON m.workspace_id=d.workspace_id AND m.id=d.managed_by AND m.revoked_at IS NULL
   WHERE d.workspace_id=assistant_devices.workspace_id AND d.id=assistant_devices.transfer_client
     AND d.revoked_at IS NULL),computer),
 workspace_root IS NOT NULL,coalesce(development AND expires_at>clock_timestamp(),false),
 device_id,coalesce(lease_id,$3),model,coalesce(`+assistantLive+`,false),
 coalesce(expires_at>clock_timestamp(),false),expires_at-interval '30 seconds'
 FROM assistant_devices WHERE workspace_id=$1 AND project_id=$2 AND revoked_at IS NULL AND `+receiverAllowed+` ORDER BY expires_at>clock_timestamp() DESC NULLS LAST,device_id`, ws, p, uuid.Nil)
		if e != nil {
			w.WriteHeader(503)
			return
		}
		respond(list)
		return
	}
	if !native && op == "transferDevelopment" {
		s.transferDevelopment(w, r, tx, in, owner, respond)
		return
	}
	if !native && (op == "develop" || op == "cancelDevelopment" || op == "answerDevelopment" || op == "controlDevelopment") {
		s.dispatch(w, r, tx, in, owner)
		return
	}
	if !native && op == "history" {
		s.assistantReviews(w, r, tx, in, op)
		return
	}
	if d == uuid.Nil || in.RequestID == uuid.Nil {
		w.WriteHeader(400)
		return
	}
	if native {
		op = strings.TrimPrefix(r.URL.Path, "/assistant/v1/")
		if in.InstanceID == uuid.Nil || len(r.Header.Values("Authorization")) != 1 || len(r.Cookies()) != 0 {
			w.WriteHeader(403)
			return
		}
		secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || len(secret) != 64 {
			w.WriteHeader(403)
			return
		}
		hash := sha256.Sum256([]byte(secret))
		if !assistantAccess(ctx, tx, ws, p, d, hash, op == "reconcile", op == "projects") {
			w.WriteHeader(403)
			return
		}
		if op == "automation" {
			var req a.Request
			if in.AutomationVersion != a.Protocol || len(in.Automation) > 64<<10 || a.Strict(in.Automation, &req) != nil {
				w.WriteHeader(400)
				return
			}
			call := db.DeviceCall{Workspace: ws, Project: p, Device: d, Instance: in.InstanceID, Lease: in.LeaseID, Generation: in.Generation, Key: in.RequestID, Action: req.Action, Request: req}
			reply, e := db.New(tx).DeviceStep(ctx, call)
			if e != nil {
				automationFailure(w, e)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			if tx.Commit(ctx) != nil {
				w.WriteHeader(503)
				return
			}
			if reply.QueuedNotice != uuid.Nil {
				_, _ = db.DeliverNotice(ctx, s.store.Pool, db.RunAccess{Workspace: ws, Project: p, Device: d, DeviceLease: in.LeaseID}, &call, reply.QueuedNotice, configuredNotice())
			} else if reply.Accepted && (reply.Status == "queued" || reply.Status == "uncertain" || reply.Status == "accepted") {
				_, _ = db.DeliverNotice(ctx, s.store.Pool, db.RunAccess{Workspace: ws, Project: p, Device: d, DeviceLease: in.LeaseID}, &call, req.Run, configuredNotice())
			}
			json.NewEncoder(w).Encode(reply)
			return
		}
		if op == "doctor" {
			s.doctorEvent(w, r, tx, in, true, respond)
			return
		}
		if op == "readiness" {
			s.receiveChecks(w, r, tx, in, respond)
			return
		}
		if op == "project-summary" {
			s.projectSummary(w, r, tx, in, owner, op, respond)
			return
		}
		if op == "projects" {
			var projects json.RawMessage
			// Only the original connection can discover projects. A legacy
			// device cannot opt itself in, even with a valid bearer.
			if err = tx.QueryRow(ctx, `SELECT coalesce(jsonb_agg(p.id ORDER BY p.id),'[]')
            FROM projects p JOIN assistant_devices a ON a.workspace_id=p.workspace_id
            LEFT JOIN assistant_devices b ON b.workspace_id=p.workspace_id AND b.project_id=p.id AND b.device_id=a.device_id
            WHERE a.workspace_id=$1 AND a.project_id=$2 AND a.device_id=$3 AND a.workspace_root=$2
            AND (a.registration IS NULL OR EXISTS(SELECT FROM live_deck_projects l WHERE (l.workspace_id,l.device,l.project_id)=(a.workspace_id,a.registration,p.id)))
            AND NOT p.archived AND (b.device_id IS NULL OR (b.workspace_root=$2 AND b.revoked_at IS NULL))`, ws, p, d).Scan(&projects); err != nil {
				w.WriteHeader(503)
				return
			}
			respond(projects)
			return
		}
		if op == "reserve" || op == "progress" || op == "dispatchStatus" {
			s.development(w, r, tx, in, op, respond)
			return
		}
		if op == "take" || op == "result" {
			s.assistantReviews(w, r, tx, in, op)
			return
		}
	} else if op == "review" {
		s.assistantReviews(w, r, tx, in, op)
		return
	} else if op == "pair" || op == "pairWorkspace" {
		fp, e := hex.DecodeString(in.Fingerprint)
		if e != nil || len(fp) != 32 {
			w.WriteHeader(400)
			return
		}
		_, err = tx.Exec(ctx, "INSERT INTO assistant_devices(workspace_id,project_id,device_id,fingerprint,approved_by,workspace_root) VALUES($1,$2,$3,$4,$5,CASE WHEN $6 THEN $2::uuid END) ON CONFLICT DO NOTHING", ws, p, d, fp, owner, op == "pairWorkspace")
		var ok bool
		if err != nil || tx.QueryRow(ctx, "SELECT fingerprint=$4 AND revoked_at IS NULL AND (workspace_root IS NOT NULL)=$5 FROM assistant_devices WHERE "+key+" FOR UPDATE", ws, p, d, fp, op == "pairWorkspace").Scan(&ok) != nil || !ok {
			w.WriteHeader(409)
			return
		}
	} else if op == "disconnect" {
		var root uuid.UUID
		if tx.QueryRow(ctx, "SELECT workspace_root FROM assistant_devices WHERE "+key, ws, p, d).Scan(&root) != nil {
			w.WriteHeader(409)
			return
		}
		if _, err = tx.Exec(ctx, "SELECT 1 FROM assistant_devices WHERE "+key+" FOR UPDATE", ws, root, d); err != nil {
			w.WriteHeader(503)
			return
		}
		if _, err = tx.Exec(ctx, "UPDATE assistant_devices SET revoked_at=coalesce(revoked_at,clock_timestamp()),model='' WHERE workspace_id=$1 AND workspace_root=$2 AND device_id=$3", ws, root, d); err != nil {
			w.WriteHeader(503)
			return
		}
	} else if op == "revoke" {
		if tag, e := tx.Exec(ctx, "UPDATE assistant_devices SET revoked_at=coalesce(revoked_at,clock_timestamp()),model='' WHERE "+key+" AND workspace_root IS DISTINCT FROM project_id", ws, p, d); e != nil || tag.RowsAffected() != 1 {
			w.WriteHeader(503)
			return
		}
	} else {
		w.WriteHeader(400)
		return
	}
	data, _ := json.Marshal(in)
	digest := sha256.Sum256(append([]byte(op), data...))
	var prior json.RawMessage
	var same bool
	err = tx.QueryRow(ctx, "SELECT digest=$5,response FROM assistant_events WHERE "+key+" AND request_id=$4", ws, p, d, in.RequestID, digest[:]).Scan(&same, &prior)
	if err == nil {
		if !same {
			w.WriteHeader(409)
			return
		}
		respond(prior)
		return
	}
	if err != pgx.ErrNoRows {
		w.WriteHeader(503)
		return
	}
	out := map[string]any{"ok": true}
	if native {
		var gen int64
		var active, matches bool
		err = tx.QueryRow(ctx, "SELECT generation,coalesce(expires_at>clock_timestamp(),false),coalesce(instance_id=$4,false) FROM assistant_devices WHERE "+key, ws, p, d, in.InstanceID).Scan(&gen, &active, &matches)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		switch op {
		case "reconcile":
			var pending json.RawMessage
			if tx.QueryRow(ctx, "SELECT coalesce(jsonb_agg(review_id),'[]') FROM assistant_reviews WHERE "+key+" AND taken_at IS NOT NULL AND report IS NULL AND NOT cancelled", ws, p, d).Scan(&pending) != nil {
				w.WriteHeader(503)
				return
			}
			out = map[string]any{"generation": gen, "pending": pending, "context_protocol": 1, "developmentVersion": 2, "budgetVersion": 1, "automationVersion": a.Protocol, "transferVersion": 1, "doctorVersion": 1}
		case "register", "renew", "unregister":
			if in.Generation != gen || (op == "register" && active && !matches) {
				w.WriteHeader(409)
				return
			}
			lease := in.LeaseID
			if op == "register" {
				gen++
				lease = uuid.New()
			}
			agents, ok := developmentAgents(in)
			if op == "unregister" {
				agents = []string{}
			}
			validProvider := (in.Provider == "local" && in.Model != codexReviewModel && !customModel(in.Model)) || (in.Provider == "codex" && (!in.Ready || in.Model == codexReviewModel)) || (in.Provider == "api" && (!in.Ready || customModel(in.Model)))
			automated := in.Ready && in.Provider == "local" && a.Supports(in.AutomationVersion, in.Capabilities) && len(in.Capabilities) == 2 && in.Capabilities[0] == "ticket.review"
			if op != "unregister" && (!validProvider || !ok || len(in.Model) > 160 || (in.Ready && (strings.TrimSpace(in.Model) == "" || (!automated && len(in.Capabilities) != 1) || in.Capabilities[0] != "ticket.review"))) {
				w.WriteHeader(400)
				return
			}
			if !in.Ready || op == "unregister" {
				in.Model = ""
			}
			provider := ""
			if automated && op != "unregister" {
				provider = "local"
			}
			if op == "unregister" || in.ContextModes == nil {
				in.ContextModes = map[string]string{}
			}
			if !validContextModes(in, agents) {
				w.WriteHeader(400)
				return
			}
			tag, e := tx.Exec(ctx, "UPDATE assistant_devices SET context_modes=$17,budget_version=$16,transfer_client=nullif($15::uuid,'00000000-0000-0000-0000-000000000000'),automation_provider=$14,generation=$4,instance_id=$5,lease_id=$6,expires_at=CASE WHEN $7 THEN NULL ELSE clock_timestamp()+interval '30 seconds' END,model=$8,development=$10,computer=left($11::text,64),can_deliver=$12,development_agents=$13 WHERE "+key+" AND ($9 OR (instance_id=$5 AND lease_id=$6 AND expires_at>clock_timestamp()))", ws, p, d, gen, in.InstanceID, lease, op == "unregister", in.Model, op == "register", len(agents) > 0, in.Computer, in.Delivery && len(agents) > 0, agents, provider, in.TransferClient, in.BudgetVersion, in.ContextModes)
			if e != nil || tag.RowsAffected() != 1 {
				w.WriteHeader(409)
				return
			}
			out = map[string]any{"generation": gen, "leaseId": lease, "ttlSeconds": 30}
			if in.DoctorVersion == 1 && op != "unregister" {
				out["doctorVersion"] = 1
			}
		default:
			w.WriteHeader(404)
			return
		}
	}
	_, err = tx.Exec(ctx, "INSERT INTO assistant_events(workspace_id,project_id,device_id,request_id,operation,digest,response) VALUES($1,$2,$3,$4,$5,$6,$7)", ws, p, d, in.RequestID, op, digest[:], out)
	if err != nil {
		w.WriteHeader(409)
		return
	}
	if native && (op == "register" || op == "renew") {
		if in.DoctorVersion == 1 {
			if offer := s.doctorOffer(ctx, tx, p, d, in.InstanceID); offer != nil {
				out["doctor"] = offer
			}
		}
		var grant *monitorGrant
		if s.monitor != nil {
			grant = signMonitor(ws, d, s.monitor.address, s.monitor.Topic, s.monitor.host, s.monitor.key)
		} else {
			grant = monitorForDevice(ws, d, r.Host)
		}
		if grant != nil {
			w.Header().Set("Cache-Control", "no-store")
			out["hostMonitor"] = grant
		}
	}
	respond(out)
}

// Lock the root before a child so disconnect serializes with admission.
func assistantAccess(ctx context.Context, tx pgx.Tx, ws, p, d uuid.UUID, hash [32]byte, create, discovery bool) bool {
	var root, owner uuid.UUID
	var fp []byte
	var registration *uuid.UUID
	err := tx.QueryRow(ctx, `SELECT project_id,approved_by,fingerprint,registration FROM assistant_devices
 WHERE workspace_id=$1 AND device_id=$2 AND project_id=workspace_root AND revoked_at IS NULL AND fingerprint=$3 FOR UPDATE`, ws, d, hash[:]).Scan(&root, &owner, &fp, &registration)
	if err == pgx.ErrNoRows {
		if discovery {
			return false
		}
		return tx.QueryRow(ctx, `SELECT fingerprint FROM assistant_devices WHERE workspace_id=$1 AND project_id=$2 AND device_id=$3 AND revoked_at IS NULL AND workspace_root IS NULL FOR UPDATE`, ws, p, d).Scan(&fp) == nil && subtle.ConstantTimeCompare(fp, hash[:]) == 1
	}
	if err != nil {
		return false
	}
	if registration != nil && !deckAllowed(ctx, tx, ws, d, p, discovery) {
		return false
	}
	if discovery {
		return root == p
	}
	if create && root != p {
		var nonce [32]byte
		rand.Read(nonce[:])
		if _, err = tx.Exec(ctx, `INSERT INTO assistant_devices(workspace_id,project_id,device_id,approved_by,fingerprint,workspace_root,registration)
    SELECT workspace_id,id,$3,$4,$5,$6,$7 FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived ON CONFLICT DO NOTHING`, ws, p, d, owner, nonce[:], root, registration); err != nil {
			return false
		}
	}
	var live bool
	return tx.QueryRow(ctx, `SELECT NOT p.archived FROM assistant_devices a JOIN projects p ON p.workspace_id=a.workspace_id AND p.id=a.project_id
 WHERE a.workspace_id=$1 AND a.project_id=$2 AND a.device_id=$3 AND a.workspace_root=$4 AND a.revoked_at IS NULL FOR UPDATE OF a`, ws, p, d, root).Scan(&live) == nil && live
}
