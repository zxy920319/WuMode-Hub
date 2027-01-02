package postgres

import (
	"encoding/json"
	"reflect"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type editKind uint8

const (
	editContent editKind = iota
	editCreate
	editParent
	editArchive
	editType
	editLane
	editPosition
)

type editIntent struct {
	kind                          editKind
	contentOnly, preserveState    bool
	reviewAncestors, requiresLeaf bool
}

// A full editor submission can combine content with parent, archive or state
// changes. Only sparse commands may leave the existing content untouched.
// Tags omitted and an explicit empty tag list have different meanings.
func (e BoardEdit) intent() editIntent {
	sparse := !e.Create && e.Placement == nil && e.Rank == nil && e.Due == nil && e.State == "" &&
		e.Title == "" && e.Goal == nil && e.GoalSource == nil && e.Description == "" && e.Priority == "" && e.Tags == nil
	standalone := sparse && !e.Move && e.Parent == nil && len(e.Reopen) == 0
	var i editIntent
	switch {
	case e.Placement != nil && (e.Placement.Lane != "" || e.Placement.SourceLane != ""):
		i.kind = editLane
	case e.Placement != nil:
		i.kind = editPosition
	case e.Create:
		i.kind = editCreate
	case sparse && e.Move && e.Plan == nil && e.Archived == nil:
		i.kind = editParent
	case standalone && e.Archived != nil && e.Plan == nil:
		i.kind = editArchive
	case standalone && e.Archived == nil && e.Plan != nil && e.Plan.Type != "" && reflect.DeepEqual(*e.Plan, BoardPlan{Type: e.Plan.Type}):
		i.kind = editType
	default:
		i.kind = editContent
	}
	i.contentOnly = !e.Create && !e.Move && e.Placement == nil && e.State == "" && e.Archived == nil && e.Rank == nil
	i.preserveState = i.contentOnly || i.kind == editParent || i.kind == editArchive
	i.reviewAncestors = e.Parent != nil && (i.kind == editParent || e.Create && e.State != "cancelled" && (e.Archived == nil || !*e.Archived))
	i.requiresLeaf = (e.Move && i.kind != editParent) || e.Placement != nil || (e.Archived != nil && *e.Archived && i.kind != editArchive)
	return i
}
func (i editIntent) writesContent() bool { return i.kind == editContent || i.kind == editCreate }

// Position-only commands return before snapshot creation. For edits with a
// snapshot, task and row revisions advance independently of requirement changes.
func (i editIntent) writeVersions(ticket map[string]json.RawMessage, rowVersion, version int64, state string, changed []string) {
	ticket["task_version"], _ = json.Marshal(version + 1)
	// Keep the version of the last lifecycle event across consecutive edits.
	origin := rowVersion
	if i.preserveState {
		var row, prior int64
		if json.Unmarshal(ticket["board_row_version"], &row) == nil && row == rowVersion && json.Unmarshal(ticket["board_state_version"], &prior) == nil && prior > 0 {
			origin = prior
		}
		// Neither a move nor archiving changes the accepted result.
		if (i.kind == editParent || i.kind == editArchive) && state == "done" {
			var result int64
			if row != rowVersion || json.Unmarshal(ticket["board_result_version"], &result) != nil || result <= 0 {
				result = rowVersion
			}
			ticket["board_result_version"], _ = json.Marshal(result)
		} else {
			delete(ticket, "board_result_version")
		}
		ticket["board_row_version"], _ = json.Marshal(rowVersion + 1)
		ticket["board_state_version"], _ = json.Marshal(origin)
	}
	// Keep a separate monotone requirement version across tag and presentation edits.
	for _, field := range changed {
		switch field {
		case "title", "description", "goal", "scope", "acceptance", "depends_on_ids", "dependency_gates", "spec_ids", "out_of_scope", "board_parent", "goal_source", "type":
			ticket["automation_requirement"], _ = json.Marshal(rowVersion + 1)
		}
	}
}

// Reopening is part of the parent change. Check the exact locked chain even
// when a caller retries a confirmation that was valid for a previous version.
func (impact *ReopenRequired) checkConfirmation(confirmed map[uuid.UUID]int64, allowed bool) error {
	for _, parent := range impact.Ancestors {
		if !allowed || confirmed[parent.ID] != parent.Version {
			return impact
		}
	}
	if len(confirmed) == len(impact.Ancestors) {
		return nil
	}
	if len(impact.Ancestors) == 0 {
		return pgx.ErrNoRows
	}
	return impact
}
