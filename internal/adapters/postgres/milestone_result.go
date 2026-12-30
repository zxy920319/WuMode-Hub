package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

type MilestoneCode struct {
	ResultCommit string   `json:"result_commit,omitempty"`
	ChangedPaths []string `json:"changed_paths,omitempty"`
	UnitTests    *struct {
		Status   string `json:"status"`
		Command  string `json:"command"`
		Evidence string `json:"evidence"`
	} `json:"unit_tests,omitempty"`
}

type MilestoneEvidence struct {
	MilestoneCode
	Type       string            `json:"type"`
	Repository int64             `json:"github_id,omitempty"`
	Branch     string            `json:"branch,omitempty"`
	Target     string            `json:"target_branch,omitempty"`
	BaseCommit string            `json:"base_commit,omitempty"`
	Summary    string            `json:"summary"`
	Evidence   map[string]string `json:"evidence"`
}

type MilestoneResult struct {
	MilestoneEvidence
	ID         uuid.UUID `json:"id"`
	Ticket     uuid.UUID `json:"ticket_id"`
	Milestone  uuid.UUID `json:"milestone_id"`
	Snapshot   uuid.UUID `json:"snapshot_id"`
	Execution  uuid.UUID `json:"execution_id"`
	Version    int64     `json:"version"`
	RecordedAt time.Time `json:"recorded_at"`
}

type MilestoneResultView struct {
	Completed   bool              `json:"completed,omitempty"`
	Integration *IntegrationCheck `json:"integration,omitempty"`
	Current     *MilestoneResult  `json:"current"`
	History     []MilestoneResult `json:"history"`
	Status      string            `json:"status,omitempty"`
}

var handoffSHA = regexp.MustCompile("^[0-9a-f]{40}$")

func (e *MilestoneEvidence) checkCode(raw, report json.RawMessage, r Requirements, binding repository.Binding) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&e.MilestoneCode) != nil {
		return ErrInvalidCommand
	}
	var checkout struct {
		Repository int64  `json:"github_id"`
		Branch     string `json:"branch"`
		Base       string `json:"base_commit"`
	}
	if json.Unmarshal(report, &checkout) != nil || checkout.Repository != binding.Remote.ID || checkout.Branch != r.Ticket.Branch ||
		!handoffSHA.MatchString(checkout.Base) || strings.Trim(checkout.Base, "0") == "" {
		return ErrInvalidCommand
	}
	e.Repository, e.Branch, e.Target, e.BaseCommit = checkout.Repository, checkout.Branch, r.EffectiveTarget(binding.Branch), checkout.Base
	if !handoffSHA.MatchString(e.ResultCommit) || strings.Trim(e.ResultCommit, "0") == "" || e.ResultCommit == e.BaseCommit || len(e.ChangedPaths) == 0 {
		return ErrInvalidCommand
	}
	for _, path := range e.ChangedPaths {
		if !fs.ValidPath(path) || strings.TrimSpace(path) == "" || path == "." || strings.ContainsAny(path, "\\:\x00") {
			return ErrInvalidCommand
		}
	}
	if t := e.UnitTests; t == nil || t.Status != "passed" || strings.TrimSpace(t.Command) == "" || strings.TrimSpace(t.Evidence) == "" {
		return DeliveryGap("provide passing unit tests with command and evidence")
	}
	return nil
}

