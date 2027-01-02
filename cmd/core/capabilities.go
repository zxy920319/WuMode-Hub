package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

const capabilitiesVersion = 1

type businessOperation struct {
	Status string `json:"status"`
	Target string `json:"target"`
	Entry  string `json:"entry,omitempty"`
	Reason string `json:"reason,omitempty"`
	Next   string `json:"next,omitempty"`
}

type capabilityReport struct {
	Version    int                          `json:"protocol_version"`
	Workspace  uuid.UUID                    `json:"workspace_id"`
	Project    uuid.UUID                    `json:"project_id"`
	Actor      uuid.UUID                    `json:"actor_id"`
	Operations map[string]businessOperation `json:"operations"`
}

// This snapshot describes the current actor's entry points. It is never a
// credential. Actual requests still authorize under their own grant locks.
type capabilityAccess struct {
	db.SessionAccess
	business                                            bool
	archived, protected, memory, callable, callerDenied bool
	management                                          []string
}

func capabilitySelection(task json.RawMessage) (map[string]bool, bool) {
	if len(task) == 0 {
		return nil, true
	}
	var obj map[string]json.RawMessage
	var names []string
	if len(task) > 8192 || !uniqueBusinessJSON(task) || json.Unmarshal(task, &obj) != nil || len(obj) != 1 || json.Unmarshal(obj["operations"], &names) != nil || len(names) == 0 || len(names) > 100 {
		return nil, false
	}
	selected := make(map[string]bool, len(names))
	for _, name := range names {
		if strings.TrimSpace(name) == "" || len(name) > 128 {
			return nil, false
		}
		selected[name] = true
	}
	return selected, true
}

func (s *ownerServer) capabilities(w http.ResponseWriter, r *http.Request, id db.SessionAccess, project uuid.UUID, out remote.Response, selected map[string]bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx, ws, actor := r.Context(), s.store.Workspace, uuid.MustParse(id.ActorID)
	access := capabilityAccess{SessionAccess: id, protected: s.app != nil && project == s.app.project}
	err := pgx.BeginTxFunc(ctx, s.store.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT archived FROM projects WHERE workspace_id=$1 AND id=$2", ws, project).Scan(&access.archived); err != nil {
			return err
		}
		q := db.New(tx)
		var err error
		access.business, err = q.HasBusinessAccess(ctx, ws, out.Device, actor, id.Grant)
		if err != nil {
			return err
		}
		err = q.CheckMemorySession(ctx, ws, out.Device, project, id.Grant)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		access.memory = err == nil
		if !id.ProjectScopes[id.BoundProjectID][authority.PlanWrite] {
			return nil
		}
		access.management, err = q.ManagementRights(ctx, ws, project, actor, &out.Session, db.AutomationAccess{Device: out.Device, Grant: id.Grant})
		if err != nil {
			return err
		}
		access.callable, err = q.HasCallableAutomation(ctx, ws, project, out.Session, access.business)
		if err == nil && !access.business && !access.callable {
			// Only report the distinction. Do not return titles, counts or IDs of hidden revisions.
			access.callerDenied, err = q.HasCallableAutomation(ctx, ws, project, out.Session, true)
		}
		return err
	})
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	ops := access.operations()
	if selected != nil {
		for name := range ops {
			if !selected[name] {
				delete(ops, name)
			}
		}
	}
	out.Context, _ = json.Marshal(capabilityReport{capabilitiesVersion, ws, project, actor, ops})
	_ = json.NewEncoder(w).Encode(out)
}

