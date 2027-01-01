package main

import (
	"path"
	"sort"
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

type docTarget struct {
	source, name, why string
}
type docMention struct {
	start, end int
	targets    []docTarget
}

const readingDir = "AI-Collaboration-Board-Docs/"

var (
	projectRules    = docTarget{"hub", "instruction", "project_rules"}
	architectureDoc = docTarget{"memory", "data/spaces/wumode/architecture/ARCHITECTURE.md", "shared_architecture"}
	charterDoc      = docTarget{"memory", "data/spaces/wumode/collaboration.md", "shared_charter"}
	sharedDesign    = docTarget{"memory", "data/spaces/wumode/DESIGN.md", "shared_design"}
	localDesign     = docTarget{"git", "DESIGN.md", "local_design"}
	interactionDoc  = docTarget{"git", "docs/interaction-standard.zh-CN.md", "interaction"}
	readingCopy     = docTarget{"git", readingDir + "FULL-SPEC.md", "reading_copy"}
)

func containsAny(text string, words ...string) bool {
	for _, word := range words {
		if strings.Contains(text, word) {
			return true
		}
	}
	return false
}

// Find object spans before interpreting surrounding words. In particular a
// filename inside a longer path must not also select its namesakes.
func (s sourceList) mentions(q string) []docMention {
	var hits []docMention
	find := func(target docTarget, words ...string) {
		for _, word := range words {
			for offset := 0; offset < len(q); {
				i := strings.Index(q[offset:], word)
				if i < 0 {
					break
				}
				start := offset + i
				offset = start + len(word)
				hits = append(hits, docMention{start, offset, []docTarget{target}})
			}
		}
	}
	find(projectRules, "instructions", "项目指令", "指令", "项目规则", "执行约定")
	find(architectureDoc, "共享架构", "整体架构", "架构文档", "系统架构", "wumode 架构", "architecture")
	find(charterDoc, "共享宪章", "宪章", "charter")
	find(sharedDesign, "共享设计", "共享品牌色", "共享品牌", "品牌色", "视觉基线")
	find(localDesign, "弹窗", "hub 设计", "hub 专属", "本项目设计", "项目特例")
	find(interactionDoc, "交互规范", "交互标准")
	find(readingCopy, "full-spec.md", strings.ToLower(readingCopy.name))
	if strings.Contains(q, "full-spec.md") {
		for _, section := range []struct{ word, file string }{{"prd", "docs/01-prd.md"}, {"术语", "GLOSSARY.md"}, {"glossary", "GLOSSARY.md"}, {"readme", "README.md"}} {
			find(docTarget{"git", readingDir + section.file, "chapter"}, section.word, strings.ToLower(readingDir+section.file))
		}
	}
	var fallback []docTarget
	for _, e := range s.Entries {
		if e.Kind == "project" || e.Path == "cmd/core/hub.css" {
			continue
		}
		if e.Source == "hub" && len([]rune(q)) >= 4 && strings.Contains(strings.ToLower(strings.Join(append([]string{e.Title}, e.Aliases...), "\n")), q) {
			fallback = append(fallback, docTarget{"hub", e.ID, "single_match"})
		}
		lower := strings.ToLower(e.Path)
		if lower == "" || path.Base(lower) == "full-spec.md" {
			continue
		}
		prefix, suffix, found := strings.Cut(q, lower)
		if found && strings.HasPrefix(suffix, ".") {
			continue
		}
		if found && strings.Contains(lower, "/") && !strings.HasSuffix(prefix, "/") {
			find(docTarget{e.Source, e.Path, "exact_path"}, lower)
		} else if strings.Contains(q, path.Base(lower)) || containsAny(q, "设计文档", "设计规范") && path.Base(lower) == "design.md" {
			fallback = append(fallback, docTarget{e.Source, e.Path, "single_match"})
		}
	}
	if len(hits) == 0 && len(fallback) > 0 {
		return []docMention{{0, len(q), fallback}}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].start == hits[j].start {
			return hits[i].end > hits[j].end
		}
		return hits[i].start < hits[j].start
	})
	out := hits[:0]
	for _, hit := range hits {
		if len(out) == 0 || hit.start >= out[len(out)-1].end {
			out = append(out, hit)
		}
	}
	return out
}

const clauseBreak = "，,。；;！？!?\n"

func mentionRole(before, after string) string {
	if i := strings.LastIndexAny(before, clauseBreak); i >= 0 {
		before = strings.TrimLeft(before[i:], clauseBreak)
	}
	if i := strings.IndexAny(after, clauseBreak); i >= 0 {
		after = after[:i]
	}
	if containsAny(before, "不要动", "不要改", "不要修改", "不改", "别动", "别改", "不动", "排除") || containsAny(after, "保持原样", "不在范围内", "不变", "不修改") {
		return "exclude"
	}
	if containsAny(before, "对照", "参考", "参照") || containsAny(after, "仅供参考", "只作参考", "作为参考") {
		return "review"
	}
	return "primary"
}

