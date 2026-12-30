package main

import (
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
	"testing"
)

func TestSourceProjection(t *testing.T) {
	v := &db.MemoryView{Project: knowledge.Project{ID: "pid", Slug: "wumode-hub", Aliases: []string{"other-space-hub"}}, Commit: "current", Documents: map[string]knowledge.Document{"d": {ID: "d", Scope: "space", Path: "data/spaces/wumode/DESIGN.md"}}}
	build := func(q string) sourceList {
		s := sourceList{Status: map[string]string{}, Entries: []sourceEntry{{Source: "hub", Kind: "project", ID: "pid"}, {Source: "git", Kind: "file", ID: "42/DESIGN.md", Path: "DESIGN.md"}, {Source: "git", Kind: "file", ID: "42/api/README.md", Path: "api/README.md"}}}
		s.addMemory(v)
		s.selectEntries(sourceQuery{Query: q})
		return s
	}
	for q, n := range map[string]int{"other-space-hub": 1, "wumode-hub": 1, "DESIGN.md": 2, "README.md": 1} {
		s := build(q)
		if len(s.Entries) != n || s.Index != "current" {
			t.Fatal(q, s)
		}
	}
	v.Documents = nil
	if s := build("DESIGN.md"); len(s.Entries) != 1 || s.Entries[0].Source != "git" {
		t.Fatal(s)
	}
	s := sourceList{Status: map[string]string{}, Entries: []sourceEntry{{Source: "hub", Kind: "instruction", ID: "i"}, {Source: "hub", Kind: "instruction", ID: "j"}}}
	s.selectEntries(sourceQuery{})
	if s.Status["hub"] != "conflict" {
		t.Fatal(s)
	}
}
