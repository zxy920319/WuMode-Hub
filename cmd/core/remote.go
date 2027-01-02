package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/githubapp"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/compat"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	"github.com/zxy920319/WuMode-Hub/internal/core/fulfillment"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"net/http"
	"strconv"
	"strings"
)

const ticketKeySQL = "SELECT ticket_key FROM ticket_numbers WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3"
const resolveTicketSQL = `SELECT t.id FROM ticket_numbers n JOIN ticket_work t
 ON (t.workspace_id,t.project_id,t.id)=(n.workspace_id,n.project_id,n.ticket_id)
 WHERE n.workspace_id=$1 AND n.project_id=$2 AND n.ticket_key=$3`

var remoteScopes = map[string]authority.Scope{
	"context-facts": authority.Read,
	"files":         authority.PlanWrite, "manage": authority.PlanWrite,
	"history": authority.Read, "resume-check": authority.Read, "overview": authority.Read,
	"status": authority.Read, "evidence": authority.Read, "context": authority.Read,
	"claim": authority.Claim, "start": authority.ExecutionStart, "report": authority.ExecutionReport,
	"block": authority.ExecutionReport, "resume": authority.ExecutionStart, "ack": authority.ExecutionStart,
	"handoff": authority.ExecutionStart, "retarget": authority.PlanWrite, "complete": authority.ExecutionComplete,
}

// The catalog and the request handler must resolve the same entry scope.
func entryScope(action, kind string) authority.Scope {
	scope := remoteScopes[action]
	if action == "files" && fileRead(kind) {
		scope = authority.Read
	}
	if action == "manage" {
		if _, ok := ticketReads[kind]; ok {
			return authority.Read
		}
		switch kind {
		case "activity_observe":
			scope = authority.ExecutionReport
		case "document_sources", "foundations", "milestone_baseline_read", "requirement_view", "activity_snapshot", "memory_read", "capabilities":
			scope = authority.Read
		case "force_close_preview", "force_close", "continue_work_preview", "continue_work":
			scope = authority.ProjectManage
		case "milestone_candidate", "milestone_delivery", "milestone_integrate":
			scope = authority.ExecutionComplete
		case "delivery":
			scope = authority.ExecutionReport
		case "change_log", "labels", "delivery_status", "idea_portable", "idea_evidence", "idea_sources", "idea_export", "idea_search", "idea_get", "idea_version", "idea_links", "idea_history", "idea_brief":
			scope = authority.Read
		case "vault_status", "vault_history", "vault_pair", "vault_dispatch", "vault_control":
			scope = authority.VaultManage
		case "calendar", "occurrences":
			scope = authority.CalendarRead
		case "move_occurrence", "complete_occurrence", "skip_occurrence", "create_entry", "edit_entry", "cancel_entry", "create_reminder", "edit_reminder", "cancel_reminder":
			scope = authority.CalendarWrite
		case "request_access":
			scope = authority.Read
		case "create_project":
			scope = authority.ProjectCreate
		case "foundation_draft", "foundation_patch", "set_labels", "edit_project", "archive_project", "restore_project":
			scope = authority.ProjectManage
		case "publish_spec":
			scope = authority.SpecPublish
		case "publish_instruction":
			scope = authority.InstructionPublish
		}
	}
	return scope
}

