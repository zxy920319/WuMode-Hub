package main

import (
	"path"
	"strings"
)

type docChangeItem struct {
	sourceEntry
	Role string `json:"role"`
	Why  string `json:"why"`
	Via  string `json:"via"`
}
type changePlan struct {
	Checks   []string        `json:"checks,omitempty"`
	State    string          `json:"state"`
	Question string          `json:"question,omitempty"`
	Items    []docChangeItem `json:"items"`
	Unknown  []string        `json:"unknown"`
}

// Only select identities in this request's permission-filtered inventory.
// Rules describe responsibilities, never authorization or write targets.
func (s sourceList) preview(request string) changePlan {
	p := changePlan{State: "preview", Items: []docChangeItem{}, Unknown: []string{"external_references"}}
	if s.Status["hub"] != "ready" {
		p.State = "unavailable"
		return p
	}
	q := strings.ToLower(strings.TrimSpace(request))
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(q, w) {
				return true
			}
		}
		return false
	}
	selected := map[[3]string]int{}
	blocked, ask := false, false
	add := func(e sourceEntry, role, why string) {
		k := [3]string{e.Source, e.Kind, e.ID}
		if i, ok := selected[k]; ok {
			if role == "primary" {
				p.Items[i].Role = role
				p.Items[i].Why = why
			}
			return
		}
		via := map[string]string{"hub": "draft", "memory": "managed_memory", "git": "pull_request"}[e.Source]
		if role == "generated" {
			via = "regenerate"
		}
		selected[k] = len(p.Items)
		p.Items = append(p.Items, docChangeItem{e, role, why, via})
	}
	pick := func(source, match, role, why string) {
		var found []sourceEntry
		for _, e := range s.Entries {
			if e.Source != source {
				continue
			}
			if source == "hub" && (e.Kind == match || e.ID == match) || source != "hub" && strings.EqualFold(e.Path, match) {
				found = append(found, e)
			}
		}
		if len(found) == 0 || s.Status[source] != "ready" {
			p.Unknown = append(p.Unknown, source+"/"+why)
			if role == "primary" {
				blocked = true
			}
			return
		}
		if len(found) > 1 {
			ask = true
			role = "candidate"
		}
		for _, e := range found {
			add(e, role, why)
		}
	}
	if has("://") {
		p.State = "unavailable"
		p.Unknown = append(p.Unknown, "external_link")
		return p
	}
	if has("instructions", "指令", "项目规则", "执行约定") {
		pick("hub", "instruction", "primary", "project_rules")
	}
	if has("共享架构", "整体架构", "架构文档", "系统架构", "wumode 架构", "architecture") {
		pick("memory", "data/spaces/wumode/architecture/ARCHITECTURE.md", "primary", "shared_architecture")
	}
	if has("宪章", "charter") {
		pick("memory", "data/spaces/wumode/collaboration.md", "primary", "shared_charter")
		pick("hub", "d809c04a-42e7-4067-8016-a937ec3d4aa1", "review", "charter_entry")
	}
	if has("共享设计", "共享品牌", "品牌色", "视觉基线") {
		pick("memory", "data/spaces/wumode/DESIGN.md", "primary", "shared_design")
		if has("品牌色") {
			pick("git", "DESIGN.md", "review", "local_design")
			pick("git", "cmd/core/hub.css", "review", "implementation")
		}
	}
	if has("弹窗", "hub 设计", "hub 专属", "本项目设计", "项目特例") {
		pick("git", "DESIGN.md", "primary", "local_design")
		pick("git", "docs/interaction-standard.zh-CN.md", "review", "interaction")
	}
	if has("交互规范", "交互标准") {
		pick("git", "docs/interaction-standard.zh-CN.md", "primary", "interaction")
	}
	if has("full-spec.md") {
		p.Checks = []string{"npm run docs:build", "npm run docs:check"}
		const dir = "AI-Collaboration-Board-Docs/"
		pick("git", dir+"FULL-SPEC.md", "generated", "reading_copy")
		matched := false
		for _, section := range []struct{ word, file string }{{"prd", "docs/01-prd.md"}, {"术语", "GLOSSARY.md"}, {"glossary", "GLOSSARY.md"}, {"readme", "README.md"}} {
			if has(section.word) {
				matched = true
				pick("git", dir+section.file, "primary", "chapter")
			}
		}
		if !matched {
			ask = true
			p.Question = "section"
		}
	}
	// An explicit relative path outranks a bare basename. Keep distinct
	// project and shared interpretations visible when neither was specified.
	var candidates []sourceEntry
	for _, e := range s.Entries {
		if e.Kind == "project" || e.Path == "cmd/core/hub.css" {
			continue
		}
		if e.Source == "hub" && len([]rune(q)) >= 4 && strings.Contains(strings.ToLower(strings.Join(append([]string{e.Title}, e.Aliases...), "\n")), q) {
			candidates = append(candidates, e)
		}
		if e.Path == "" {
			continue
		}
		lower := strings.ToLower(e.Path)
		if path.Base(lower) == "full-spec.md" {
			continue
		}
		prefix, suffix, found := strings.Cut(q, lower)
		if found && strings.HasPrefix(suffix, ".") {
			continue
		}
		if strings.Contains(lower, "/") && found && !strings.HasSuffix(prefix, "/") {
			if s.Status[e.Source] == "ready" {
				add(e, "primary", "exact_path")
			} else {
				blocked = true
			}
		} else if has(path.Base(lower)) || has("设计文档", "设计规范") && path.Base(lower) == "design.md" {
			candidates = append(candidates, e)
		}
	}
	if len(p.Items) == 0 && !blocked {
		switch len(candidates) {
		case 0:
			ask = true
		case 1:
			e := candidates[0]
			if s.Status[e.Source] != "ready" {
				blocked = true
			} else if has("design.md", "设计文档", "设计规范", "readme.md") && (s.Status["memory"] != "ready" || s.Status["git"] != "ready") {
				blocked = true
			} else {
				add(e, "primary", "single_match")
			}
		default:
			ask = true
			for _, e := range candidates {
				add(e, "candidate", "possible_match")
			}
		}
	}
	if blocked {
		p.State = "unavailable"
		p.Question = ""
	} else if ask {
		p.State = "clarify"
		if p.Question == "" {
			p.Question = "scope"
		}
	}
	return p
}
