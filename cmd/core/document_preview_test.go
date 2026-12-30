package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func pilotSources() sourceList {
	s := sourceList{Status: map[string]string{"hub": "ready", "memory": "ready", "git": "ready"}}
	for _, path := range []string{"DESIGN.md", "cmd/core/hub.css", "docs/interaction-standard.zh-CN.md", "AI-Collaboration-Board-Docs/FULL-SPEC.md", "AI-Collaboration-Board-Docs/docs/01-prd.md", "AI-Collaboration-Board-Docs/GLOSSARY.md", "api/README.md", "apps/web/README.md", "deploy/offline/README.md"} {
		s.Entries = append(s.Entries, sourceEntry{Source: "git", Path: path, ID: path, Kind: "file", Commit: "tip"})
	}
	for _, path := range []string{"data/spaces/wumode/architecture/ARCHITECTURE.md", "data/spaces/wumode/DESIGN.md", "data/spaces/wumode/collaboration.md"} {
		s.Entries = append(s.Entries, sourceEntry{Source: "memory", Path: path, ID: path, Commit: "index"})
	}
	s.Entries = append(s.Entries, sourceEntry{Source: "hub", Kind: "instruction", ID: "rules", Published: 7}, sourceEntry{Source: "hub", Kind: "spec", Title: "WuMode 文档体系与 Wish｜Document Registry", ID: "spec"}, sourceEntry{Source: "hub", Kind: "spec", ID: "d809c04a-42e7-4067-8016-a937ec3d4aa1"})
	return s
}
func TestPreviewSources(t *testing.T) {
	s := pilotSources()
	for _, tc := range []struct {
		q, state string
		count    int
	}{
		{"修改项目指令和交互规范", "preview", 2}, {"DESIGN.md", "clarify", 2}, {"帮我更新一下我们的架构文档", "preview", 1}, {"apps/web/README.md", "preview", 1}, {"修改 FULL-SPEC.md 的 PRD 章节", "preview", 2}, {"修改 Hub 弹窗设计", "preview", 2}, {"unknown", "clarify", 0},
	} {
		p := s.preview(tc.q)
		if p.State != tc.state || len(p.Items) != tc.count {
			t.Fatal(tc, p)
		}
		for _, x := range p.Items {
			if strings.HasSuffix(x.Path, "FULL-SPEC.md") && x.Role != "generated" {
				t.Fatal(x)
			}
		}
	}
	s.Status["memory"] = "stale"
	if p := s.preview("共享架构"); p.State != "unavailable" || len(p.Items) > 0 {
		t.Fatal(p)
	}
}

// Evaluator sends only requests and availability conditions, never labels.
func TestPreviewReplay(t *testing.T) {
	f := os.Getenv("WUMODE_PREVIEW_REQUESTS")
	if f == "" {
		t.Skip("optional frozen request set")
	}
	data, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	var requests []struct{ ID, Q, Mode string }
	if err = json.Unmarshal(data, &requests); err != nil {
		t.Fatal(err)
	}
	for _, x := range requests {
		s := pilotSources()
		if x.Mode != "online" {
			s.Entries = nil
			s.Status = map[string]string{"git": x.Mode, "memory": x.Mode, "hub": x.Mode}
		}
		p := s.preview(x.Q)
		line, _ := json.Marshal(p)
		t.Logf("PREDICT %s %s", x.ID, line)
	}
}
