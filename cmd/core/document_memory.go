package main

import (
	"context"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/localgit"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"go.yaml.in/yaml/v3"
	"strconv"
	"strings"
	"time"
)

// A project that merely reads a shared document cannot change the whole
// space. A delegated editor needs the established space source binding.
func (m *workSession) architectureAccess(in memoryCommand) error {
	if in.Decision != "explicit" || m.owner && !in.Confirm {
		return deniedMemory
	}
	if m.memoryDir == "" && (m.localMemory == nil || m.memorySource == nil) {
		return db.ErrMemoryUnavailable
	}
	if m.owner {
		return nil
	}
	idx := m.libraryIndex()
	var ok bool
	err := m.tx.QueryRow(m.ctx, `SELECT EXISTS(SELECT FROM effective_space_charters WHERE workspace_id=$1 AND source_id=$2 AND project_id=$3 AND source_project=$3 AND space_id='wumode')`, m.ws, idx.Source, m.scope).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return deniedMemory
	}
	return nil
}

func (m *workSession) updateArchitecture(in memoryCommand) (any, error) {
	ctx, w, p := m.ctx, m.ws, m.scope
	if in.Origin == "" || strings.TrimSpace(in.Note) == "" || strings.TrimSpace(in.Body) == "" || len(in.Body) > 512<<10 || in.Revision < 1 {
		return nil, badMemory
	}
	idx := m.libraryIndex()
	if err := m.memoryReadiness(ctx, idx); err != nil {
		return nil, err
	}
	v, err := idx.View(ctx, db.MemoryIdentity{Project: p, Device: m.device, Grant: m.grant}, true)
	if err != nil {
		return nil, err
	}
	d, ok := v.Documents[in.Origin]
	if !ok || d.Scope != "space" || d.SpaceID != "wumode" || d.Path != localgit.SharedArchitecture {
		return nil, deniedMemory
	}
	if m.memoryDir != "" {
		if in.Commit != v.Commit {
			return nil, conflictMemory
		}
	} else {
		progress, err := m.localProgress(ctx)
		if err != nil {
			return nil, err
		}
		if !progress.Writable || progress.Pending != "" || progress.Head != v.Commit || progress.GitHead != v.Commit || in.Commit != v.Commit {
			return nil, conflictMemory
		}
	}
	doc, err := db.New(m.tx).MemoryDocument(ctx, v, d.ID)
	if err != nil {
		return nil, err
	}
	header, old, ok := strings.Cut(strings.TrimPrefix(doc.Markdown, "---\n"), "\n---\n")
	var meta yaml.Node
	if !ok || yaml.Unmarshal([]byte(header), &meta) != nil || len(meta.Content) != 1 || meta.Content[0].Kind != yaml.MappingNode {
		return nil, badMemory
	}
	fields := meta.Content[0].Content
	var updated, revision bool
	for i := 0; i < len(fields); i += 2 {
		value := fields[i+1]
		switch fields[i].Value {
		case "revision":
			if value.Value != strconv.FormatInt(in.Revision, 10) {
				return nil, conflictMemory
			}
			value.Value = strconv.FormatInt(in.Revision+1, 10)
			revision = true
		case "updated_at":
			value.SetString(time.Now().UTC().Format(time.RFC3339))
			updated = true
		}
	}
	if !revision || !updated || strings.TrimSpace(old) == strings.TrimSpace(in.Body) {
		return nil, badMemory
	}
	front, err := yaml.Marshal(&meta)
	if err != nil {
		return nil, badMemory
	}
	data := append([]byte("---\n"), front...)
	data = append(data, []byte("---\n"+strings.ReplaceAll(in.Body, "\r\n", "\n"))...)
	var commit string
	if m.memoryDir != "" {
		commit, err = m.stageFiles(v.Commit, map[string][]byte{d.Path: data})
	} else {
		commit, err = m.localMemory.PrepareArchitecture(ctx, v.Commit, data, in.RequestID)
	}
	if err != nil {
		return nil, err
	}
	if err = m.validateCommit(commit); err != nil {
		return nil, badMemory
	}
	_, err = m.tx.Exec(ctx, `INSERT INTO memory_writes(workspace_id,project_id,request_id,actor,lesson,revision,parent,commit_sha,path,state,fingerprint)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'pending',$10)`, w, p, in.RequestID, m.actor, uuid.New(), in.Revision+1, v.Commit, commit, d.Path, digest(data))
	if err != nil {
		return nil, err
	}
	return map[string]any{"Commit": commit, "Parent": v.Commit, "Revision": in.Revision + 1, "Operation": in.Action, "Status": "saved_pending_index"}, nil
}

// A successful Git receipt alone does not establish visibility in the
// requesting project. Recheck all heads after publication and on retry.
func (s *ownerServer) checkArchitectureReceipt(ctx context.Context, c workCaller, r map[string]any) {
	r["Status"] = "saved_pending_index"
	if s.localMemory == nil || s.memorySource == nil {
		return
	}
	local, err := s.localProgress(ctx)
	if err != nil || local.Head != local.GitHead || local.Pending != "" {
		return
	}
	idx := s.store.MemoryIndex(s.memorySource.RepositoryID, s.memorySource.Branch)
	v, err := idx.View(ctx, db.MemoryIdentity{Project: c.project, Device: c.device, Grant: c.grant}, true)
	if err != nil || v.Commit != local.Head {
		return
	}
	for _, d := range v.Documents {
		if d.Path == localgit.SharedArchitecture {
			r["GitHead"], r["Head"], r["Active"] = local.GitHead, local.Head, v.Commit
			r["Status"] = "searchable"
			if r["Commit"] != v.Commit {
				r["Status"] = "head_advanced"
			}
			return
		}
	}
}