func (s sourceList) resolveDoc(t docTarget) []sourceEntry {
	var entries []sourceEntry
	if s.Status[t.source] != "ready" {
		return nil
	}
	for _, e := range s.Entries {
		if e.Source != t.source || e.Kind == "project" {
			continue
		}
		if t == projectRules && e.Kind == "instruction" ||
			t.source == "hub" && t != projectRules && e.ID == t.name ||
			t.source != "hub" && strings.EqualFold(e.Path, t.name) {
			entries = append(entries, e)
		}
	}
	return entries
}

// Only select identities in this request's permission-filtered inventory.
// Rules describe responsibilities, never authorization or write targets.
func (s sourceList) preview(request string) changePlan {
	p := changePlan{State: "preview", Items: []docChangeItem{}, Unknown: []string{"external_references"}}
	q := strings.ToLower(strings.TrimSpace(request))
	if s.Status["hub"] != "ready" || strings.Contains(q, "://") {
		p.State = "unavailable"
		if strings.Contains(q, "://") {
			p.Unknown = append(p.Unknown, "external_link")
		}
		return p
	}
	hits := s.mentions(q)
	ask := containsAny(q, "还没选", "先确认哪份", "先让我选", "尚未确定")
	blocked, chapter := false, false
	type key struct{ source, kind, id string }
	roles := map[key]string{}
	var reviews []docTarget
	add := func(t docTarget, role string, implicit bool) {
		matches := s.resolveDoc(t)
		if len(matches) == 0 {
			if role != "exclude" {
				p.Unknown = append(p.Unknown, t.source+"/"+t.why)
			}
			if role == "primary" || role == "generated" {
				blocked = true
			}
			return
		}
		if len(matches) > 1 && role != "exclude" {
			ask = true
		}
		for _, e := range matches {
			k := key{e.Source, e.Kind, e.ID}
			if old, ok := roles[k]; ok {
				if !implicit && old != role {
					roles[k] = "candidate"
					ask = true
				}
				continue
			}
			roles[k] = role
			p.Items = append(p.Items, docChangeItem{sourceEntry: e, Why: t.why})
		}
	}
	for i, h := range hits {
		left, right := 0, len(q)
		if i > 0 {
			left = hits[i-1].end
			ask = ask || containsAny(q[left:h.start], "还是", "或")
		}
		if i+1 < len(hits) {
			right = hits[i+1].start
		}
		role := mentionRole(q[left:h.start], q[h.end:right])
		if len(h.targets) > 1 && role != "exclude" {
			ask = true
		}
		for _, target := range h.targets {
			if target.why == "single_match" && len(h.targets) == 1 && containsAny(q, "design.md", "设计文档", "设计规范", "readme.md") && (s.Status["memory"] != "ready" || s.Status["git"] != "ready") {
				blocked = true
			}
			if role == "primary" {
				switch target {
				case charterDoc:
					reviews = append(reviews, docTarget{"hub", "d809c04a-42e7-4067-8016-a937ec3d4aa1", "charter_entry"})
				case sharedDesign:
					if strings.Contains(q[h.start:h.end], "品牌色") {
						reviews = append(reviews, localDesign, docTarget{"git", "cmd/core/hub.css", "implementation"})
					}
				case localDesign:
					reviews = append(reviews, interactionDoc)
				case readingCopy:
					role = "generated"
					p.Checks = []string{"npm run docs:build", "npm run docs:check"}
				}
				if target.why == "chapter" {
					chapter = true
				}
			}
			add(target, role, false)
		}
	}
	for _, r := range reviews {
		add(r, "review", true)
	}
	if len(p.Checks) > 0 && !chapter {
		ask = true
		p.Question = "section"
	}
	if blocked {
		p.State = "unavailable"
		p.Items = p.Items[:0]
		p.Checks = nil
		p.Question = ""
		return p
	}
	items := p.Items[:0]
	primary := false
	for _, item := range p.Items {
		item.Role = roles[key{item.Source, item.Kind, item.ID}]
		if item.Role == "exclude" {
			continue
		}
		if ask && item.Role == "primary" {
			item.Role = "candidate"
			item.Why = "possible_match"
		}
		item.Via = map[string]string{"hub": "draft", "memory": "managed_memory", "git": "pull_request"}[item.Source]
		if item.Role == "generated" {
			item.Via = "regenerate"
		}
		primary = primary || item.Role == "primary"
		items = append(items, item)
	}
	p.Items = items
	if ask || !primary {
		p.State = "clarify"
		if p.Question == "" {
			p.Question = "scope"
		}
	}
	return p
}
