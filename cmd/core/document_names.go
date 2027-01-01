package main

import (
	"path"
	"regexp"
	"strings"
)

// A full path is one object, even if it is missing or has an unsupported
// extension. Never fall back to another directory or a keyword inside it.
var previewFile = regexp.MustCompile(`[a-z0-9_./-]+\.(?:md|css)[a-z0-9_./-]*|设计文档|设计规范`)
var pathContinuation = regexp.MustCompile(`^(?:[a-z0-9_/-]|\.[a-z0-9_.-])`)
var previewTitle = regexp.MustCompile("《[^》]+》|“[^”]+”|「[^」]+」|\"[^\"\\n]+\"|'[^'\\n]+'|`[^`\\n]+`")

func mentionPositions(text, name string) []int {
	var starts []int
	for offset := 0; offset < len(text) && name != ""; {
		i := strings.Index(text[offset:], name)
		if i < 0 {
			break
		}
		starts = append(starts, offset+i)
		offset += i + len(name)
	}
	return starts
}

func (s sourceList) titleTargets(title string, partial bool) []docTarget {
	if title == "" {
		return nil
	}
	var found []docTarget
	for _, e := range s.Entries {
		if e.Source != "hub" || e.Kind == "project" {
			continue
		}
		for _, name := range append([]string{e.Title}, e.Aliases...) {
			name = strings.ToLower(name)
			main, _, _ := strings.Cut(name, "｜")
			if name == title || main == title || partial && strings.Contains(name, title) {
				found = append(found, docTarget{"hub", e.ID, "single_match"})
				break
			}
		}
	}
	return found
}

func (s sourceList) fileTargets(name, hint string) []docTarget {
	if name == hubStyles.name {
		return []docTarget{hubStyles}
	}
	if name == "full-spec.md" || name == strings.ToLower(readingCopy.name) {
		return []docTarget{readingCopy}
	}
	if !strings.HasSuffix(name, ".md") {
		return nil
	}
	if strings.Contains(name, "/") {
		var matches []docTarget
		for _, e := range s.Entries {
			if e.Source != "hub" && strings.EqualFold(name, e.Path) {
				matches = append(matches, docTarget{e.Source, e.Path, "exact_path"})
			}
		}
		if len(matches) > 0 {
			return matches
		}
		// Only infer a missing source from its namespace, never from a slash.
		root, _, _ := strings.Cut(name, "/")
		source := ""
		switch root {
		case "api", "apps", "deploy", "cmd", "docs", "ai-collaboration-board-docs", "internal", "packages":
			source = "git"
		case "data":
			source = "memory"
		}
		if source != "" && s.Status[source] != "ready" {
			return []docTarget{{source, name, "exact_path"}}
		}
		return nil
	}
	// Scope each basename independently. Contradictory hints retain all
	// matching interpretations instead of using the first directory.
	var dirs []string
	if containsAny(hint, "仓库根", "根目录", "repo root", "repository root") ||
		strings.Contains(hint, "仓库") && containsAny(hint, "还是", "或") {
		dirs = append(dirs, ".")
	}
	if containsAny(hint, "wumode space", "wumode 的 space", "共享空间", "space 里") {
		dirs = append(dirs, "data/spaces/wumode")
	}
	if strings.Contains(hint, "apps/web") {
		dirs = append(dirs, "apps/web")
	}
	if containsAny(hint, "api 目录", "api目录", "api 文件夹", "api 下", "api/") {
		dirs = append(dirs, "api")
	}
	if containsAny(hint, "offline installer", "deploy/offline", "离线安装") {
		dirs = append(dirs, "deploy/offline")
	}
	var matches []docTarget
	if len(dirs) > 0 {
		for _, dir := range dirs {
			source := "git"
			if strings.HasPrefix(dir, "data/") {
				source = "memory"
			}
			matches = append(matches, docTarget{source, path.Join(dir, name), "single_match"})
		}
		return matches
	}
	for _, e := range s.Entries {
		if e.Source != "hub" && strings.EqualFold(path.Base(e.Path), name) {
			matches = append(matches, docTarget{e.Source, e.Path, "single_match"})
		}
	}
	if name == "design.md" || name == "readme.md" {
		for _, src := range []string{"git", "memory"} {
			if s.Status[src] != "ready" {
				return []docTarget{{src, name, "single_match"}}
			}
		}
	}
	return matches
}

func (s sourceList) namedMentions(q string) []docMention {
	var hits []docMention
	// Match a complete unquoted title inside a longer instruction too.
	// Resolve every ID for that title before overlapping spans are removed.
	seen := map[string]bool{}
	for _, e := range s.Entries {
		if e.Source != "hub" || e.Kind == "project" {
			continue
		}
		for _, raw := range append([]string{e.Title}, e.Aliases...) {
			name := strings.ToLower(raw)
			if len([]rune(name)) < 4 || seen[name] {
				continue
			}
			seen[name] = true
			for _, start := range mentionPositions(q, name) {
				hits = append(hits, docMention{start, start + len(name), s.titleTargets(name, false)})
			}
		}
	}
	// Match visible paths with spaces or non-ASCII characters literally.
	// A partial token inside one must never redirect to a different file.
	for _, e := range s.Entries {
		name := strings.ToLower(e.Path)
		if e.Source == "hub" || !strings.Contains(name, "/") || !strings.HasSuffix(name, ".md") || previewFile.FindString(name) == name {
			continue
		}
		for _, start := range mentionPositions(q, name) {
			offset := start + len(name)
			if (start == 0 || q[start-1] != '/') && !pathContinuation.MatchString(q[offset:]) {
				hits = append(hits, docMention{start, offset, s.fileTargets(name, "")})
			}
		}
	}
	for _, span := range previewTitle.FindAllStringIndex(q, -1) {
		title := strings.TrimSpace(strings.Trim(q[span[0]:span[1]], "《》“”「」\"'`"))
		targets := s.titleTargets(title, false)
		// Treat an unknown book title as a whole, not an instruction to
		// edit a different document whose keyword appears inside it.
		quotedPath := strings.HasSuffix(title, ".md") && strings.Contains(title, "/")
		if len(targets) == 0 && quotedPath {
			targets = s.fileTargets(title, "")
		}
		if len(targets) > 0 || quotedPath || strings.HasPrefix(q[span[0]:], "《") && !previewFile.MatchString(title) {
			hits = append(hits, docMention{span[0], span[1], targets})
		}
	}
	last := 0
	files := previewFile.FindAllStringIndex(q, -1)
	for _, span := range files {
		name := strings.TrimSuffix(q[span[0]:span[1]], ".")
		start := span[0]
		prefix := q[last:start]
		last = span[1]
		if i := strings.LastIndexAny(prefix, clauseBreak); i >= 0 {
			prefix = prefix[i:]
		}
		hint := prefix
		suffix := strings.TrimSpace(q[span[1]:])
		if len(files) == 1 {
			// A location after the only filename can qualify it, even after
			// a comma. Do not borrow the next file's directory in a list.
			if i := strings.IndexAny(suffix, "。.!?！？;；\n"); i >= 0 {
				suffix = suffix[:i]
			}
			hint += " " + suffix
		} else if strings.HasPrefix(suffix, "（") || strings.HasPrefix(suffix, "(") {
			if i := strings.IndexAny(suffix, "）)"); i >= 0 {
				hint += " " + suffix[:i]
			}
		}
		end := start + len(name)
		if name == "设计文档" || name == "设计规范" {
			name = "design.md"
		}
		hits = append(hits, docMention{start, end, s.fileTargets(name, hint)})
	}
	return hits
}
