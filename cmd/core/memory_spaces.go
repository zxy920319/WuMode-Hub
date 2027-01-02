package main

import (
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/memorydir"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
)

func spaceAction(action string) bool {
	return action == "architecture_update" || action == "space_list" || action == "space_preview" || action == "space_apply"
}

type spaceOption struct {
	ID, Name              string
	Documents             int
	Member, CharterSource bool
}

// Membership is a change to the shared registry. Never take a replacement
// registry, project ID or list of unrelated memberships from the client.
func (m *workSession) membership(in memoryCommand) (any, error) {
	ctx, tx, w, p := m.ctx, m.tx, m.ws, m.scope
	if m.memoryDir == "" && (m.memorySource == nil || m.localMemory == nil) {
		return nil, db.ErrMemoryUnavailable
	}
	idx := m.libraryIndex()
	if err := m.memoryReadiness(ctx, idx); err != nil {
		return nil, err
	}
	active, err := idx.Active(ctx)
	if err != nil {
		return nil, err
	}
	writable := m.memoryDir != ""
	if !writable {
		err = tx.QueryRow(ctx, `SELECT writable AND head=$2 AND NOT EXISTS
 (SELECT FROM memory_writes WHERE workspace_id=$1 AND state='pending')
 FROM memory_local_refs WHERE workspace_id=$1 AND source_id=$3 FOR SHARE`, w, active.CommitSha, idx.Source).Scan(&writable)
	}
	if err != nil {
		return nil, err
	}
	options, err := db.QueryRows(ctx, tx, pgx.RowToStructByPos[spaceOption], `WITH counts AS (
 SELECT space_id,count(*) AS total FROM memory_documents
 WHERE workspace_id=$1 AND snapshot_id=$2 AND scope='space' GROUP BY space_id)
 SELECT s.space_id,s.name,coalesce(counts.total,0),
 EXISTS(SELECT FROM memory_memberships m WHERE m.workspace_id=$1 AND m.snapshot_id=$2 AND m.space_id=s.space_id AND m.project_id=$3),
 EXISTS(SELECT FROM effective_space_charters c WHERE c.workspace_id=$1 AND c.source_id=$4 AND c.space_id=s.space_id AND c.source_project=$3)
 FROM memory_spaces s LEFT JOIN counts USING (space_id)
 WHERE s.workspace_id=$1 AND s.snapshot_id=$2 ORDER BY s.space_id`, w, active.ID, p, idx.Source)
	if err != nil {
		return nil, err
	}
	before, after := []string{}, []string{}
	remove, add := in.Origin == "", in.Space == ""
	for _, s := range options {
		if s.Member {
			before = append(before, s.ID)
			if s.ID == in.Origin {
				remove = !s.CharterSource
				continue
			}
			after = append(after, s.ID)
		} else if s.ID == in.Space {
			add = true
			after = append(after, s.ID)
		}
	}
	result := map[string]any{"Commit": active.CommitSha, "Writable": writable, "Spaces": options, "Before": before}
	if in.Action == "space_list" {
		history, err := m.jsonRows(`SELECT a.created_at AS "Time",a.actor AS "Actor",a.request_id AS "RequestID",
 a.result->>'Origin' AS "Origin",a.result->>'Space' AS "Space",w.commit_sha AS "Commit",w.state AS "State"
 FROM memory_actions a JOIN memory_writes w ON w.workspace_id=a.workspace_id AND w.project_id=a.scope_id
 AND w.commit_sha=a.result->>'Commit' AND w.actor=a.actor AND w.request_id=a.request_id
 WHERE a.workspace_id=$1 AND a.scope_id=$2 AND a.result->>'Operation'='space_apply'
 ORDER BY a.created_at DESC LIMIT 25 OFFSET $3`, w, p, in.Offset)
		if err != nil {
			return nil, err
		}
		result["History"] = history
		if m.owner {
			var target string
			if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT space_id FROM project_space_setup WHERE workspace_id=$1 AND project_id=$2),'')`, w, p).Scan(&target); err != nil {
				return nil, err
			}
			if target != "" {
				result["SetupSpace"] = target
			}
		}
		return result, nil
	}
	if !writable || active.CommitSha != in.Commit {
		return nil, conflictMemory
	}
	if !remove || !add || in.Origin == in.Space {
		return nil, badMemory
	}
	token := digest([]any{w, p, m.actor, m.session, idx.Source, active.CommitSha, options, in.Origin, in.Space})
	if in.Action == "space_preview" {
		result["After"] = after
		result["Preview"] = token
		return result, nil
	}
	if in.Decision != "explicit" || m.owner && !in.Confirm {
		return nil, deniedMemory
	}
	if token != in.Preview {
		return nil, conflictMemory
	}
	projects, err := db.QueryRows(ctx, tx, pgx.RowTo[uuid.UUID], "SELECT id FROM projects WHERE workspace_id=$1", w)
	if err != nil {
		return nil, err
	}

	var commit string
	if m.memoryDir != "" {
		tree, e := memorydir.Scan(ctx, m.memoryDir)
		if e != nil {
			return nil, e
		}
		if tree.Commit() != in.Commit {
			return nil, conflictMemory
		}
		files, e := knowledge.MembershipFiles(ctx, tree, projects, p, after)
		if e != nil {
			return nil, e
		}
		commit, err = m.stageFiles(in.Commit, files)
	} else {
		commit, err = m.localMemory.SetSpaces(ctx, in.Commit, projects, p, after)
	}
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO memory_writes(workspace_id,project_id,request_id,actor,lesson,revision,parent,commit_sha,path,state,fingerprint)
 VALUES($1,$2,$3,$4,$5,1,$6,$7,'registry/projects.yaml','pending',$8)`, w, p, in.RequestID, m.actor, uuid.New(), in.Commit, commit, token)
	if err != nil {
		return nil, err
	}
	return map[string]any{"Commit": commit, "Parent": in.Commit, "Before": before, "After": after, "Origin": in.Origin, "Space": in.Space, "Operation": in.Action, "Status": "saved_pending_index"}, nil
}