func (s *ownerServer) remote(w http.ResponseWriter, r *http.Request) {
	w.Header().Set(compat.VersionHeader, remote.Version)
	if !compat.SingleHeader(r, compat.VersionHeader, remote.Version) {
		w.WriteHeader(426)
		return
	}
	action := strings.TrimPrefix(r.URL.Path, remote.Prefix)
	if action == "origin-proof" {
		s.proveOrigin(w, r)
		return
	}
	if action == "sync-access" || action == "connect" || action == "memory-check" || action == "vault-check" {
		var input struct {
			Native, Device, Project uuid.UUID
			ReceiptVersion          int
			Acknowledge             uuid.UUID
			Path, Branch            string
		}
		raw := r.Header.Get("Authorization")
		if r.Method != "POST" || len(r.Header.Values("Cookie")) != 0 || !single(r, "Authorization", raw) || !strings.HasPrefix(raw, "Bearer ") || !readBody(w, r, &input) {
			w.WriteHeader(400)
			return
		}
		g := db.Grants{Owners: s.store, Keys: s.keys}
		token := strings.TrimPrefix(raw, "Bearer ")
		if action != "sync-access" && action != "connect" && (input.ReceiptVersion != 0 || input.Acknowledge != uuid.Nil) {
			w.WriteHeader(400)
			return
		}
		if action == "sync-access" {
			if input.ReceiptVersion != 1 || input.Native == uuid.Nil {
				w.WriteHeader(400)
				return
			}
			b, err := g.PickupBusinessAccess(r.Context(), token, input.Device, input.Project, input.Native, input.Acknowledge)
			if err != nil {
				if errors.Is(err, db.ErrGrant) || errors.Is(err, pgx.ErrNoRows) {
					w.WriteHeader(403)
				} else {
					w.WriteHeader(503)
				}
				return
			}
			vaultJSON(w, b)
			return
		}
		// Product relocation probes never invoke sync, acknowledge events,
		// alter presence or release any product data.
		if action == "vault-check" {
			if input.Project == uuid.Nil || input.Device == uuid.Nil || input.Native != uuid.Nil || input.Path != "" || input.Branch != "" || len(token) != 43 {
				w.WriteHeader(400)
				return
			}
			err := pgx.BeginFunc(r.Context(), s.store.Pool, func(tx pgx.Tx) error {
				var paired bool
				if err := tx.QueryRow(r.Context(), "SELECT true FROM vault_pairs WHERE workspace_id=$1 AND device=$2 AND token_hash=$3 AND NOT revoked FOR SHARE", s.store.Workspace, input.Device, vaultHash(token)).Scan(&paired); err != nil {
					return err
				}
				linked, err := db.New(tx).VaultConsent(r.Context(), s.store.Workspace, input.Device, &input.Project)
				if err != nil {
					return err
				}
				if !linked {
					return db.ErrGrant
				}
				return nil
			})
			if err != nil {
				if errors.Is(err, db.ErrGrant) || errors.Is(err, pgx.ErrNoRows) {
					w.WriteHeader(403)
				} else {
					w.WriteHeader(503)
				}
				return
			}
			vaultJSON(w, map[string]string{"scope": "vault:manage"})
			return
		}
		if action == "memory-check" {
			if err := g.CheckMemory(r.Context(), input.Device, input.Project, token); err != nil {
				w.WriteHeader(403)
				return
			}
			vaultJSON(w, map[string]string{"scope": "memory:read"})
			return
		}
		if input.ReceiptVersion != 1 || input.Native == uuid.Nil || input.Project != uuid.Nil || input.Device != uuid.Nil {
			w.WriteHeader(400)
			return
		}
		if input.Acknowledge != uuid.Nil {
			if input.Path != "" || input.Branch != "" {
				w.WriteHeader(400)
				return
			}
			err := g.ConfirmConnection(r.Context(), token, input.Native, input.Acknowledge)
			if errors.Is(err, db.ErrPickupClosed) || errors.Is(err, db.ErrGrant) {
				w.WriteHeader(410)
				return
			}
			if err != nil {
				w.WriteHeader(503)
				return
			}
			vaultJSON(w, map[string]bool{"confirmed": true})
			return
		}
		// The initial device grant needs a session row, not a local checkout.
		if input.Path == "" && input.Branch == "" {
			input.Path, input.Branch = "wumode://unbound", "unbound"
		}
		bundle, err := g.Connect(r.Context(), token, input.Native, input.Path, input.Branch)
		if errors.Is(err, db.ErrPickupClosed) {
			w.WriteHeader(410)
			return
		}
		if errors.Is(err, pgx.ErrNoRows) {
			w.WriteHeader(404)
			return
		}
		if errors.Is(err, db.ErrGrant) {
			w.WriteHeader(400)
			return
		}
		if err != nil {
			w.WriteHeader(503)
			return
		}
		vaultJSON(w, bundle)
		return
	}
	_, ok := remoteScopes[action]
	if r.Method != "POST" || !ok {
		w.WriteHeader(404)
		return
	}
	raw := r.Header.Get("Authorization")
	if len(r.Header.Values("Cookie")) > 0 || !single(r, "Authorization", raw) || !strings.HasPrefix(raw, "Bearer ") {
		w.WriteHeader(401)
		return
	}
	var in remote.Request
	limit := remote.RequestLimit(action)
	if r.ContentLength > limit {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	if !readLimited(w, r, &in, limit) || in.Project == uuid.Nil || in.Native == "" || action != "files" && action != "resume-check" && action != "status" && action != "overview" && action != "manage" && action != "history" && in.Ticket == uuid.Nil && in.TicketKey == "" {
		w.WriteHeader(400)
		return
	}
	scope := entryScope(action, in.Kind)
	ctx := r.Context()
	g := db.Grants{Owners: s.store, Keys: s.keys}
	workspace := s.store.Workspace
	op := authority.Operation{WorkspaceID: workspace.String(), ProjectID: in.Project.String(), Scope: scope}
	if scope == authority.ProjectCreate {
		op.ProjectID = ""
	}
	id, decision, err := g.AuthorizeNative(ctx, strings.TrimPrefix(raw, "Bearer "), op, in.Native)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	switch decision {
	case authority.Allowed:
	case authority.Unauthenticated, authority.TokenRevoked:
		if action == "status" || action == "manage" && in.Kind == "capabilities" {
			code := "unauthorized"
			if decision == authority.TokenRevoked {
				code = "credential_inactive"
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(401)
			_ = json.NewEncoder(w).Encode(map[string]string{"machine_code": code})
			return
		}
		w.WriteHeader(401)
		return
	case authority.NotFound:
		w.WriteHeader(404)
		return
	default:
		w.WriteHeader(403)
		return
	}
	if id.BoundProjectID != in.Project.String() {
		w.WriteHeader(404)
		return
	}
	if action == "manage" && in.Kind == "archive_project" && s.app != nil && in.Project == s.app.project {
		w.WriteHeader(409)
		return
	}
	q := db.New(s.store.Pool)
	sid := uuid.MustParse(id.SessionID)
	session, err := q.GetSession(ctx, db.GetSessionParams{WorkspaceID: workspace, ProjectID: in.Project, ID: sid})
	if err != nil {
		w.WriteHeader(503)
		return
	}
	if session.NativeID != in.Native || session.EndedAt.Valid || session.ActorID.String() != id.ActorID {
		w.WriteHeader(403)
		return
	}
	scopes := id.ProjectScopes[id.BoundProjectID]
	canContinue := id.Shared && scopes[authority.Claim] && scopes[authority.ExecutionStart]
	continuing := action == "start" && (in.Kind == "continue_blocked" || in.Kind == "continue_active")
	if continuing && !canContinue {
		w.WriteHeader(403)
		return
	}
	checkScopes := func(ctx context.Context, q *db.Queries, first authority.Scope, extra ...authority.Scope) error {
		required := op
		required.Scope = first
		return g.RecheckRemoteWrite(ctx, q, strings.TrimPrefix(raw, "Bearer "), required, id.Grant, in.Project, sid, extra...)
	}
	out := remote.Response{Session: sid, Device: session.DeviceID, CodexDevice: id.Shared}
	checkBusiness := func(ctx context.Context, q *db.Queries) (bool, error) {
		if err := checkScopes(ctx, q, scope); err != nil {
			return false, err
		}
		return q.HasBusinessAccess(ctx, workspace, out.Device, session.ActorID, id.Grant)
	}
	if action == "manage" && (in.Kind == "business" || in.Kind == "waza" || in.Kind == "combo") {
		guard := func(ctx context.Context, q *db.Queries) error {
			ok, err := checkBusiness(ctx, q)
			if err == nil && !ok {
				return pgx.ErrNoRows
			}
			return err
		}
		if in.Kind == "business" {
			s.business(w, r, in, out, session.ActorID, guard)
		} else {
			s.agentPrompts(w, r, in, out, session.ActorID, guard)
		}
		return
	}
	if action == "manage" && (in.Kind == "memory_work" || in.Kind == "memory_read") {
		var cmd memoryCommand
		if !decodeWork(in.Task, &cmd) || cmd.Project != uuid.Nil {
			w.WriteHeader(400)
			return
		}
		if cmd.Scope == "personal" {
			cmd.Scope = ""
		} else {
			cmd.Project = in.Project
		}
		s.memoryWork(w, r, cmd, workCaller{grant: id.Grant, actor: session.ActorID, session: sid, device: session.DeviceID, project: in.Project, mayWrite: scopes[authority.PlanWrite], readOnly: in.Kind == "memory_read", recheck: func(q *db.Queries) error {
			var extra []authority.Scope
			if spaceAction(cmd.Action) {
				extra = []authority.Scope{authority.ProjectManage, authority.PlanWrite}
			}
			if err := checkScopes(ctx, q, scope, extra...); err != nil {
				return err
			}
			return q.CheckMemorySession(ctx, workspace, session.DeviceID, in.Project, id.Grant)
		}}, &out)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if action == "manage" && in.Kind == "capabilities" {
		ops, valid := capabilitySelection(in.Task)
		if in.Ticket != uuid.Nil || in.Object != uuid.Nil || in.TicketKey != "" || !valid {
			w.WriteHeader(400)
			return
		}
		s.capabilities(w, r, id, in.Project, out, ops)
		return
	}
	if action == "manage" && in.Kind == "automation" {
		if !scopes[authority.Read] || !scopes[authority.PlanWrite] {
			w.WriteHeader(403)
			return
		}
		s.callerAutomation(w, r, in, out, session.ActorID, id.Grant, func(ctx context.Context, q *db.Queries) error {
			return checkScopes(ctx, q, authority.Read, authority.PlanWrite)
		})
		return
	}
	if action == "manage" && (in.Kind == "activity_observe" || in.Kind == "activity_snapshot") {
		s.remoteActivity(w, r, in, out, id.Grant, func(q *db.Queries) error {
			return checkScopes(ctx, q, scope)
		})
		return
	}
	if action == "files" {
		s.files(w, r, in, session.ActorID, out, func(ctx context.Context, q *db.Queries) error {
			return checkScopes(ctx, q, scope)
		})
		return
	}
	if in.TicketKey != "" {
		if in.Ticket != uuid.Nil || in.Object != uuid.Nil || (action != "context" && action != "history" && action != "evidence") {
			w.WriteHeader(400)
			return
		}
		out.TicketKey = strings.ToUpper(strings.TrimSpace(in.TicketKey))
		err = s.store.Pool.QueryRow(ctx, resolveTicketSQL, workspace, in.Project, out.TicketKey).Scan(&in.Ticket)
		if err == pgx.ErrNoRows {
			w.WriteHeader(404)
			return
		}
		if err != nil {
			w.WriteHeader(503)
			return
		}
		if action == "history" {
			in.Object = in.Ticket
			out.Ticket = &in.Ticket
		}
	}
	// Callers handle operation-specific denials and conflicts before encoding.
	replyRead := func(err error) {
		if err != nil {
			w.WriteHeader(503)
			return
		}
		_ = json.NewEncoder(w).Encode(out)
	}
	if action == "manage" && in.Kind == "document_sources" {
		s.documentSources(w, r, in, db.MemoryIdentity{Project: in.Project, Device: session.DeviceID, Grant: id.Grant}, func() (bool, bool, bool) {
			if checkScopes(ctx, q, authority.Read) != nil {
				return false, false, false
			}
			return q.CheckMemorySession(ctx, workspace, session.DeviceID, in.Project, id.Grant) == nil, scopes[authority.ProjectManage] && checkScopes(ctx, q, authority.ProjectManage) == nil, true
		}, &out)
		return
	}
	if action == "manage" && (in.Kind == "idea_evidence" || in.Kind == "idea_sources" || in.Kind == "idea_search") {
		switch in.Kind {
		case "idea_evidence":
			w.Header().Set("Cache-Control", "private, no-store")
			out.Context, err = q.IdeaEvidence(ctx, workspace, in)
		case "idea_sources":
			out.Context, err = q.IdeaSources(ctx, workspace, in)
		case "idea_search":
			out.Context, err = q.SearchIdeas(ctx, workspace, in.Task, in.Offset)
		}
		if errors.Is(err, db.ErrInvalidCommand) {
			w.WriteHeader(400)
			return
		}
		replyRead(err)
		return
	}
	if action == "manage" && (in.Kind == "idea_portable" || in.Kind == "idea_export" || in.Kind == "idea_links" || in.Kind == "idea_get" || in.Kind == "idea_version" || in.Kind == "idea_history" || in.Kind == "idea_brief") {
		out.Context, out.Version, err = q.IdeaDetails(ctx, workspace, in)
		if errors.Is(err, pgx.ErrNoRows) {
			w.WriteHeader(404)
			return
		}
		out.ContentVersion = out.Version
		replyRead(err)
		return
	}
	if action == "manage" && (in.Kind == "foundation_draft" || in.Kind == "foundation_patch") {
		s.remoteDraft(w, r, in, out, func(q *db.Queries) error {
			return checkScopes(ctx, q, authority.ProjectManage, authority.Read)
		})
		return
	}
	if action == "manage" && in.Kind == "foundations" {
		w.Header().Set("Cache-Control", "private, no-store")
		if in.Key != uuid.Nil || len(in.Task) != 0 || in.Version != 0 || in.Summary != "" {
			w.WriteHeader(400)
			return
		}
		allowed := func() bool {
			return q.CheckMemorySession(ctx, workspace, session.DeviceID, in.Project, id.Grant) == nil
		}
		source, shared := s.foundationSources(ctx, db.MemoryIdentity{Project: in.Project, Device: session.DeviceID, Grant: id.Grant}, allowed)
		if in.Ticket == uuid.Nil {
			out.Context, err = q.ProjectFoundations(ctx, workspace, in.Project, in.Object, uuid.Nil, source, shared)
		} else {
			err = pgx.BeginTxFunc(ctx, s.store.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
				var readErr error
				out.Context, readErr = db.New(tx).ProjectFoundations(ctx, workspace, in.Project, in.Object, in.Ticket, source, shared)
				return readErr
			})
		}
		if shared != nil && shared.Status == "verified" && (!allowed() || !s.currentCharter(ctx, shared)) {
			w.WriteHeader(409)
			return
		}
		if errors.Is(err, pgx.ErrNoRows) {
			w.WriteHeader(404)
			return
		}
		replyRead(err)
		return
	}
	if action == "manage" && in.Kind == "requirement_view" {
		out.Context, out.Version, err = q.RequirementView(ctx, workspace, in.Project, in.Object, false)
		if errors.Is(err, pgx.ErrNoRows) {
			w.WriteHeader(404)
			return
		}
		replyRead(err)
		return
	}
	if action == "manage" && in.Kind == "labels" {
		out.Context, out.Version, err = q.LabelCatalog(ctx, workspace, in.Project)
		replyRead(err)
		return
	}
	if action == "manage" && in.Kind == "change_log" {
		page, err := s.changeLog(ctx, in)
		if errors.Is(err, db.ErrInvalidCommand) {
			w.WriteHeader(400)
			return
		}
		if err != nil {
			w.WriteHeader(503)
			return
		}
		out.Context, err = json.Marshal(page)
		replyRead(err)
		return
	}
	if read, ok := ticketReads[in.Kind]; action == "manage" && ok {
		w.Header().Set("Cache-Control", "private, no-store")
		if in.Ticket == uuid.Nil || in.Key != uuid.Nil || len(in.Task) != 0 {
			w.WriteHeader(400)
			return
		}
		target := db.RemoteContextParams{WorkspaceID: workspace, ProjectID: in.Project, ID: in.Ticket}
		e := pgx.BeginTxFunc(ctx, s.store.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
			var err error
			out.Context, out.Version, err = read(ctx, db.New(tx), ticketQuery{target, session, in})
			return err
		})
		if errors.Is(e, pgx.ErrNoRows) {
			w.WriteHeader(404)
			return
		}
		replyRead(e)
		return
	}
	if action == "manage" && in.Kind == "milestone_baseline_read" {
		out.Context, out.Version, err = q.ReadMilestoneBaseline(ctx, workspace, in.Project, in.Object)
		if errors.Is(err, pgx.ErrNoRows) {
			w.WriteHeader(404)
			return
		}
		replyRead(err)
		return
	}
	if action == "manage" && in.Kind == "delivery_status" {
		ledger, e := q.DeliveryView(ctx, workspace, in.Project)
		if e != nil {
			w.WriteHeader(503)
			return
		}
		out.Context, err = json.Marshal(ledger)
		out.Version = ledger.Revision
		replyRead(err)
		return
	}
	if action == "manage" && (in.Kind == "vault_status" || in.Kind == "vault_history") {
		w.Header().Set("Cache-Control", "private, no-store")
		if in.Kind == "vault_history" && (in.Ticket == uuid.Nil || len(in.Task) != 0 || in.Key != uuid.Nil) {
			w.WriteHeader(400)
			return
		}
		// Hold live grant and session locks through the read. A concurrent
		// revocation must not turn a business caller into a legacy caller.
		err = pgx.BeginFunc(ctx, s.store.Pool, func(tx pgx.Tx) error {
			q := db.New(tx)
			business, err := checkBusiness(ctx, q)
			if err != nil {
				return err
			}
			if in.Kind == "vault_history" && !business {
				return db.ErrGrant
			}
			out.Context, err = q.VaultStatus(ctx, workspace, in.Project, sid, id.Grant, out.Device, in.Ticket, in.Object, business)
			return err
		})
		if errors.Is(err, db.ErrGrant) || errors.Is(err, pgx.ErrNoRows) || errors.Is(err, authority.ErrUnknownCredential) {
			w.WriteHeader(403)
			return
		}
		replyRead(err)
		return
	}
	if action == "manage" && scope == authority.CalendarRead {
		if in.Kind == "occurrences" {
			out.Context, err = db.ProjectOccurrences(ctx, s.store.Pool, workspace, in)
			if errors.Is(err, db.ErrInvalidCommand) {
				w.WriteHeader(400)
				return
			}
			if errors.Is(err, pgx.ErrNoRows) {
				w.WriteHeader(404)
				return
			}
		} else {
			out.Context, err = q.ProjectCalendar(ctx, workspace, in.Project, in.Object, s.messengerRunning.Load())
		}
		replyRead(err)
		return
	}
	if action == "history" {
		if in.Kind == "" && (in.HistoryPage == "tickets" || in.HistoryPage == "verify" || in.HistoryPage == "brief") {
			if !uniqueBusinessJSON(in.Task) {
				w.WriteHeader(400)
				return
			}
			auth, err := json.Marshal([]any{session.ActorID, session.DeviceID, id.Grant, scopes, id.WorkspaceScopes})
			if err != nil {
				replyRead(err)
				return
			}
			out.Context, err = q.TicketHistory(ctx, workspace, sid, in, &s.ticketViews, auth)
			if errors.Is(err, db.ErrHistoryPage) {
				w.WriteHeader(400)
				return
			}
			replyRead(err)
			return
		}
		if in.Kind != "" || in.Ticket != uuid.Nil && in.Object != in.Ticket || in.HistoryPage != "events" && in.HistoryPage != "export" && len(in.Task) > 0 {
			w.WriteHeader(400)
			return
		}
		if in.HistoryPage == "events" {
			if !uniqueBusinessJSON(in.Task) {
				w.WriteHeader(400)
				return
			}
			out.Context, err = q.HistoryEvents(ctx, workspace, sid, in)
			if errors.Is(err, db.ErrHistoryPage) {
				w.WriteHeader(400)
				return
			}
		} else if in.HistoryPage == "" && in.BeforeRevision == 0 && in.ExactRevision == 0 && in.AfterSession == nil {
			if in.Object == uuid.Nil {
				out.Context, err = q.HistoryProject(ctx, workspace, in.Project)
			} else {
				out.Context, err = q.ProjectHistory(ctx, workspace, in.Project, sid, in.Object)
			}
		} else if in.HistoryPage == "export" && in.Object == uuid.Nil && in.BeforeRevision == 0 && in.ExactRevision == 0 && in.AfterSession == nil {
			if len(in.Task) > 0 && !uniqueBusinessJSON(in.Task) {
				w.WriteHeader(400)
				return
			}
			out.Context, err = q.HistoryExport(ctx, workspace, sid, in)
			if errors.Is(err, db.ErrHistoryPage) {
				w.WriteHeader(400)
				return
			}
		} else {
			out.Context, err = q.HistoryPage(ctx, workspace, in)
			if errors.Is(err, db.ErrHistoryPage) {
				w.WriteHeader(400)
				return
			}
		}
		replyRead(err)
		return
	}
	if action == "resume-check" {
		binding, err := q.ResolveNativeSession(ctx, db.ResolveNativeSessionParams{WorkspaceID: workspace, ProjectID: in.Project, DeviceID: session.DeviceID, ProfileID: session.ProfileID, NativeID: in.Native, ActorID: session.ActorID})
		if err != nil || binding.SessionID != sid {
			w.WriteHeader(403)
			return
		}
		if in.Launch != nil && !s.launches.take(*in.Launch, in.Project, sid, session.DeviceID) {
			w.WriteHeader(403)
			return
		}
		out.Provider, out.LocalPath = binding.Provider, binding.LocalPath
		err = s.store.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM executions e JOIN collaboration_sessions c ON
 (e.workspace_id,e.project_id,e.session_id)=(c.workspace_id,c.project_id,c.id)
 WHERE c.workspace_id=$1 AND c.device_id=$2 AND c.profile_id=$3 AND c.native_id=$4 AND e.state='active')`, workspace, session.DeviceID, session.ProfileID, in.Native).Scan(&out.Busy)
		replyRead(err)
		return
	}
	if action == "overview" {
		o, e := s.overview(ctx, in.Project)
		if e != nil {
			w.WriteHeader(404)
			return
		}
		if checkScopes(ctx, q, authority.Read) != nil {
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		out.Context, e = json.Marshal(o)
		replyRead(e)
		return
	}
	if action == "status" {
		business, more, err := g.BusinessStatus(ctx, out.Device, session.ActorID, id.Grant)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		var unified, memory, pending bool
		var manager uuid.UUID
		err = s.store.Pool.QueryRow(ctx, `SELECT c.grant_id IS NOT NULL,c.memory_hash IS NOT NULL,coalesce(d.managed_by,d.id),(EXISTS(SELECT FROM agent_access_pending a WHERE a.workspace_id=$1 AND a.anchor=$3 AND a.expires>now()) OR EXISTS(SELECT FROM business_pickup r WHERE r.workspace_id=$1 AND r.device=$4 AND r.anchor=$3)) FROM execution_devices d LEFT JOIN consent_projects c ON c.workspace_id=d.workspace_id AND c.device=d.id AND c.project_id=$2 AND c.grant_id=$3 WHERE d.workspace_id=$1 AND d.id=$4`, workspace, in.Project, id.Grant, out.Device).Scan(&unified, &memory, &manager, &pending)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		status := map[string]any{"requirement_protocol": 1, "capabilities_version": capabilitiesVersion, "workspace_id": workspace, "project_id": in.Project, "managed_by": manager, "business_access": business, "access_receipt_version": 1, "access_pending": pending || more, "grant_id": id.Grant, "expires_at": id.ExpiresAt, "project_scopes": id.ProjectScopes[id.BoundProjectID], "workspace_scopes": id.WorkspaceScopes, "unified_device": unified, "memory_read": memory, "idea_pocket": map[string]any{"version": 2, "read": scopes[authority.Read], "write": scopes[authority.PlanWrite]}}
		status["context_facts_v1"] = scopes[authority.Read]
		if signer, ok := s.keys.(originSigner); ok {
			if public, err := signer.InstancePublic(workspace); err == nil {
				status["instance_key"] = public
			}
		}
		if in.Kind == "move_candidates" && in.Key != uuid.Nil {
			status["move_notice"] = s.candidates(in.Key)
		}
		out.Context, _ = json.Marshal(status)
		_ = json.NewEncoder(w).Encode(out)
		return
	}
	out.Ticket = &in.Ticket
	if in.Ticket != uuid.Nil && action != "manage" {
		err = s.store.Pool.QueryRow(ctx, ticketKeySQL, workspace, in.Project, in.Ticket).Scan(&out.TicketKey)
		if err != nil && err != pgx.ErrNoRows {
			w.WriteHeader(503)
			return
		}
	}
	target := db.RemoteContextParams{WorkspaceID: workspace, ProjectID: in.Project, ID: in.Ticket}
	if action == "context-facts" {
		s.remoteFacts(ctx, w, in, out, target, func() bool {
			// Recheck the original grant and session, without resolving another
			// thread or issuing a second authorization audit.
			return pgx.BeginFunc(ctx, s.store.Pool, func(tx pgx.Tx) error {
				return checkScopes(ctx, db.New(tx), scope)
			}) == nil
		})
		return
	}
	if action == "evidence" {
		trace, err := q.Trace(ctx, workspace, in.Project, in.Ticket)
		if errors.Is(err, pgx.ErrNoRows) {
			w.WriteHeader(404)
			return
		}
		if err != nil {
			w.WriteHeader(503)
			return
		}
		out.Evidence, err = json.Marshal(trace)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		out.Provenance = "ledger"
		_ = json.NewEncoder(w).Encode(out)
		return
	}
	if action == "report" {
		out.Provenance = "agent_report"
	}
	if action == "context" && in.Kind == "publication" {
		if in.Object == uuid.Nil || in.Snapshot == uuid.Nil || in.Offset < 0 {
			w.WriteHeader(400)
			return
		}
		page, e := q.PublicationPage(ctx, target, in.Snapshot, in.Object, in.Offset)
		if errors.Is(e, pgx.ErrNoRows) {
			w.WriteHeader(404)
			return
		}
		if e != nil {
			w.WriteHeader(503)
			return
		}
		out.Snapshot = &in.Snapshot
		out.Context = page
		_ = json.NewEncoder(w).Encode(out)
		return
	}
	if action == "context" {
		current, err := q.LiveContext(ctx, target)
		if errors.Is(err, pgx.ErrNoRows) {
			w.WriteHeader(404)
			return
		}
		if err != nil {
			w.WriteHeader(503)
			return
		}
		out.Assigned, out.Execution, out.ContextChanged, err = q.CurrentRun(ctx, target, current.RowVersion, sid, current.SnapshotID)
		if errors.Is(err, pgx.ErrNoRows) {
			w.WriteHeader(409)
			return
		}
		if err != nil {
			w.WriteHeader(503)
			return
		}
		if canContinue && (current.State == "blocked" || current.State == "in_progress") && !out.Assigned {
			out.Continuable, err = q.ContinuableRun(ctx, target, current.RowVersion, sid)
			if err != nil {
				w.WriteHeader(503)
				return
			}
		}
		// Keep display references outside immutable, digest-bound execution snapshots.
		var refs struct {
			Ancestors, Dependencies []struct {
				ID string `json:"ticket_id"`
			}
		}
		if err = json.Unmarshal([]byte(current.CanonicalJson), &refs); err != nil {
			w.WriteHeader(503)
			return
		}
		var ids []string
		for _, ref := range append(refs.Ancestors, refs.Dependencies...) {
			ids = append(ids, ref.ID)
		}
		if len(ids) > 0 {
			err = s.store.Pool.QueryRow(ctx, `SELECT json_object_agg(ticket_id,ticket_key) FROM ticket_numbers
 WHERE workspace_id=$1 AND project_id=$2 AND ticket_id::text=ANY($3::text[])`, workspace, in.Project, ids).Scan(&out.RelatedKeys)
			if err != nil {
				w.WriteHeader(503)
				return
			}
		}
		out.State, out.Version, out.Snapshot = current.State, current.RowVersion, &current.SnapshotID
		w.Header().Set("Cache-Control", "private, no-store")
		out.Context, err = s.withSpaceReview(ctx, in.Project, out.Execution, current.CanonicalJson)
		if err == nil {
			var envelope map[string]json.RawMessage
			if err = json.Unmarshal(out.Context, &envelope); err == nil {
				envelope["rule_basis"], err = q.RuleBasis(ctx, workspace, in.Project, s.charterSourceID(), out.Context, true)
				if err == nil {
					out.Context, err = json.Marshal(envelope)
				}
			}
		}
		if err == nil {
			out.Context, err = q.WithTicketIdeas(ctx, workspace, in.Project, target.ID, in.Offset, out.Context)
		}
		if err == nil && (current.State == "in_progress" || current.State == "blocked") {
			err = s.store.Pool.QueryRow(ctx, "SELECT "+activeProgressSQL+`
 FROM ticket_work w WHERE (w.workspace_id,w.project_id,w.id,w.row_version)=($1,$2,$3,$4)`,
				workspace, in.Project, target.ID, current.RowVersion).Scan(&out.LatestProgress)
			if errors.Is(err, pgx.ErrNoRows) {
				w.WriteHeader(409)
				return
			}
		}
		if checkScopes(ctx, q, authority.Read) != nil {
			w.WriteHeader(403)
			return
		}
		replyRead(err)
		return
	}
	payload, err := json.Marshal(in)
	if err != nil || in.Key == uuid.Nil || action != "manage" && (in.Version < 1 || in.Snapshot == uuid.Nil) {
		w.WriteHeader(400)
		return
	}
	cmd := db.Command{WorkspaceID: workspace, ProjectID: in.Project, ActorID: session.ActorID, SessionID: &sid, Key: in.Key, Operation: "POST " + r.URL.Path, Payload: payload}
	if action == "manage" && (in.Kind == "task" || in.Kind == "discussion_task" || in.Kind == "requirement_retire" || in.Kind == "requirement_restore") {
		cmd.Operation += "/task/" + in.Object.String()
	}
	delegateWork := in.Kind == "continue_work_preview" || in.Kind == "continue_work"
	chatMove := delegateWork || in.Kind == "force_close_preview" || in.Kind == "force_close"
	if action == "manage" && chatMove {
		cmd.Operation += "/" + in.Kind + "/" + in.Object.String()
	}
	var check deliveryCheck
	milestonePreflight := func(ctx context.Context, q *db.Queries) error {
		binding, err := q.CurrentBinding(ctx, workspace, in.Project)
		if err != nil {
			return err
		}
		check.binding = binding
		return errVerifyDelivery
	}
	apply := func(ctx context.Context, q *db.Queries) (db.Reply, []db.Message, error) {
		if action != "manage" {
			if err := q.LockTicketProject(ctx, workspace, in.Project, action == "complete"); err != nil {
				return db.Reply{}, nil, err
			}
		}
		if action == "manage" {
			if chatMove {
				var err error
				if delegateWork {
					err = checkScopes(ctx, q, authority.Claim, authority.ExecutionStart)
				} else {
					err = checkScopes(ctx, q, authority.ExecutionComplete)
				}
				if err != nil {
					return db.Reply{}, nil, err
				}
				return q.ChatMove(ctx, cmd, in)
			}
			if in.Kind == "milestone_candidate" || in.Kind == "milestone_delivery" {
				return q.PublishMilestone(ctx, cmd, in, func(pub db.Publication) error {
					if check.publication == nil {
						check.publication = &pub
						return milestonePreflight(ctx, q)
					}
					if !check.verified || !check.publication.Matches(pub) {
						return pgx.ErrNoRows
					}
					return nil
				})
			}
			if in.Kind == "milestone_integrate" {
				return q.IntegrateMilestone(ctx, cmd, in, func(i db.IntegrationCheck) error {
					if check.integration == nil {
						check.integration = &i
						return milestonePreflight(ctx, q)
					}
					if *check.integration != i || !check.verified {
						return pgx.ErrNoRows
					}
					return nil
				})
			}
			if in.Kind == "set_labels" {
				var catalog boardProperties
				if json.Unmarshal(in.Task, &catalog) != nil || catalog.Labels == nil || catalog.Fields != nil || catalog.Values != nil || !catalog.valid() {
					return db.Reply{}, nil, db.ErrInvalidCommand
				}
				raw, _ := json.Marshal(catalog.Labels)
				return q.SetLabelCatalog(ctx, cmd, in.Version, raw)
			}
			if in.Kind == "delivery" {
				var change fulfillment.Change
				if json.Unmarshal(in.Task, &change) != nil {
					return db.Reply{}, nil, db.ErrInvalidCommand
				}
				if change.Action == "agent_approve" {
					if err := checkScopes(ctx, q, authority.ProjectManage, authority.ExecutionComplete); err != nil {
						return db.Reply{}, nil, err
					}
				}
				return q.ChangeDelivery(ctx, cmd, in.Version, in.Task)
			}
			if in.Kind == "offer_tickets" || in.Kind == "accept_tickets" {
				return q.TransferTickets(ctx, cmd, in, id.Grant)
			}
			if scope == authority.VaultManage {
				return q.ManageVault(ctx, cmd, in, id.Grant, session.DeviceID)
			}
			if scope == authority.CalendarWrite {
				return q.ManageCalendar(ctx, cmd, in)
			}
			if in.Kind == "request_access" {
				return q.RequestAccess(ctx, cmd, in, id.Grant, session.DeviceID)
			}
			if in.Kind == "idea_excerpt" {
				return q.ShareExcerpt(ctx, cmd, in)
			}
			if in.Kind == "idea_trace" || in.Kind == "idea_untrace" {
				return q.ChangeSource(ctx, cmd, in)
			}
			if in.Kind == "discussion_task" {
				return q.DiscussionTask(ctx, cmd, in)
			}
			if in.Kind == "idea_write" {
				return q.Content(workspace).Save(ctx, cmd, in)
			}
			return q.ManageProject(ctx, cmd, in)
		}
		current, err := q.LiveContext(ctx, target)
		if err != nil {
			return db.Reply{}, nil, err
		}
		if current.SnapshotID != in.Snapshot || current.RowVersion != in.Version {
			return db.Reply{}, nil, pgx.ErrNoRows
		}
		out.Version, out.State, out.Snapshot = in.Version, current.State, &in.Snapshot
		var requirements db.Requirements
		if json.Unmarshal([]byte(current.CanonicalJson), &requirements) != nil {
			return db.Reply{}, nil, db.ErrInvalidCommand
		}
		switch action {
		case "block", "resume", "handoff", "ack", "retarget":
			state, err := q.ControlRun(ctx, target, sid, action, in, requirements)
			if err != nil {
				return db.Reply{}, nil, err
			}
			out.State = state
			out.Version++
			out.Snapshot = nil
			body, err := json.Marshal(out)
			return db.Reply{Status: 200, Body: body}, nil, err
		}
		if action == "complete" && (in.Kind == "milestone_review" || in.Kind == "milestone_close") {
			return q.ReviewMilestone(ctx, cmd, target, in, requirements, func(pub db.Publication, runtime string) error {
				if check.publication == nil {
					check.publication = &pub
					check.runtime = runtime
					return milestonePreflight(ctx, q)
				}
				if !check.verified || !check.publication.Matches(pub) || check.runtime != runtime {
					return pgx.ErrNoRows
				}
				return nil
			})
		}
		if action == "complete" && in.Kind == "milestone_child" {
			if err = q.CompleteMilestoneChild(ctx, target, requirements, in); err != nil {
				return db.Reply{}, nil, err
			}
			out.Version++
			out.State = "done"
			body, err := json.Marshal(out)
			return db.Reply{Status: 200, Body: body}, nil, err
		}
		if action == "complete" && in.Kind == "milestone_result" {
			result, err := q.SubmitMilestoneResult(ctx, target, current, sid, in, requirements)
			if err != nil {
				return db.Reply{}, nil, err
			}
			out.Version = result.Version
			status := "pending_integration"
			if result.ResultCommit == "" {
				status = "implemented"
			}
			out.Context, err = json.Marshal(db.MilestoneResultView{Current: &result, Status: status})
			if err != nil {
				return db.Reply{}, nil, err
			}
			body, err := json.Marshal(out)
			return db.Reply{Status: 200, Body: body}, nil, err
		}
		if action == "complete" && in.Kind == "close_parent" {
			if err = q.CheckOutcome(ctx, target, requirements, sid, current.SnapshotID, in.Evidence); err != nil {
				return db.Reply{}, nil, err
			}
			if in.Execution != uuid.Nil || len(in.Merges) != 0 || requirements.Leaf || requirements.Ready == nil || !*requirements.Ready || len(in.Summary) > 2048 {
				return db.Reply{}, nil, db.ErrInvalidCommand
			}
			if err = q.CloseFinishedParent(ctx, target, current, sid, in.Summary, in.Evidence); err != nil {
				return db.Reply{}, nil, err
			}
			out.Version++
			out.Context = json.RawMessage(`{"kind":"close_parent","verified":false}`)
			out.State = "done"
			body, err := json.Marshal(out)
			return db.Reply{Status: 200, Body: body}, nil, err
		}
		if requirements.Ready != nil && (!*requirements.Ready || (!requirements.Leaf && action != "complete")) {
			return db.Reply{}, nil, pgx.ErrNoRows
		}
		if action == "complete" {
			if err = q.CheckDelivery(ctx, workspace, in.Project, in.Ticket, requirements.Ticket.Type == "code", false); err != nil {
				return db.Reply{}, nil, err
			}
			if err = q.CheckOutcome(ctx, target, requirements, sid, current.SnapshotID, in.Evidence); err != nil {
				return db.Reply{}, nil, err
			}
		}
		var delivery *db.VerifiedDelivery
		if requirements.Ticket.Type == "code" && (requirements.Leaf || action == "complete") && action != "report" {
			delivery, err = s.codeGate(&check, ctx, q, target, requirements, action, in, sid)
			if err != nil {
				return db.Reply{}, nil, err
			}
		} else if len(in.Merges) > 0 {
			return db.Reply{}, nil, db.ErrInvalidCommand
		}
		switch action {
		case "complete":
			if !requirements.Leaf && requirements.Ready != nil {
				if in.Execution != uuid.Nil || strings.TrimSpace(in.Summary) == "" || len(in.Summary) > 2048 {
					return db.Reply{}, nil, db.ErrInvalidCommand
				}
				err = q.CloseGroups(ctx, target, current, sid, in.Summary, in.Evidence, delivery)
			} else {
				err = q.CompleteRemote(ctx, target, current, sid, in.Execution, in.Summary, in.Evidence, delivery)
			}
			if err == nil && delivery != nil {
				err = q.RecordMain(ctx, cmd, in.Ticket, delivery)
			}
			out.Execution, out.State = &in.Execution, "done"
			out.Version++
		case "claim":
			if current.State == "blocked" {
				if err = q.ReclaimImported(ctx, target, in.Version); err != nil {
					return db.Reply{}, nil, err
				}
				out.State = "in_progress"
			}
			_, err = q.ClaimTicket(ctx, db.ClaimTicketParams{WorkspaceID: workspace, ProjectID: in.Project, TicketID: in.Ticket, SessionID: sid, ExpectedVersion: in.Version})
			out.Version++
		case "start":
			var report map[string]any
			if json.Unmarshal(in.Workspace, &report) != nil || len(report) == 0 {
				return db.Reply{}, nil, db.ErrInvalidCommand
			}
			run := uuid.New()
			if continuing {
				if _, transfer := report["transfer_from"]; transfer {
					if err := checkScopes(ctx, q, authority.Claim); err != nil {
						return db.Reply{}, nil, err
					}
					err = q.AcceptDevelopmentTransfer(ctx, target, sid, run, in, requirements)
				} else {
					err = q.ContinueRun(ctx, target, sid, in, requirements)
				}
				if err != nil {
					return db.Reply{}, nil, err
				}
				out.Version++ // The handoff and start share a transaction and receipt.
			}
			_, err = q.StartExecution(ctx, db.StartExecutionParams{WorkspaceID: workspace, ProjectID: in.Project, TicketID: in.Ticket, SessionID: sid, ExpectedVersion: out.Version, SnapshotID: in.Snapshot, ExecutionID: run, WorkspaceReport: in.Workspace})
			if err == nil {
				err = q.StartAncestors(ctx, workspace, in.Project, in.Ticket)
			}
			out.Execution, out.State = &run, "in_progress"
			out.Version++
		case "report":
			if in.Execution == uuid.Nil || strings.TrimSpace(in.Summary) == "" || len(in.Summary) > 2048 {
				return db.Reply{}, nil, db.ErrInvalidCommand
			}
			initial, checkErr := q.CheckRun(ctx, target, sid, in.Execution, in.Snapshot)
			if checkErr != nil {
				return db.Reply{}, nil, checkErr
			}
			_, err = q.RecordProgress(ctx, db.RecordProgressParams{WorkspaceID: workspace, ProjectID: in.Project, TicketID: in.Ticket, SessionID: sid, ExpectedVersion: in.Version, ExecutionID: in.Execution, RequestID: in.Key, Summary: in.Summary, SnapshotID: initial})
			if err == nil {
				err = q.PartialChecks(ctx, target, in.Execution, in.Key, requirements, in.Evidence)
			}
			out.Execution = &in.Execution
		}
		if err != nil {
			return db.Reply{}, nil, err
		}
		body, err := json.Marshal(out)
		return db.Reply{Status: 200, Body: body}, nil, err
	}
	// A receipt hit skips both the preflight and the network. A miss for a
	// code completion rolls back preflight, then repeats the guarded mutation.
	guard := func(ctx context.Context, q *db.Queries) error {
		if action == "manage" && in.Kind == "vault_dispatch" {
			if err := q.LockVaultDispatch(ctx, workspace, in.Task); err != nil {
				return err
			}
		}
		return checkScopes(ctx, q, scope)
	}
	reply, _, err := db.ExecuteChecked(ctx, s.store.Pool, cmd, guard, apply)
	if err == nil && action == "manage" && in.Kind == "create_project" && reply.Status < 300 {
		s.registerKitProjects(ctx)
	}
	if errors.Is(err, errVerifyDelivery) {
		err = s.verifyDelivery(ctx, &check, in.Merges)
		if check.provider != nil {
			if milestoneDiagnostics(w, check.provider, in.Kind, err) {
				return
			}
		}
		if errors.Is(err, githubapp.ErrLimited) {
			var limit githubapp.RateLimit
			if errors.As(err, &limit) {
				w.Header().Set("Retry-After", strconv.FormatInt(limit.Seconds, 10))
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]string{"machine_code": githubapp.ErrLimited.Error()})
			return
		}
		if err == nil {
			commitCtx, cancel := context.WithDeadline(ctx, check.deadline)
			defer cancel()
			reply, _, err = db.ExecuteChecked(commitCtx, s.store.Pool, cmd, guard, apply)
		}
	}
	var vaultProblem db.VaultProblem
	if errors.As(err, &vaultProblem) {
		w.Header().Set("Content-Type", "application/json")
		status := http.StatusConflict
		if vaultProblem == "unsupported_action" || vaultProblem == "resource_unavailable" {
			status = http.StatusUnprocessableEntity
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"machine_code": vaultProblem.Error()})
		return
	}
	var conflict db.IdeaConflict
	if errors.As(err, &conflict) {
		w.WriteHeader(409)
		_ = json.NewEncoder(w).Encode(conflict)
		return
	}
	var missingGoal db.GoalGap
	if errors.As(err, &missingGoal) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"missing": missingGoal})
		return
	}
	var gap db.DeliveryGap
	if errors.As(err, &gap) {
		w.WriteHeader(422)
		_ = json.NewEncoder(w).Encode(map[string]string{"delivery": gap.Error()})
		return
	}
	var impact *db.ReopenRequired
	if errors.As(err, &impact) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(impact)
		return
	}
	switch {
	case errors.Is(err, db.ErrInvalidCommand):
		w.WriteHeader(400)
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, db.ErrKeyReused):
		w.WriteHeader(409)
	case err != nil:
		w.WriteHeader(503)
	default:
		if action == "manage" || action == "complete" && (in.Kind == "milestone_review" || in.Kind == "milestone_close") {
			// Management and goal review receipts do not persist the device.
			// Attach the authenticated device on both first delivery and replay.
			var receipt remote.Response
			if json.Unmarshal(reply.Body, &receipt) != nil || receipt.Session != sid {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			receipt.Device, receipt.CodexDevice = session.DeviceID, id.Shared
			if in.Kind == "task" || in.Kind == "discussion_task" {
				receipt.Ticket = &in.Object
				if err = s.store.Pool.QueryRow(ctx, ticketKeySQL, workspace, in.Project, in.Object).Scan(&receipt.TicketKey); err != nil {
					w.WriteHeader(503)
					return
				}
			}
			_ = json.NewEncoder(w).Encode(receipt)
			return
		}
		_, _ = w.Write(reply.Body)
	}
}