// SubmitMilestoneResult runs inside ExecuteOnce under the project lock. Close
// only the current participation. No done transition or delivery receipt.
func (q *Queries) SubmitMilestoneResult(ctx context.Context, a RemoteContextParams, current RemoteContextRow, sid uuid.UUID, in remote.Request, r Requirements) (MilestoneResult, error) {
	var result MilestoneResult
	var scope struct {
		Milestone struct {
			ID uuid.UUID `json:"ticket_id"`
		}
	}
	if json.Unmarshal([]byte(current.CanonicalJson), &scope) != nil || scope.Milestone.ID == uuid.Nil || scope.Milestone.ID == a.ID || in.Execution == uuid.Nil || len(in.Merges) > 0 {
		return result, ErrInvalidCommand
	}
	// The collective goal is evaluated at the milestone. Preserve every AC,
	// including runtime checks and explicit owner confirmation.
	r.Ticket.Definition.Goal, r.Ticket.Definition.GoalSource = "", ""
	if err := q.CheckOutcome(ctx, a, r, sid, current.SnapshotID, in.Evidence); err != nil {
		return result, err
	}
	if !r.Check(in.Summary, in.Evidence) {
		return result, ErrInvalidCommand
	}
	if _, err := q.lockLiveSession(ctx, lockLiveSessionParams{WorkspaceID: a.WorkspaceID, ProjectID: a.ProjectID, ID: sid}); err != nil {
		return result, err
	}
	if _, err := q.CheckRun(ctx, a, sid, in.Execution, current.SnapshotID); err != nil {
		return result, err
	}
	result = MilestoneResult{ID: uuid.New(), Ticket: a.ID, Milestone: scope.Milestone.ID, Snapshot: current.SnapshotID, Execution: in.Execution, Version: current.RowVersion + 1}
	result.Type, result.Summary, result.Evidence = r.Ticket.Type, in.Summary, in.Evidence
	if r.Ticket.Type == "code" {
		binding, err := q.CurrentBinding(ctx, a.WorkspaceID, a.ProjectID)
		if errors.Is(err, repository.ErrUnbound) {
			return result, ErrInvalidCommand
		}
		if err != nil {
			return result, err
		}
		run, err := q.GetExecution(ctx, GetExecutionParams{WorkspaceID: a.WorkspaceID, ProjectID: a.ProjectID, ID: in.Execution})
		if err != nil {
			return result, err
		}
		if err = result.checkCode(in.Task, run.WorkspaceReport, r, binding); err != nil {
			return result, err
		}
	} else if len(in.Task) > 0 {
		return result, ErrInvalidCommand
	}
	payload, err := json.Marshal(result.MilestoneEvidence)
	if err != nil {
		return result, err
	}
	err = q.db.QueryRow(ctx, `WITH released AS (
 UPDATE ticket_work t SET session_id=NULL,row_version=t.row_version+1
 FROM executions e WHERE (t.workspace_id,t.project_id,t.id,t.session_id,t.row_version)=($1,$2,$3,$4,$5)
 AND (e.workspace_id,e.project_id,e.ticket_id,e.session_id,e.assignment_epoch)=(t.workspace_id,t.project_id,t.id,t.session_id,t.assignment_epoch)
 AND t.state='in_progress' AND e.id=$6 AND e.state='active' RETURNING e.id,t.row_version
 ), finished AS (
 UPDATE executions e SET state='completed',ended_at=clock_timestamp()
 FROM released r WHERE (e.workspace_id,e.project_id,e.id)=($1,$2,r.id) AND e.state='active' RETURNING e.id,r.row_version
 )
 INSERT INTO milestone_results(workspace_id,project_id,id,ticket_id,milestone_id,execution_id,snapshot_id,version,payload)
 SELECT $1,$2,$7,$3,$8,id,$9,row_version,$10 FROM finished RETURNING recorded_at`,
		a.WorkspaceID, a.ProjectID, a.ID, sid, current.RowVersion, in.Execution, result.ID, result.Milestone, result.Snapshot, payload).Scan(&result.RecordedAt)
	return result, err
}

