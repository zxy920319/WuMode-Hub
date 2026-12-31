package postgres

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"strings"
)

func (q *Queries) CloseGroups(ctx context.Context, a RemoteContextParams, expected RemoteContextRow, sid uuid.UUID, summary string, evidence map[string]string, delivery *VerifiedDelivery) error {
	return q.closeGroup(ctx, a, expected, sid, summary, evidence, delivery, false, false)
}

// CloseFinishedParent records status only, without certifying a parent PR.
func (q *Queries) CloseFinishedParent(ctx context.Context, a RemoteContextParams, expected RemoteContextRow, sid uuid.UUID, summary string, evidence map[string]string) error {
	return q.closeGroup(ctx, a, expected, sid, "Parent closure · status only · "+summary, evidence, nil, true, false)
}

func (q *Queries) closeGroup(ctx context.Context, a RemoteContextParams, expected RemoteContextRow, sid uuid.UUID, summary string, evidence map[string]string, delivery *VerifiedDelivery, statusOnly, milestone bool) error {
	if strings.TrimSpace(summary) == "" {
		return ErrInvalidCommand
	}
	if evidence == nil {
		evidence = map[string]string{}
	}
	// Serialize membership changes before locking the parent and its children.
	var project uuid.UUID
	if err := q.db.QueryRow(ctx, "SELECT id FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived FOR UPDATE", a.WorkspaceID, a.ProjectID).Scan(&project); err != nil {
		return err
	}
	var version int64
	var raw []byte
	err := q.db.QueryRow(ctx, TicketView+`SELECT t.row_version,coalesce(e.ticket,r.record,json_build_object('type',cap.task_type,'completion_gate','work_completed'))
 FROM ticket_work t LEFT JOIN edits e ON e.ticket_id=t.id
 LEFT JOIN workspace_evidence r ON r.workspace_id=$1 AND r.collection='tickets' AND r.source_id=t.id::text AND r.record->>'project_id'=$2::uuid::text
 LEFT JOIN owner_captures cap ON cap.workspace_id=$1 AND cap.project_id=$2 AND cap.id=t.id
 WHERE t.workspace_id=$1 AND t.project_id=$2 AND t.id=$3 AND t.session_id IS NULL AND t.state IN ('todo','in_progress')
 AND (r.record IS NOT NULL OR cap.id IS NOT NULL) AND NOT EXISTS(SELECT FROM executions x WHERE x.workspace_id=$1 AND x.project_id=$2 AND x.ticket_id=$3 AND x.state='active')
 FOR UPDATE OF t`, a.WorkspaceID, a.ProjectID, a.ID).Scan(&version, &raw)
	if err != nil {
		return err
	}
	if version != expected.RowVersion {
		return pgx.ErrNoRows
	}
	var ticket struct {
		Type       string
		Gate       string `json:"completion_gate"`
		Archived   bool
		Hidden     bool `json:"board_archive"`
		Definition struct {
			Acceptance []struct {
				ID           string
				Required     bool
				Verification string
			}
		}
	}
	if err = json.Unmarshal(raw, &ticket); err != nil {
		return err
	}
	if ticket.Archived || ticket.Hidden {
		return pgx.ErrNoRows
	}
	if statusOnly {
		if delivery != nil {
			return ErrInvalidCommand
		}
	} else if milestone && ticket.Type == "milestone" {
		// Only finalizeScope can provide the verified collective receipt.
	} else if ticket.Type == "code" && ticket.Gate == "merged" {
		if delivery == nil || delivery.Repository <= 0 || delivery.BindingRevision == 0 || delivery.Snapshot != expected.SnapshotID.String() || delivery.Result == "" || len(delivery.Merges) == 0 {
			return ErrInvalidCommand
		}
	} else if ticket.Type != "general" || ticket.Gate != "work_completed" || delivery != nil {
		return pgx.ErrNoRows
	}
	var req Requirements
	if err := json.Unmarshal([]byte(expected.CanonicalJson), &req); err != nil {
		return err
	}
	if _, ok := req.goalEvidence(evidence); !ok {
		return ErrInvalidCommand
	}
	for _, ac := range ticket.Definition.Acceptance {
		if !statusOnly && ac.Required && (strings.TrimSpace(evidence[ac.ID]) == "" || needsOwner(ac.Verification)) {
			return pgx.ErrNoRows
		}
	}
	query := parentResults
	args := []any{a.WorkspaceID, a.ProjectID, a.ID}
	if statusOnly {
		query = closureRows
		args = append(args, evidence)
	}
	rows, err := q.db.Query(ctx, query, args...)
	if err != nil {
		return err
	}
	children := map[string]string{}
	var id, result string
	_, err = pgx.ForEachRow(rows, []any{&id, &result}, func() error {
		if result == "" {
			if statusOnly {
				return DeliveryGap("unresolved descendant: " + id)
			}
			return pgx.ErrNoRows
		}
		children[id] = result
		return nil
	})
	if err != nil {
		return err
	}
	if statusOnly {
		for key := range evidence {
			if id, ok := strings.CutPrefix(key, "consolidated."); ok && !strings.HasPrefix(children[id], "consolidated:") {
				return DeliveryGap("invalid consolidation: " + id)
			}
		}
	}
	if len(children) == 0 {
		return pgx.ErrNoRows
	}
	current, err := q.LiveContext(ctx, a)
	if err != nil {
		return err
	}
	if current.SnapshotID != expected.SnapshotID || current.RowVersion != version {
		return pgx.ErrNoRows
	}
	_, err = q.db.Exec(ctx, `INSERT INTO group_decisions(workspace_id,project_id,ticket_id,session_id,summary,evidence,children,version,git) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, a.WorkspaceID, a.ProjectID, a.ID, sid, summary, evidence, children, version+1, delivery)
	if err != nil {
		return err
	}
	var updated int64
	err = q.db.QueryRow(ctx, "UPDATE ticket_work SET state='done',row_version=row_version+1 WHERE workspace_id=$1 AND project_id=$2 AND id=$3 AND row_version=$4 RETURNING row_version", a.WorkspaceID, a.ProjectID, a.ID, version).Scan(&updated)
	if err == nil && updated != expected.RowVersion+1 {
		return pgx.ErrNoRows
	}
	return err
}

// GroupCommits uses the same direct result identities as the closure snapshot.
// Missing evidence on a code child cannot be supplied by the parent request.
func (q *Queries) GroupCommits(ctx context.Context, t RemoteContextParams, repo int64, branch string) ([]string, error) {
	rows, err := q.db.Query(ctx, BoardView+`
 SELECT child.outcome,coalesce(ed.ticket->>'type',r.record->>'type',cap.task_type,'general'),
 coalesce(g.git,er.payload::jsonb->'git')
 FROM (`+parentResultRows+`) child
 LEFT JOIN edits ed ON ed.ticket_id=child.child_id::uuid
 LEFT JOIN owner_captures cap ON cap.workspace_id=$1 AND cap.project_id=$2 AND cap.id=child.child_id::uuid
 LEFT JOIN workspace_evidence r ON r.workspace_id=$1 AND r.collection='tickets' AND r.source_id=child.child_id
 LEFT JOIN group_decisions g ON g.workspace_id=$1 AND g.project_id=$2 AND g.ticket_id=child.child_id::uuid AND g.id::text=child.outcome
 LEFT JOIN execution_results er ON er.workspace_id=$1 AND er.project_id=$2 AND er.id::text=child.outcome
 ORDER BY child.child_id`, t.WorkspaceID, t.ProjectID, t.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var commits []string
	for rows.Next() {
		var outcome, kind string
		var raw []byte
		if err := rows.Scan(&outcome, &kind, &raw); err != nil {
			return nil, err
		}
		if outcome == "" {
			return nil, pgx.ErrNoRows
		}
		if outcome == "cancelled" || outcome == "closed_as_is" {
			continue
		}
		if kind != "code" && len(raw) == 0 {
			continue
		}
		var git VerifiedDelivery
		if json.Unmarshal(raw, &git) != nil || git.Repository != repo || git.Target != branch || git.Result == "" {
			return nil, pgx.ErrNoRows
		}
		var merges []struct {
			Result string `json:"result"`
		}
		if json.Unmarshal(git.Merges, &merges) != nil || len(merges) == 0 || merges[len(merges)-1].Result != git.Result {
			return nil, pgx.ErrNoRows
		}
		for _, merge := range merges {
			commits = append(commits, merge.Result)
		}
	}
	return commits, rows.Err()
}

// Lock the whole tree in stable order. Manual completion remains a status,
// while absorbed work needs an explicit sibling and its immutable result.
// The join uses the requirements at completion, never a later title or edit.
const closureRows = BoardView + `, descendants AS (
 WITH RECURSIVE tree(id) AS (
  SELECT ticket_id FROM board_links WHERE parent_ticket_id=$3
  UNION SELECT l.ticket_id FROM board_links l JOIN tree d ON d.id=l.parent_ticket_id
 ) SELECT id FROM tree)
 SELECT t.id::text,CASE
 WHEN t.id=$3 OR EXISTS(SELECT FROM executions x WHERE (x.workspace_id,x.project_id,x.ticket_id)=(t.workspace_id,t.project_id,t.id) AND x.state='active')
 OR EXISTS(SELECT FROM outstanding_defects f WHERE (f.workspace_id,f.project_id,f.ticket_id)=(t.workspace_id,t.project_id,t.id)) THEN ''
 WHEN t.state='done' THEN 'done:v'||t.row_version
 WHEN t.state='cancelled' AND src.ticket->>'board_archive'='true' AND src.ticket->>'board_state'='cancelled'
 AND NOT EXISTS(SELECT FROM board_links sub WHERE sub.parent_ticket_id=t.id)
 AND proof.id IS NOT NULL THEN 'consolidated:v'||t.row_version||':'||proof.id||':'||proof.result
 ELSE '' END
 FROM descendants d JOIN ticket_work t ON t.id=d.id
 JOIN board_links link ON link.ticket_id=t.id
 LEFT JOIN edits src ON src.ticket_id=t.id
 LEFT JOIN LATERAL (
  SELECT dst.id::text, r.id::text AS result
  FROM board_links sibling JOIN ticket_work dst ON (dst.workspace_id,dst.project_id,dst.id)=($1,$2,sibling.ticket_id)
  JOIN executions e ON (e.workspace_id,e.project_id,e.ticket_id,e.assignment_epoch)=(dst.workspace_id,dst.project_id,dst.id,dst.assignment_epoch)
  JOIN execution_results r ON (r.workspace_id,r.project_id,r.execution_id)=($1,$2,e.id)
  JOIN context_snapshots s ON (s.workspace_id,s.project_id,s.ticket_id)=($1,$2,dst.id) AND s.id::text=r.payload->>'snapshot_id'
  CROSS JOIN LATERAL (SELECT src.ticket->'definition' AS old, s.canonical_json::json#>'{ticket,definition}' AS accepted) defs
  WHERE sibling.parent_ticket_id=link.parent_ticket_id AND dst.state='done' AND e.state='completed'
  AND dst.id::text=($4::jsonb->>('consolidated.'||t.id::text))
  AND coalesce(old->>'goal','')=coalesce(accepted->>'goal','')
  AND coalesce(old->>'goal_source','')=coalesce(accepted->>'goal_source','')
  AND EXISTS(SELECT FROM json_array_elements(old->'acceptance') ac WHERE ac->>'required'='true')
  AND NOT EXISTS(
   SELECT ac::jsonb-'id' FROM json_array_elements(old->'acceptance') ac WHERE ac->>'required'='true'
   EXCEPT ALL
   SELECT ac::jsonb-'id' FROM json_array_elements(accepted->'acceptance') ac
   WHERE ac->>'required'='true' AND btrim(r.payload->'evidence'->>(ac->>'id'))<>''
  )
 ) proof ON t.state='cancelled'
 WHERE t.workspace_id=$1 AND t.project_id=$2 ORDER BY t.id FOR UPDATE OF t`
