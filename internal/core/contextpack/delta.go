package contextpack

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

func fingerprint(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

type logicalItem struct {
	key, digest, state string
	refs               []SourceRef
}

// Use actual selected source blocks. Generated advice, question text,
// timestamps and a new snapshot alone are not new requirements.
func visibleItems(in Input, full Result) ([]logicalItem, error) {
	if full.Mode != "full" || full.Status != "complete" || full.Basis.TicketID != in.Basis.TicketID || full.Basis.ProjectID != in.Basis.ProjectID || full.Basis.SnapshotID != in.Basis.SnapshotID || full.Basis.FactsRevision != in.Basis.FactsRevision || full.ContentID == "" {
		return nil, Fail("required_unavailable")
	}
	normalized, err := Normalize(in.Blocks)
	if err != nil {
		return nil, err
	}
	var items []logicalItem
	type passage struct {
		ref   SourceRef
		text  string
		start int
	}
	docs := map[string][]passage{}
	for _, b := range normalized {
		if len(full.Citations[b.ID]) == 0 || b.State == "historical" {
			continue
		}
		if b.Kind == "knowledge" {
			for _, r := range b.Refs {
				if r.Source != "memory" {
					continue
				}
				_, lines, ok := strings.Cut(r.Locator, ":L")
				var line int
				if !ok {
					return nil, Fail("required_unavailable")
				}
				if _, e := fmt.Sscanf(lines, "%d-", &line); e != nil || line < 1 {
					return nil, Fail("required_unavailable")
				}
				docs[r.ObjectID] = append(docs[r.ObjectID], passage{r, b.Text, line})
			}
			continue
		}
		// Match AC text independently of the ticket's containing task_version.
		// Never project a withdrawn source's earlier text or prior version.
		fields := []string{b.Kind, b.Authority, b.State, b.Text}
		if b.Kind == "instruction" || b.Kind == "spec" || strings.HasPrefix(b.ID, "facts/") && b.ID != "facts/state" {
			for _, r := range b.Refs {
				fields = append(fields, r.Version)
			}
		}
		raw, _ := json.Marshal(fields)
		items = append(items, logicalItem{b.ID, fingerprint(string(raw)), b.State, b.Refs})
	}
	for id, parts := range docs {
		slices.SortFunc(parts, func(a, b passage) int { return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.text, b.text)) })
		var refs []SourceRef
		var text []string
		for _, p := range parts {
			refs = append(refs, p.ref)
			text = append(text, strings.Trim(p.text, "\r\n"))
		}
		items = append(items, logicalItem{"memory/" + id, fingerprint(strings.Join(text, "\n")), "selection", uniqueRefs(refs)})
	}
	slices.SortFunc(items, func(a, b logicalItem) int { return cmp.Compare(a.key, b.key) })
	return items, nil
}

// Manifest contains only irreversible keys and content fingerprints.
func Manifest(in Input, full Result) (map[string]string, error) {
	items, err := visibleItems(in, full)
	if err != nil {
		return nil, err
	}
	entries := map[string]string{}
	for _, item := range items {
		entries[fingerprint(item.key)] = item.digest
	}
	if len(entries) == 0 {
		return nil, Fail("required_unavailable")
	}
	return entries, nil
}

// Delta never renders an identifier from the previous manifest. A missing
// match could reflect budget, scope, rank or permissions, not deletion.
func Delta(in Input, full Result, previous map[string]string, o Options) (Result, error) {
	if len(previous) == 0 {
		return Result{}, Fail("baseline_required")
	}
	if o.Format != "json" && o.Format != "markdown" || o.Budget < 1 || o.Budget > 128000 {
		return Result{}, Fail("invalid_input")
	}
	items, err := visibleItems(in, full)
	if err != nil {
		return Result{}, err
	}
	r := Result{Schema: Schema, Mode: "delta", Status: "complete", Purpose: full.Purpose, Basis: full.Basis,
		Missing: []Gap{}, Conflicts: []Gap{}, Restrictions: []string{"same_context_only", "no_egress", "requires_fresh_context"}, Advice: "review"}
	var changes []Block
	matched := 0
	unresolved := false
	for _, item := range items {
		then, exists := previous[fingerprint(item.key)]
		if exists {
			matched++
		}
		if then == item.digest {
			continue
		}
		state, label := "changed", "改变"
		if !exists {
			state, label = "added", "新增可见"
		}
		if item.state == "withdrawn" {
			if !exists {
				continue
			}
			state, label = "withdrawn", "明确撤回"
		} else if item.state == "selection" && exists {
			// A selected subset is not a complete document version.
			state, label = "unknown", "无法判断，当前检索片段有变化"
			unresolved = true
		}
		note := "按当前来源核对"
		switch {
		case strings.HasPrefix(item.key, "ac/"):
			note = "仅复核此验收条件和相关证据"
		case strings.HasPrefix(item.key, "facts/"):
			note = "核对本项执行或证据状态，结果不明先对账"
		case state == "withdrawn":
			note = "停止沿用该记录"
		}
		changes = append(changes, Block{ID: item.key, Kind: "delta", Authority: "suggestion", State: state, Required: true, Text: label + " · " + item.key + " · " + note, Refs: item.refs})
	}
	ref := SourceRef{Source: "hub", ObjectID: in.Basis.TicketID, Version: in.Basis.SnapshotID, Locator: "ticket"}
	if matched < len(previous) {
		unresolved = true
		changes = append(changes, Block{ID: "delta/unknown", Kind: "delta", State: "unknown", Authority: "suggestion", Required: true, Text: "无法判断部分旧项。请按当前权限重新读取完整交接，不推断删除或撤回。", Refs: []SourceRef{ref}})
	}
	if unresolved {
		r.Missing = append(r.Missing, Gap{"comparison", "unknown"})
		r.Status = "partial"
	}
	hint := "仅供原上下文复核变化。未确认要求、执行任务或更新基线。"
	if len(changes) == 0 {
		hint = "当前可比内容无变化。" + hint
	}
	if in.Stopped || in.Basis.State == "cancelled" || in.Basis.State == "blocked" || in.PendingReceipt || in.UnknownWrite {
		var action string
		r.Advice, action = advice(in)
		hint += action
	}
	changes = append(changes, Block{ID: "delta/next", Kind: "advice", Authority: "suggestion", Required: true, Text: hint, Refs: []SourceRef{ref}})
	selected, omitted, err := Select(changes, o)
	if err != nil {
		return Result{}, err
	}
	return finish(r, selected, omitted, o)
}