// MilestoneResults never falls back to an older result after a new claim,
// requirement edit or reparenting. A new snapshot may not exist on a read.
func (q *Queries) MilestoneResults(ctx context.Context, a RemoteContextParams) (MilestoneResultView, error) {
	view := MilestoneResultView{History: []MilestoneResult{}}
	live, err := q.resolveContext(ctx, a, false)
	if err != nil && !(errors.Is(err, pgx.ErrNoRows) && live.CanonicalJson != "") {
		return view, err
	}
	rows, err := q.db.Query(ctx, `SELECT m.id,m.milestone_id,m.execution_id,m.snapshot_id,m.version,m.recorded_at,m.payload,
 CASE WHEN m.version+1=$4 AND m.snapshot_id<>$5 THEN s.canonical_json ELSE '' END,
 EXISTS (SELECT FROM execution_results er WHERE (er.workspace_id,er.project_id,er.execution_id)=($1,$2,m.execution_id)
 AND er.payload->>'milestone_child'='true' AND er.payload->>'implementation_id'=m.id::text)
 FROM milestone_results m JOIN context_snapshots s
 ON (s.workspace_id,s.project_id,s.ticket_id,s.id)=(m.workspace_id,m.project_id,m.ticket_id,m.snapshot_id)
 WHERE m.workspace_id=$1 AND m.project_id=$2 AND m.ticket_id=$3 ORDER BY m.version DESC`, a.WorkspaceID, a.ProjectID, a.ID, live.RowVersion, live.SnapshotID)
	if err != nil {
		return view, err
	}
	defer rows.Close()
	for rows.Next() {
		result := MilestoneResult{Ticket: a.ID}
		var previous string
		var completed bool
		if err = rows.Scan(&result.ID, &result.Milestone, &result.Execution, &result.Snapshot, &result.Version, &result.RecordedAt, &result.MilestoneEvidence, &previous, &completed); err != nil {
			return view, err
		}
		// Closing the containing board changes readiness, not the accepted
		// contribution. An open handoff still requires the exact snapshot.
		closed := live.State == "done" && completed && live.RowVersion == result.Version+1
		view.Completed = view.Completed || closed
		open := live.State == "in_progress" && live.RowVersion == result.Version && live.SnapshotID == result.Snapshot
		if open || closed && (live.SnapshotID == result.Snapshot || sameCompletedInputs(previous, live.CanonicalJson)) {
			view.Current = &result
			view.Status = "pending_integration"
		}
		view.History = append(view.History, result)
	}
	if err = rows.Err(); err != nil {
		return view, err
	}
	if r := view.Current; r != nil {
		var defect bool
		if err = q.db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM outstanding_defects WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3)
 OR EXISTS(SELECT FROM milestone_reviews WHERE workspace_id=$1 AND project_id=$2 AND milestone_id=$4 AND body->>'issue'='ticket'
 AND body->>'ticket_id'=$3::uuid::text AND body->>'result_id'=$5)`, a.WorkspaceID, a.ProjectID, a.ID, r.Milestone, r.ID.String()).Scan(&defect); err != nil {
			return view, err
		}
		if defect {
			view.Current = nil
			view.Status = "repair"
			return view, nil
		}
		if r.ResultCommit == "" {
			view.Status = "implemented"
			return view, nil
		}
		var proof IntegrationCheck
		err = q.db.QueryRow(ctx, `SELECT i.body FROM milestone_integrations i
 JOIN milestone_baselines b ON (b.workspace_id,b.project_id,b.milestone_id,b.revision)=(i.workspace_id,i.project_id,$4,i.revision)
 WHERE i.workspace_id=$1 AND i.project_id=$2 AND i.result_id=$3 AND i.revision=(SELECT max(revision) FROM milestone_baselines WHERE workspace_id=$1 AND project_id=$2 AND milestone_id=$4)`, a.WorkspaceID, a.ProjectID, r.ID, r.Milestone).Scan(&proof)
		if err == nil {
			view.Integration = &proof
			view.Status = "integrated"
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return view, err
		}
	}
	return view, nil
}

// A consumer may already have completed against a handoff when its
// producer closes. Match that exact immutable ID and commit; never excuse
// a replaced dependency, changed gate or different requirements.
func sameCompletedInputs(previous, current string) bool {
	decode := func(raw string) map[string]any {
		var fields map[string]any
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.UseNumber()
		if dec.Decode(&fields) != nil {
			return nil
		}
		delete(fields, "ready")
		deps, _ := fields["dependencies"].([]any)
		for _, d := range deps {
			dep, _ := d.(map[string]any)
			if dep["state"] != "in_progress" || dep["implementation_id"] == nil || dep["completion_id"] != nil || dep["requires"] != nil {
				continue
			}
			dep["state"], dep["completion_id"] = "done", dep["implementation_id"]
			for _, k := range []string{"implementation_id", "availability", "source_commit", "target_branch"} {
				delete(dep, k)
			}
		}
		return fields
	}
	before := decode(previous)
	return before != nil && reflect.DeepEqual(before, decode(current))
}
