package main

import (
	"encoding/json"
	"maps"
	"os"
	"reflect"
	"slices"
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

const (
	intentUI      = "docs/interaction-standard.zh-CN.md"
	intentArch    = "data/spaces/wumode/architecture/ARCHITECTURE.md"
	intentAPI     = "api/README.md"
	intentWeb     = "apps/web/README.md"
	intentOffline = "deploy/offline/README.md"
)

type intentCase struct {
	name, request, state string
	roles                map[string]string
}

func checkPreview(t *testing.T, s sourceList, tc intentCase) {
	t.Helper()
	p := s.preview(tc.request)
	type identity struct{ source, kind, id, path string }
	want, got := map[identity]string{}, map[identity]string{}
	for _, e := range s.Entries {
		if role, ok := tc.roles[e.ID]; ok {
			want[identity{e.Source, e.Kind, e.ID, e.Path}] = role
		}
	}
	if len(want) != len(tc.roles) {
		t.Fatal("missing test fixture", tc.roles)
	}
	for _, item := range p.Items {
		key := identity{item.Source, item.Kind, item.ID, item.Path}
		if _, ok := got[key]; ok {
			t.Errorf("duplicate %v", key)
		}
		got[key] = item.Role
		route := map[string]string{"git": "pull_request", "memory": "managed_memory", "hub": "draft"}[item.Source]
		if item.Role == "generated" {
			route = "regenerate"
		}
		if item.Why == "" || route == "" || item.Via != route || (p.State != "preview" && item.Role == "primary") {
			t.Errorf("invalid item %v %s %s %s", key, item.Role, item.Why, item.Via)
		}
	}
	if p.State != tc.state || !maps.Equal(want, got) || len(p.Items) != len(want) || (p.State == "clarify" && p.Question == "") || (p.State == "unavailable" && len(p.Unknown) == 0) {
		t.Errorf("%s: got %s %v, want %s %v", tc.request, p.State, got, tc.state, want)
	}
}

func TestPreviewIntentRoles(t *testing.T) {
	for _, tc := range []intentCase{
		{"72CE8657", "不要动项目指令，只把 Tab 顺序写进交互规范。", "preview", map[string]string{intentUI: "primary"}},
		{"926BFD42", "交互规范保持原样，改的是项目指令。", "preview", map[string]string{"rules": "primary"}},
		{"516B2215", "这条只改共享架构。项目指令不在范围内。", "preview", map[string]string{intentArch: "primary"}},
		{"6AB04EE2", "对照 apps/web/README.md，只改 api/README.md 里的地址。", "preview", map[string]string{intentAPI: "primary", intentWeb: "review"}},
		{"B77F522A", "对照 api/README.md，只改 apps/web/README.md 里的地址。", "preview", map[string]string{intentWeb: "primary", intentAPI: "review"}},
		{"DEA190FB", "应该改共享架构还是项目指令？先让我选一下。", "clarify", map[string]string{intentArch: "candidate", "rules": "candidate"}},
		{"356A39EB", "有人说改项目指令，也有人说改交互规范。还没选，先确认哪份。", "clarify", map[string]string{"rules": "candidate", intentUI: "candidate"}},
		{"3CCEBABA", "这次改的是 api/README.md 还是 apps/web/README.md？工单没有说清。", "clarify", map[string]string{intentWeb: "candidate", intentAPI: "candidate"}},
	} {
		t.Run(tc.name, func(t *testing.T) { checkPreview(t, pilotSources(), tc) })
	}
}
func TestPreviewIntentVariants(t *testing.T) {
	for _, tc := range []intentCase{
		{"chapter path", "从 " + readingDir + "docs/01-prd.md 重新生成 FULL-SPEC.md", "preview", map[string]string{readingDir + "FULL-SPEC.md": "generated", readingDir + "docs/01-prd.md": "primary"}},
		{"title", "WuMode 文档体系与 Wish", "preview", map[string]string{"spec": "primary"}},
		{"negative", "不要改项目指令。", "clarify", nil},
		{"conflict", "修改项目指令，但不要改项目指令。", "clarify", map[string]string{"rules": "candidate"}},
		{"question", "是否可以同时改项目指令和交互规范？", "preview", map[string]string{"rules": "primary", intentUI: "primary"}},
		{"postfix", "交互规范仅供参考，修改项目指令", "preview", map[string]string{"rules": "primary", intentUI: "review"}},
		{"postfix adjacent", "交互规范仅供参考 只改项目指令", "preview", map[string]string{"rules": "primary", intentUI: "review"}},
		{"postfix negative", "项目指令不要动，修改交互规范", "preview", map[string]string{intentUI: "primary"}},
		{"new sentence", "不要动项目指令. 只改交互规范", "preview", map[string]string{intentUI: "primary"}},
		{"adjacent negative", "修改项目指令 不要改交互规范", "preview", map[string]string{"rules": "primary"}},
		{"review list", "对照项目指令和交互规范，只改共享架构", "preview", map[string]string{"rules": "review", intentUI: "review", intentArch: "primary"}},
		{"exclude list", "不要动项目指令和交互规范，只改共享架构", "preview", map[string]string{intentArch: "primary"}},
		{"implicit", "修改 Hub 弹窗，交互规范不在范围内", "preview", map[string]string{"DESIGN.md": "primary"}},
		{"repeat", "对照项目指令，只改交互规范和 docs/interaction-standard.zh-CN.md", "preview", map[string]string{"rules": "review", intentUI: "primary"}},
	} {
		t.Run(tc.name, func(t *testing.T) { checkPreview(t, pilotSources(), tc) })
	}
	for _, pair := range [][2]string{{intentUI, intentOffline}, {intentOffline, intentUI}} {
		a, b := pair[0], pair[1]
		for _, tc := range []intentCase{
			{"both", a + " 和 " + b + " 都改", "preview", map[string]string{a: "primary", b: "primary"}},
			{"select", "改 " + a + " 或 " + b + "？", "clarify", map[string]string{a: "candidate", b: "candidate"}},
			{"only", "不要动 " + a + "，只改 " + b, "preview", map[string]string{b: "primary"}},
			{"compare", "对照 " + a + "，只改 " + b, "preview", map[string]string{a: "review", b: "primary"}},
		} {
			t.Run(tc.name, func(t *testing.T) { checkPreview(t, pilotSources(), tc) })
		}
	}
}

func TestPreviewIntentScope(t *testing.T) {
	const design = "data/spaces/wumode/DESIGN.md"
	const glossary = "AI-Collaboration-Board-Docs/GLOSSARY.md"
	for _, tc := range []intentCase{
		{"root", "只改仓库根目录的 DESIGN.md", "preview", map[string]string{"DESIGN.md": "primary"}},
		{"space", "改 WuMode Space 里的 DESIGN.md", "preview", map[string]string{design: "primary"}},
		{"two scopes", "对照仓库根目录的 DESIGN.md，修改 WuMode Space 的 DESIGN.md", "preview", map[string]string{design: "primary", "DESIGN.md": "review"}},
		{"root last", "修改 data/spaces/wumode/DESIGN.md，仓库根目录 DESIGN.md 仅供参考", "preview", map[string]string{design: "primary", "DESIGN.md": "review"}},
		{"ambiguous", "DESIGN.md", "clarify", map[string]string{design: "candidate", "DESIGN.md": "candidate"}},
		{"web", "修改 apps/web 下的 README.md", "preview", map[string]string{intentWeb: "primary"}},
		{"trailing location", "改 README.md 的安装说明，位置在 apps/web 下面。", "preview", map[string]string{intentWeb: "primary"}},
		{"trailing audience", "Update the README.md for the offline installer.", "preview", map[string]string{intentOffline: "primary"}},
		{"uncertain location", "设计文档在仓库还是共享空间？", "clarify", map[string]string{design: "candidate", "DESIGN.md": "candidate"}},
		{"exclude scoped name", "不要改仓库根目录的设计文档", "clarify", nil},
		{"review scoped name", "对照仓库根目录的设计规范，修改项目指令", "preview", map[string]string{"DESIGN.md": "review", "rules": "primary"}},
		{"unknown quoted title", "修改《历史项目指令变更记录》", "clarify", nil},
		{"full title in sentence", "请更新 WuMode 文档体系与 Wish｜Document Registry", "preview", map[string]string{"spec": "primary"}},
		{"api", "更新 API 目录里的 README.md", "preview", map[string]string{intentAPI: "primary"}},
		{"offline", "更新 offline installer 的 README.md", "preview", map[string]string{intentOffline: "primary"}},
		{"suffix hint", "改 README.md（apps/web 目录）", "preview", map[string]string{intentWeb: "primary"}},
		{"adjacent hints", "改 apps/web 下的 README.md 和 API 目录的 README.md", "preview", map[string]string{intentWeb: "primary", intentAPI: "primary"}},
		{"full path then bare", "对照 api/README.md，修改 README.md", "clarify", map[string]string{intentWeb: "candidate", intentAPI: "candidate", intentOffline: "candidate"}},
		{"no hint", "修改 README.md", "clarify", map[string]string{intentAPI: "candidate", intentWeb: "candidate", intentOffline: "candidate"}},
		{"conflicting hints", "apps/web 或 API 目录中的 README.md", "clarify", map[string]string{intentAPI: "candidate", intentWeb: "candidate"}},
		{"exact only", "只按完整路径找 docs/retired/README.md，不要猜", "clarify", nil},
		{"sentence", "Update " + glossary + ".", "preview", map[string]string{glossary: "primary"}},
		{"backup", "改 " + glossary + ".bak", "clarify", nil},
		{"unknown suffix", "改 docs/api/README.md", "clarify", nil},
		{"quoted", "请更新《WuMode 文档体系与 Wish｜Document Registry》的内容", "preview", map[string]string{"spec": "primary"}},
		{"generated", "修改 FULL-SPEC.md 里面的术语", "preview", map[string]string{readingDir + "FULL-SPEC.md": "generated", glossary: "primary"}},
		{"chapter path", "修改 FULL-SPEC.md 中的 " + glossary, "preview", map[string]string{readingDir + "FULL-SPEC.md": "generated", glossary: "primary"}},
	} {
		t.Run(tc.name, func(t *testing.T) { checkPreview(t, pilotSources(), tc) })
	}
	s := pilotSources()
	if !reflect.DeepEqual(s.preview(glossary), s.preview(glossary+".")) {
		t.Error("punctuation changed plan")
	}
	s.Entries = append(s.Entries, sourceEntry{Source: "git", Kind: "file", ID: "17/docs/交互规范 draft.md", Path: "docs/交互规范 draft.md"})
	checkPreview(t, s, intentCase{"unicode path", "修改 `docs/交互规范 draft.md`", "preview", map[string]string{"17/docs/交互规范 draft.md": "primary"}})
	checkPreview(t, s, intentCase{"visible path", "请改 docs/交互规范 draft.md。", "preview", map[string]string{"17/docs/交互规范 draft.md": "primary"}})
	s.Entries = append(s.Entries, sourceEntry{Source: "hub", Kind: "spec", ID: "choice", Title: "还没选，先确认哪份"})
	checkPreview(t, s, intentCase{"title with choice", "更新《还没选，先确认哪份》", "preview", map[string]string{"choice": "primary"}})
	s.Entries = append(s.Entries, sourceEntry{Source: "hub", Kind: "spec", ID: "new", Title: "新标题", Aliases: []string{"指令，还是架构文档"}})
	checkPreview(t, s, intentCase{"alias", "改“指令，还是架构文档”", "preview", map[string]string{"new": "primary"}})
	s.Entries = append(s.Entries, sourceEntry{Source: "hub", Kind: "spec", ID: "other", Title: "指令，还是架构文档"})
	checkPreview(t, s, intentCase{"duplicate title", "改“指令，还是架构文档”", "clarify", map[string]string{"new": "candidate", "other": "candidate"}})
}

func TestPreviewIntentNativeIDs(t *testing.T) {
	s := pilotSources()
	for i, entry := range s.Entries {
		switch entry.Path {
		case intentAPI:
			s.Entries[i].ID = "719/" + intentAPI
		case intentArch:
			s.Entries[i].Kind, s.Entries[i].ID = "reference", "reference:architecture"
		}
	}
	checkPreview(t, s, intentCase{"native IDs", "对照 api/README.md，只改共享架构和 " + intentArch, "preview", map[string]string{"719/" + intentAPI: "review", "reference:architecture": "primary"}})
}

func TestPreviewIntentAvailability(t *testing.T) {
	for _, tc := range []struct {
		source, status string
		intentCase
	}{
		{"git", "restricted", intentCase{"restricted", "改 api/README.md", "unavailable", nil}},
		{"memory", "restricted", intentCase{"git ready", "改 api/README.md", "preview", map[string]string{intentAPI: "primary"}}},
		{"memory", "stale", intentCase{"partial", "同时更新项目指令和共享架构", "unavailable", nil}},
		{"memory", "stale", intentCase{"memory path", "更新 " + intentArch, "unavailable", nil}},
		{"git", "restricted", intentCase{"memory ready", "更新 " + intentArch, "preview", map[string]string{intentArch: "primary"}}},
		{"memory", "restricted", intentCase{"explicit root", "改仓库根目录的 DESIGN.md", "preview", map[string]string{"DESIGN.md": "primary"}}},
		{"git", "restricted", intentCase{"explicit space", "改 WuMode Space 的 DESIGN.md", "preview", map[string]string{"data/spaces/wumode/DESIGN.md": "primary"}}},
		{"memory", "restricted", intentCase{"bare", "DESIGN.md", "unavailable", nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := pilotSources()
			s.Status[tc.source] = tc.status
			s.Entries = slices.DeleteFunc(s.Entries, func(e sourceEntry) bool { return e.Source == tc.source })
			checkPreview(t, s, tc.intentCase)
		})
	}
	s := pilotSources()
	s.Entries = append(s.Entries, s.Entries[0])
	s.selectEntries(sourceQuery{})
	if s.Status["git"] != "conflict" {
		t.Fatal("missing source conflict")
	}
	checkPreview(t, s, intentCase{"conflict", "修改项目指令和 api/README.md", "unavailable", nil})
}

func TestPreviewIntentBoundaries(t *testing.T) {
	const css = "cmd/core/hub.css"
	s := pilotSources()
	checkPreview(t, s, intentCase{"CSS only", "请在 cmd/core/hub.css 调整禁用按钮的透明度。", "clarify", nil})
	for _, q := range []string{"共享品牌色", "更新共享品牌色，对照 cmd/core/hub.css"} {
		checkPreview(t, s, intentCase{"CSS review", q, "preview", map[string]string{
			"data/spaces/wumode/DESIGN.md": "primary", "DESIGN.md": "review", css: "review",
		}})
	}
	checkPreview(t, s, intentCase{"exclude implementation", "修改共享品牌色，cmd/core/hub.css 不在范围内", "preview", map[string]string{
		"data/spaces/wumode/DESIGN.md": "primary", "DESIGN.md": "review",
	}})
	for _, status := range []string{"restricted", "unavailable"} {
		s := pilotSources()
		s.Status["hub"] = status
		s.Entries = slices.DeleteFunc(s.Entries, func(e sourceEntry) bool { return e.Source == "hub" })
		checkPreview(t, s, intentCase{status, "改 api/README.md", "unavailable", nil})
	}
	s.Entries = append(s.Entries, sourceEntry{Source: "hub", Kind: "instruction", ID: "duplicate"})
	s.selectEntries(sourceQuery{})
	if s.Status["hub"] != "conflict" || s.Status["git"] != "ready" {
		t.Fatal(s.Status)
	}
	checkPreview(t, s, intentCase{"conflicting instructions", "改 api/README.md", "unavailable", nil})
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
