package main

import (
	"context"
	"encoding/json"
	"errors"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
	"unicode/utf8"
)

var errMemoryBudget = errors.New("budget_exceeded")

func (req memoryRequest) buildContext(ctx context.Context, q *db.Queries, v *db.MemoryView) (memoryResult, error) {
	published, err := q.PublishedInstructions(ctx, v.Workspace, req.project)
	if err != nil {
		return nil, err
	}
	registry := knowledge.Registry{Projects: map[string]knowledge.Project{v.Project.ID: v.Project}}
	rules, err := registry.ResolveInstructions(knowledge.InstructionTarget{ProjectID: req.project.String(), RepositoryID: req.repository, ComponentID: req.component}, published)
	if err != nil {
		return nil, err
	}
	instructions := make([]memoryResult, 0, len(rules))
	for _, rule := range rules {
		origin := req.memoryFields(knowledge.Document{Scope: rule.Scope, ProjectID: rule.ProjectID, SpaceID: rule.SpaceID,
			RepositoryID: rule.RepositoryID, ComponentID: rule.ComponentID})["origin"]
		instructions = append(instructions, memoryResult{"origin": origin, "id": rule.ID, "version": rule.Version, "text": rule.Text})
	}
	encoded, err := json.Marshal(instructions)
	if err != nil {
		return nil, err
	}
	used := utf8.RuneCount(encoded) + 2 // Empty evidence array.
	if used > req.budget {
		return nil, errMemoryBudget
	}
	chunks, err := q.SearchMemory(ctx, v.Workspace, v.Snapshot, req.allowed(v), req.query, 50)
	if err != nil {
		return nil, err
	}
	evidence := []memoryResult{}
	truncated := false
	for _, c := range chunks {
		item := req.memoryPassage(v, c)
		data, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		cost := utf8.RuneCount(data)
		if len(evidence) > 0 {
			cost++
		} // JSON comma.
		if used+cost > req.budget {
			truncated = true
			continue
		}
		used += cost
		evidence = append(evidence, item)
	}
	return memoryResult{"instructions": instructions, "evidence": evidence, "tokens_used": used, "truncated": truncated, "tokenizer": knowledge.Tokenizer, "mode": db.MemoryMode}, nil
}