func (a capabilityAccess) operations() map[string]businessOperation {
	ops := make(map[string]businessOperation)
	scopes := a.ProjectScopes[a.BoundProjectID]
	// Never infer an Agent route from a Web permission. Unsupported entries stay
	// visible, including for grants with every scope.
	web := func(area, target, actions string, owner bool) {
		op := businessOperation{Status: "unsupported", Target: target, Reason: "no_agent_route", Next: "Use the Web interface or add an Agent entry point."}
		if owner {
			op.Status = "owner_required"
			op.Reason = "owner_only"
			op.Next = "The owner must perform this action in the Web interface."
		}
		for _, name := range strings.Fields(actions) {
			ops[area+"."+name] = op
		}
	}
	for _, kind := range []string{"waza", "combo"} {
		for _, action := range []string{"list", "get", "choices", "save", "delete", "sync", "effect_list", "effect_get", "effect_stage", "effect_publish", "effect_delete", "effect_bind"} {
			if kind == "combo" && (action == "choices" || action == "sync" || strings.HasPrefix(action, "effect_")) {
				continue
			}
			op := businessOperation{Status: "available", Target: "workspace", Entry: "manage " + kind + " " + action}
			if !a.business {
				op.Status, op.Reason, op.Next = "denied", "business_access_required", "Ask the owner to check this device and Agent in workspace access."
			} else if action == "save" || action == "delete" || action == "get" || (strings.HasPrefix(action, "effect_") && action != "effect_list") {
				op.Status, op.Reason, op.Next = "conditional", "check_target", "Check ID, current version and ordered references."
			}
			ops[kind+"."+action] = op
		}
	}
	web("board", "project", "context-preview", true)
	web("board", "workspace", "find wishes", true)
	web("ideas", "workspace", "idea_recent", true)
	web("workspace", "project", "charter review stop", true)
	web("workspace", "workspace", "setup", true)
	web("assistant", "project", "savePolicy summaryAccess pair disconnect revoke", true)
	web("assistant", "workspace", "pairWorkspace", true)
	web("automation", "project", "options manager caller grant", true)
	web("memory", "project", "settings decide", true)
	web("memory.personal", "workspace", "settings decide forget import apply note_titles open_note", true)
	web("access", "workspace", "approve deny revoke pair", true)
	web("account", "workspace", "settings recovery", true)

	// Conditional means the route exists and the grant passed, but the operation
	// has a target / state check that cannot be decided by a project-wide query.
	add := func(key, action, kind, entry string, conditional bool, extra ...authority.Scope) {
		op := businessOperation{Target: "project", Entry: entry, Status: "available"}
		if strings.HasPrefix(kind, "idea_") {
			op.Target = "workspace"
		}
		for _, required := range append([]authority.Scope{entryScope(action, kind)}, extra...) {
			allowed := scopes[required]
			if required == authority.ProjectCreate {
				op.Target = "workspace"
				allowed = a.WorkspaceScopes[required]
			}
			if !allowed {
				op.Status, op.Reason, op.Next = "denied", "missing_scope", "Check existing access for "+string(required)+" on this target."
				ops[key] = op
				return
			}
		}
		switch {
		case kind == "archive_project" && a.protected:
			op.Status, op.Reason, op.Next = "conditional", "protected_project", "Select a project other than the installed default."
		case kind == "restore_project" && !a.archived:
			op.Status, op.Reason, op.Next = "conditional", "project_active", "Restore only archived projects."
		case a.archived && op.Target == "project" && kind != "restore_project" && action != "status" && kind != "capabilities":
			op.Status, op.Reason, op.Next = "conditional", "project_archived", "Check project status before continuing."
		case conditional:
			op.Status, op.Reason, op.Next = "conditional", "check_target", "Check the target state, version and business prerequisites before submitting."
		}
		ops[key] = op
	}
	for _, name := range strings.Fields("status overview history evidence context resume-check claim start report block resume ack handoff retarget complete") {
		add("board."+name, name, "", name, name != "status" && name != "overview" && name != "history")
	}
	add("board.history_events", "history", "", "history events", false)
	add("board.history_document", "history", "", "history document", false)
	add("board.history_candidates", "history", "", "history candidates", false)
	add("board.history_delta", "history", "", "history delta", false)
	add("board.history_tickets", "history", "", "history tickets", false)
	add("board.history_brief", "history", "", "history brief", false)
	add("board.history_verify", "history", "", "history verify", false)
	add("board.history_export", "history", "", "history export", false)
	add("board.move_candidates", "status", "move_candidates", "status move_candidates", false)
	add("board.publication", "context", "publication", "context publication", true)
	add("board.context-facts", "context-facts", "", "context-facts", true)
	add("board.close_parent", "complete", "close_parent", "complete close_parent", true)
	add("board.milestone_integrate", "manage", "milestone_integrate", "manage milestone_integrate", true)
	for _, kind := range []string{"milestone_candidate", "milestone_delivery"} {
		add("board."+kind, "manage", kind, "manage "+kind, true)
	}
	for _, kind := range []string{"foundation_draft", "foundation_patch"} {
		add("projects."+kind, "manage", kind, "manage "+kind, true, authority.Read)
	}
	add("projects.foundations", "manage", "foundations", "manage foundations", false)
	for kind := range ticketReads {
		add("board."+kind, "manage", kind, "manage "+kind, true)
	}
	for _, kind := range []string{"milestone_review", "milestone_close", "milestone_child"} {
		add("board."+kind, "complete", kind, "complete "+kind, true)
	}
	add("board.milestone_result", "complete", "milestone_result", "complete milestone_result", true)
	for _, kind := range []string{"continue_active", "continue_blocked"} {
		key := "board." + kind
		add(key, "start", kind, "start "+kind, true, authority.Claim)
		if op := ops[key]; op.Status != "denied" && !a.Shared {
			op.Status, op.Reason, op.Next = "denied", "session_bound", "Use the original session for this execution."
			ops[key] = op
		}
	}
	for _, name := range strings.Fields("list get artifacts artifact derive put delete restore link unlink cover") {
		add("files."+name, "files", name, "files "+name, true)
	}
	for area, kinds := range map[string]string{
		"access":   "capabilities request_access",
		"board":    "activity_observe activity_snapshot force_close_preview force_close continue_work_preview continue_work labels set_labels change_log delivery delivery_status requirement_view requirement_link requirement_withdraw requirement_retire requirement_restore task discussion_task reference message receipt offer_tickets accept_tickets",
		"projects": "create_project edit_project archive_project restore_project",
		"spec":     "spec publish_spec instruction publish_instruction document_relation",
		"ideas":    "idea_portable idea_evidence idea_sources idea_export idea_search idea_get idea_version idea_links idea_history idea_brief idea_excerpt idea_trace idea_untrace idea_write",
		"vault":    "vault_status vault_pair vault_dispatch vault_control",
		"calendar": "calendar occurrences move_occurrence complete_occurrence skip_occurrence create_entry edit_entry cancel_entry create_reminder edit_reminder cancel_reminder",
	} {
		for _, kind := range strings.Fields(kinds) {
			entry := "manage " + kind
			var extra []authority.Scope
			switch kind {
			case "force_close", "force_close_preview":
				extra = []authority.Scope{authority.ExecutionComplete}
			case "continue_work", "continue_work_preview":
				extra = []authority.Scope{authority.Claim, authority.ExecutionStart}
			case "capabilities":
				entry = "capabilities"
			}
			add(area+"."+kind, "manage", kind, entry, kind != "capabilities" && kind != "labels" && kind != "calendar" && kind != "vault_status", extra...)
		}
	}
	add("board.document_sources", "manage", "document_sources", "manage document_sources", false)
	add("board.milestone_baseline", "manage", "milestone_baseline", "manage milestone_baseline", true)
	add("board.milestone_baseline_read", "manage", "milestone_baseline_read", "manage milestone_baseline_read", false)
	add("vault.history", "manage", "vault_history", "manage vault_history", true)
	if !a.business {
		op := ops["vault.history"]
		op.Status, op.Reason, op.Next = "denied", "business_access_required", "Use vault_status for this legacy session."
		ops["vault.history"] = op
	} else {
		op := ops["vault.vault_pair"]
		op.Entry = ""
		op.Status, op.Reason, op.Next = "unsupported", "existing_registration", "Use the current Vault device registration and verify its local directory."
		ops["vault.vault_pair"] = op
	}
	add("board.agent_approve", "manage", "delivery", "manage delivery agent_approve", true, authority.ProjectManage, authority.ExecutionComplete)
	memory := func(key, name, entry string, business, personal bool) {
		kind := "memory_work"
		if readMemoryAction(name) {
			kind = "memory_read"
		}
		if entry == "" {
			entry = "manage " + kind + " " + name
		}
		var extra []authority.Scope
		if notebookAction(name) && !readMemoryAction(name) {
			extra = []authority.Scope{authority.PlanWrite}
		}
		if spaceAction(name) {
			extra = []authority.Scope{authority.ProjectManage, authority.PlanWrite}
		}
		add(key, "manage", kind, entry, name != "capabilities", extra...)
		op := ops[key]
		if personal {
			op.Target = "workspace"
		}
		if op.Status != "denied" {
			if !a.memory {
				op.Status, op.Reason, op.Next = "denied", "missing_memory_access", "Check Memory access on this connection."
			} else if business && !a.business {
				op.Status, op.Reason, op.Next = "denied", "business_access_required", "Ask the owner to check this device and agent."
			}
		}
		ops[key] = op
	}
	for _, name := range []string{"file_list", "file_read", "file_create", "file_save", "file_move", "file_delete", "file_rescan", "space_list", "space_preview", "space_apply", "architecture_update"} {
		memory("memory."+name, name, "memory work", true, false)
	}
	for _, name := range strings.Fields("capabilities receipt lessons history changes diff export propose feedback save events reviews review pending activity preview import") {
		memory("memory."+name, name, "", name == "pending" || name == "activity" || name == "preview" || name == "import", false)
	}
	if notebookMode() != "" {
		for _, name := range strings.Fields("references link_record unlink_record excerpt set_day set_view notebook_list make_group rename_group move_group remove_group join_group leave_group") {
			if notebookMode() == "write" || readMemoryAction(name) {
				entry := "manage memory_work"
				if readMemoryAction(name) {
					entry = "manage memory_read"
				}
				memory("memory.personal."+name, name, entry, true, true)
			}
		}
	}
	for _, name := range strings.Fields("capabilities list history diff export propose preferences save receipt pending activity preview organize") {
		memory("memory.personal."+name, name, "memory work personal "+name, name != "capabilities" && name != "preferences" && name != "propose" && name != "save", true)
	}
	for _, name := range strings.Fields("spaces graph search context ideas artifacts document chunk charter local-charter") {
		memory("memory."+name, "lessons", "memory "+name, false, false)
	}
	for _, name := range strings.Fields("capabilities catalog draft get preview simulate impact publish select disable history pending trace runs matches run.get run.pause run.resume run.retry run.supplement run.cancel") {
		kind, run, _ := strings.Cut(name, ".")
		key := "automation." + name
		add(key, "manage", "automation", "manage automation admin "+strings.ReplaceAll(name, ".", " "), name != "capabilities" && name != "catalog", authority.Read)
		if op := ops[key]; op.Status != "denied" && !db.AllowsAgentManagement(a.management, kind, run) {
			op.Status, op.Reason, op.Next = "denied", "missing_automation_right", "Check automation management rights for this actor and project."
			ops[key] = op
		}
	}
	for _, name := range strings.Fields("discover invoke get step delivery reconcile next submit pause resume cancel retry supplement") {
		key := "automation.caller." + name
		add(key, "manage", "automation", "manage automation "+name, name != "discover", authority.Read)
		if op := ops[key]; op.Status != "denied" && name == "invoke" && !a.callable {
			op.Status, op.Reason, op.Next = "conditional", "no_callable_revision", "Activate a revision with a mapping for this project."
			if a.callerDenied {
				op.Status, op.Reason, op.Next = "denied", "missing_caller_permission", "Check business access for this agent."
			}
			ops[key] = op
		}
	}
	// Device-only endpoints use a registered Assistant instance and lease.
	for _, name := range []string{"take", "result"} {
		ops["assistant."+name] = businessOperation{Status: "conditional", Target: "project", Entry: "assistant/v1/" + name, Reason: "device_lease", Next: "Only a live Assistant instance may claim or report its own job."}
	}
	addBusinessOperations(ops, a.business)
	ops["assistant.dispatch"] = ops["assistant.develop"]
	return ops
}
