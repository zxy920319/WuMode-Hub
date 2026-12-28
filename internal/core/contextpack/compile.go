package contextpack

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

func advice(in Input) (string, string) {
	switch {
	case in.Stopped || in.Basis.State == "cancelled":
		return "wait", "保持停止。"
	case in.UnknownWrite:
		return "wait", "写入结果不明，停止重试并对账。"
	case in.PendingReceipt:
		return "reconcile", "先核对回执，确认仅缺回执时仅补报，勿重复运行。"
	case in.Basis.State == "done":
		return "review", "复核成果，不能由完结推断交付或清理许可。"
	case in.Basis.State == "blocked":
		return "wait", "核对阻塞原因与解除条件，确认解除前保持暂停。"
	case in.Basis.State == "todo" && in.Basis.FactsRevision != "":
		return "review", "尚未开工。先核对范围、依赖和归属，读取不构成认领或启动。"
	case in.Basis.State == "in_progress" && in.Basis.FactsRevision != "":
		return "review", "先核对执行归属和最新进度。结果不明先对账，仅缺回执时只补报，勿重复运行。"
	default:
		return "review", "核对当前要求、执行归属和证据；预览不授予执行或外发权限。"
	}
}

func Compile(in Input, o Options) (Result, error) {
	if in.Failure != "" {
		return Result{}, Fail(in.Failure)
	}
	if o.Format == "" {
		o.Format = "markdown"
	}
	if o.Purpose == "" {
		o.Purpose = "handoff"
	}
	if o.Mode == "" {
		o.Mode = "preview"
	}
	if o.Budget == 0 {
		o.Budget = 32000
	}
	if o.Mode != "preview" && o.Mode != "full" && o.Mode != "pointer" {
		return Result{}, Fail("unsupported_mode")
	}
	if o.Format != "markdown" && o.Format != "json" || o.Budget < 1 || o.Budget > 128000 || !slices.Contains([]string{"handoff", "review", "resume", "recovery"}, o.Purpose) {
		return Result{}, Fail("invalid_input")
	}
	if o.Mode == "pointer" {
		// Drop even accidentally supplied evidence, private versions and state.
		key := in.TicketKey
		if key == "" {
			return Result{}, Fail("invalid_input")
		}
		project := in.Basis.ProjectID
		in = Input{Basis: Basis{ProjectID: project, TicketID: key}, Blocks: []Block{{
			ID: "pointer", Kind: "pointer", Authority: "suggestion", Required: true,
			Text: project + " · " + key + " · " + o.Purpose + " · 请按自身权限读取当前 context。",
			Refs: []SourceRef{{Source: "hub", ObjectID: key, Version: "current", Locator: "ticket_key"}},
		}}}
	}
	b := in.Basis
	b.PublicationVersions = maps.Clone(b.PublicationVersions)
	b.IdeaVersions = maps.Clone(b.IdeaVersions)
	if b.ProjectID == "" || b.TicketID == "" || len(in.Blocks) == 0 {
		return Result{}, Fail("required_unavailable")
	}
	if o.Mode != "pointer" && (!slices.ContainsFunc(in.Blocks, func(b Block) bool { return b.Required }) || b.SnapshotID == "" || b.RowVersion <= 0 || b.State == "") {
		return Result{}, Fail("required_unavailable")
	}
	if o.Mode == "full" && (slices.ContainsFunc(in.Missing, blocksFull) || len(in.Conflicts) > 0) {
		return Result{}, Fail("required_unavailable")
	}
	b.CompilerVersion = "1"
	if b.PolicyVersion == "" {
		b.PolicyVersion = "1"
	}
	r := Result{Schema: Schema, Mode: o.Mode, Purpose: o.Purpose, Status: "complete", Basis: b, Missing: append([]Gap{}, in.Missing...), Conflicts: append([]Gap{}, in.Conflicts...), Restrictions: []string{"no_egress", "requires_fresh_context"}}
	blocks := slices.Clone(in.Blocks)
	if o.Mode != "pointer" {
		var text string
		r.Advice, text = advice(in)
		blocks = append(blocks, Block{ID: "next", Kind: "advice", Authority: "suggestion", Required: true, Rank: 1 << 30, Text: text, Refs: []SourceRef{{Source: "hub", ObjectID: b.TicketID, Version: fmt.Sprint(b.RowVersion), Locator: "state"}}})
	}
	if in.UnknownWrite {
		r.Missing = append(r.Missing, Gap{"receipt", "unknown"})
	}
	if len(r.Missing) > 0 && (o.Mode != "full" || slices.ContainsFunc(r.Missing, blocksFull)) || len(r.Conflicts) > 0 {
		r.Status = "partial"
	}
	if r.Status == "partial" || o.Mode == "preview" {
		r.Restrictions = append(r.Restrictions, "preview_only")
	}
	normalized, err := Normalize(blocks)
	if err != nil {
		return Result{}, err
	}
	if o.Mode == "full" && in.TicketKey != "" {
		normalized, err = handoff(in, normalized)
		if err != nil {
			return Result{}, err
		}
	}
	selected, omitted, err := Select(normalized, o)
	if err != nil {
		return Result{}, err
	}
	return finish(r, selected, omitted, o)
}

func finish(r Result, selected []Block, omitted []string, o Options) (Result, error) {
	r.Omitted = omitted
	r.Metering.Budget = o.Budget
	r.Payload, r.Metering.Units = render(selected, o.Format)
	if r.Metering.Units > o.Budget {
		return Result{}, Fail("budget_required")
	}
	for _, block := range selected {
		r.Sources = append(r.Sources, block.Refs...)
	}
	r.Sources = uniqueRefs(r.Sources)
	r.Citations = make(map[string][]int, len(selected))
	for _, block := range selected {
		for _, ref := range block.Refs {
			i, _ := slices.BinarySearchFunc(r.Sources, ref, compareRefs)
			r.Citations[block.ID] = append(r.Citations[block.ID], i)
		}
	}
	wire, err := json.Marshal(r)
	if err != nil {
		return Result{}, Fail("invalid_input")
	}
	r.ContentID = fmt.Sprintf("%x", sha256.Sum256(wire))
	if len(wire)+len(`,"content_id":""`)+len(r.ContentID)+1 > EnvelopeLimit {
		return Result{}, Fail("envelope_limit")
	}
	return r, nil
}
