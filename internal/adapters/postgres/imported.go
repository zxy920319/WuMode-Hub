package postgres

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

//go:embed imported_context.sql
var importedTemplate string

//go:embed dependency_evidence.sql
var dependencyTemplate string

var dependencyEvidence = strings.ReplaceAll(dependencyTemplate, "/*result_version*/", BoardResultVersion)

var importedContext = strings.NewReplacer("/*dependency_evidence*/", dependencyEvidence, "/*board_edits*/", BoardEdits, "/*board_links*/", BoardLinks, "/*child_results*/", parentResultRows).Replace(importedTemplate)

// LiveContext keeps claim/version metadata outside the immutable requirements.
// A dependency completion or published revision produces a new digest.
func (q *Queries) LiveContext(ctx context.Context, arg RemoteContextParams) (RemoteContextRow, error) {
	return q.resolveContext(ctx, arg, true)
}

func (q *Queries) resolveContext(ctx context.Context, arg RemoteContextParams, materialize bool) (RemoteContextRow, error) {
	var r RemoteContextRow
	var children, milestone *string
	err := q.db.QueryRow(ctx, importedContext, arg.WorkspaceID, arg.ProjectID, arg.ID).Scan(&r.State, &r.RowVersion, &r.CanonicalJson, &children, &milestone)
	if errors.Is(err, pgx.ErrNoRows) {
		return q.RemoteContext(ctx, arg)
	}
	if err != nil {
		return r, err
	}
	// Preserve existing leaf snapshot bytes. The digest is hex from the same
	// SQL snapshot as the parent requirements, ordered by direct child ID.
	if children != nil {
		r.CanonicalJson = strings.TrimSuffix(r.CanonicalJson, "}") + `,"child_results_sha256":"` + *children + `"}`
	}
	if milestone != nil {
		r.CanonicalJson = strings.TrimSuffix(r.CanonicalJson, "}") + `,"milestone":` + *milestone + "}"
		if err = q.milestoneDependencies(ctx, arg, &r); err != nil {
			return r, err
		}
		if err = q.inheritMilestoneBranch(ctx, arg, &r); err != nil {
			return r, err
		}
	}
	r.CanonicalJson, err = goalContext(r.CanonicalJson)
	if err != nil {
		return r, err
	}
	r.CanonicalJson, err = compactPublications(r.CanonicalJson)
	if err != nil {
		return r, err
	}
	// Keep an active execution pinned when publication changed only revision
	// numbers. The immutable publications still retain both notes and authors.
	if r.State == "in_progress" {
		var pinned string
		err = q.db.QueryRow(ctx, `SELECT s.canonical_json FROM executions e JOIN context_snapshots s
 ON (s.workspace_id,s.project_id,s.ticket_id,s.id)=(e.workspace_id,e.project_id,e.ticket_id,coalesce((SELECT acknowledged FROM run_events WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3 AND execution_id=e.id AND acknowledged IS NOT NULL ORDER BY version DESC LIMIT 1),e.snapshot_id))
 WHERE e.workspace_id=$1 AND e.project_id=$2 AND e.ticket_id=$3 AND e.state='active'`, arg.WorkspaceID, arg.ProjectID, arg.ID).Scan(&pinned)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return r, err
		}
		if err == nil && pinned != r.CanonicalJson && samePublishedContent(pinned, withoutUnrelatedGoals(pinned, r.CanonicalJson)) {
			r.CanonicalJson = pinned
		}
	}
	params := []any{arg.WorkspaceID, arg.ProjectID, arg.ID, r.CanonicalJson}
	const digest = "encode(sha256(convert_to($4::text,'UTF8')),'hex')"
	find := func() error {
		return q.db.QueryRow(ctx, "SELECT id FROM context_snapshots WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3 AND digest="+digest, params...).Scan(&r.SnapshotID)
	}
	if err = find(); materialize && errors.Is(err, pgx.ErrNoRows) {
		_, err = q.db.Exec(ctx, "INSERT INTO context_snapshots(workspace_id,project_id,ticket_id,id,canonical_json,digest) VALUES($1,$2,$3,gen_random_uuid(),$4,"+digest+") ON CONFLICT (workspace_id,project_id,ticket_id,digest) DO NOTHING", params...)
		if err == nil {
			err = find()
		}
	}
	return r, err
}

// CurrentRun reads only the caller's live assignment. Recheck the version
// so a racing handoff cannot mix a prior snapshot with a new execution.
func (q *Queries) CurrentRun(ctx context.Context, a RemoteContextParams, version int64, sid, snapshot uuid.UUID) (bool, *uuid.UUID, bool, error) {
	var assigned, changed bool
	var execution *uuid.UUID
	err := q.db.QueryRow(ctx, `SELECT coalesce(t.session_id=$5 AND t.state NOT IN ('done','cancelled'),false),e.id,
 e.id IS NOT NULL AND coalesce((SELECT acknowledged FROM run_events
 WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3 AND execution_id=e.id
 AND acknowledged IS NOT NULL ORDER BY version DESC LIMIT 1),e.snapshot_id)<>$6
 FROM ticket_work t LEFT JOIN executions e ON e.workspace_id=t.workspace_id AND e.project_id=t.project_id
 AND e.ticket_id=t.id AND e.session_id=t.session_id AND e.session_id=$5
 AND e.assignment_epoch=t.assignment_epoch AND e.state='active'
 WHERE t.workspace_id=$1 AND t.project_id=$2 AND t.id=$3 AND t.row_version=$4`, a.WorkspaceID, a.ProjectID, a.ID, version, sid, snapshot).Scan(&assigned, &execution, &changed)
	return assigned, execution, changed, err
}

// Restore claimability only for the detached first generation of a run that
// was active at export. Explicit blocks and subsequent blocks stay blocked.
func (q *Queries) ReclaimImported(ctx context.Context, a RemoteContextParams, version int64) error {
	tag, err := q.db.Exec(ctx, `UPDATE ticket_work w SET state='in_progress'
 FROM workspace_evidence r WHERE w.workspace_id=$1 AND w.project_id=$2 AND w.id=$3 AND w.row_version=$4
 AND w.state='blocked' AND w.session_id IS NULL AND r.workspace_id=w.workspace_id
 AND r.collection='tickets' AND r.source_id=w.id::text AND r.record->>'project_id'=w.project_id::text
 AND r.record->>'state'='in_progress' AND r.record->>'active_execution_id' IS NOT NULL
 AND (r.record->>'assignment_epoch')::bigint=w.assignment_epoch AND (r.record->>'row_version')::bigint=w.row_version`, a.WorkspaceID, a.ProjectID, a.ID, version)
	if err == nil && tag.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	return err
}

type Requirements struct {
	Milestone     *MilestoneScope
	GoalReference *struct{ Applicable bool } `json:"goal_reference"`
	Inherited     string                     `json:"inherited_target"`
	Ready         *bool
	Leaf          bool
	Ticket        struct {
		Branch     string `json:"work_branch"`
		Target     string `json:"target_branch"`
		Type       string
		Gate       string `json:"completion_gate"`
		Definition struct {
			Goal       string
			GoalSource string `json:"goal_source"`
			Acceptance []struct {
				ID           string
				Required     bool
				Verification string
				Check        *CheckTarget
			}
		}
	}
}

func (r Requirements) Check(summary string, evidence map[string]string) bool {
	if r.Ready == nil || !*r.Ready || !r.Leaf || !(r.Ticket.Type == "general" && r.Ticket.Gate == "work_completed" || r.Ticket.Type == "code" && r.Ticket.Gate == "merged") || strings.TrimSpace(summary) == "" || len(summary) > 2048 || len(evidence) == 0 {
		return false
	}
	matched, valid := r.goalEvidence(evidence)
	if !valid {
		return false
	}
	for _, c := range r.Ticket.Definition.Acceptance {
		if needsOwner(c.Verification) && c.Required {
			return false
		}
		v, ok := evidence[c.ID]
		if !ok && c.Required || ok && strings.TrimSpace(v) == "" {
			return false
		}
		if ok {
			matched++
		}
	}
	return matched == len(evidence)
}

type VerifiedDelivery struct {
	MilestoneResult string `json:",omitempty"`
	Branch          string `json:",omitempty"`
	BindingRevision uint64 `json:",omitempty"`
	Snapshot        string `json:",omitempty"`
	Repository      int64
	Target          string
	Merges          json.RawMessage
	Result          string
}

func (q *Queries) CompleteRemote(ctx context.Context, a RemoteContextParams, current RemoteContextRow, sid, run uuid.UUID, summary string, evidence map[string]string, delivery *VerifiedDelivery) error {
	var req Requirements
	if json.Unmarshal([]byte(current.CanonicalJson), &req) != nil {
		return ErrInvalidCommand
	}
	if req.Ticket.Type == "code" {
		if delivery == nil || delivery.Repository <= 0 || delivery.Result == "" || len(delivery.Merges) == 0 {
			return ErrInvalidCommand
		}
	} else if delivery != nil {
		return ErrInvalidCommand
	}
	if !req.Check(summary, evidence) {
		return ErrInvalidCommand
	}
	_, err := q.lockLiveSession(ctx, lockLiveSessionParams{WorkspaceID: a.WorkspaceID, ProjectID: a.ProjectID, ID: sid})
	if err != nil {
		return err
	}
	initial, err := q.CheckRun(ctx, a, sid, run, current.SnapshotID)
	if err != nil {
		return err
	}
	var ok bool
	err = q.db.QueryRow(ctx, `SELECT true FROM ticket_work t JOIN executions e USING(workspace_id,project_id)
 WHERE t.workspace_id=$1 AND t.project_id=$2 AND t.id=$3 AND t.row_version=$4
 AND e.ticket_id=t.id AND e.id=$5 AND e.snapshot_id=$6 AND e.session_id=$7 AND e.state='active'
 AND t.session_id=e.session_id AND t.assignment_epoch=e.assignment_epoch AND t.state='in_progress'
 FOR UPDATE OF t,e`, a.WorkspaceID, a.ProjectID, a.ID, current.RowVersion, run, initial, sid).Scan(&ok)
	if err != nil {
		return err
	}
	payload := map[string]any{"summary": summary, "evidence": evidence, "snapshot_id": current.SnapshotID}
	if delivery != nil {
		payload["git"] = delivery
		payload["result_commit"] = delivery.Result
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = q.submitResult(ctx, submitResultParams{WorkspaceID: a.WorkspaceID, ProjectID: a.ProjectID, SessionID: sid, ExecutionID: run, ResultID: uuid.New(), Payload: data})
	if err != nil {
		return err
	}
	return nil
}

func samePublishedContent(a, b string) bool {
	normalize := func(raw string) string {
		var obj map[string]json.RawMessage
		if json.Unmarshal([]byte(raw), &obj) != nil {
			return ""
		}
		type doc map[string]json.RawMessage
		var instruction doc
		var specs []doc
		if json.Unmarshal(obj["instruction"], &instruction) != nil || instruction == nil || json.Unmarshal(obj["specs"], &specs) != nil {
			return ""
		}
		delete(instruction, "revision")
		if instruction["sha256"] != nil {
			delete(instruction, "body")
		}
		delete(instruction, "body_bytes")
		for _, spec := range specs {
			delete(spec, "revision")
			if spec["sha256"] != nil {
				delete(spec, "body")
			}
			delete(spec, "body_bytes")
		}
		obj["instruction"], _ = json.Marshal(instruction)
		obj["specs"], _ = json.Marshal(specs)
		result, _ := json.Marshal(obj)
		return string(result)
	}
	x := normalize(a)
	return x != "" && x == normalize(b)
}
