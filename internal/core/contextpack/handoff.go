package contextpack

import (
	"fmt"
	"slices"
	"strings"
)

// No lexical matches is a successful search. Other gaps may conceal a
// required decision, so the caller must explicitly request a preview.
func blocksFull(g Gap) bool {
	return g.Kind != "memory" || g.Reason != "no_hits"
}

// Generate an index over normalized, authorized records. A question may cite
// an existing record without creating a second text version of that record.
// Pin every cited block before budgeting, including negative observations.
func handoff(in Input, blocks []Block) ([]Block, error) {
	if in.Basis.FactsRevision == "" {
		return nil, Fail("required_unavailable")
	}
	index := map[string]int{}
	var decisions, background, verified, work, receipts []string
	for i, b := range blocks {
		if strings.HasPrefix(b.ID, "handoff/") {
			return nil, Fail("source_conflict")
		}
		index[b.ID] = i
		switch {
		case b.Kind == "receipt" && b.State == "historical" && b.Required:
			// A receipt is a lead for reconciling past results. It cannot
			// promote an agent report to a current independent observation.
			receipts = append(receipts, b.ID)
		case b.ID == "scope" || b.ID == "excluded" || b.ID == "target" || b.ID == "description" || strings.HasPrefix(b.ID, "ac/") || b.Kind == "requirement_link":
			decisions = append(decisions, b.ID)
		case b.Kind == "idea" && b.State == "":
			if len(background) == 0 || b.Required || strings.HasPrefix(b.ID, "quote/") {
				background = append(background, b.ID)
			}
		case b.ID == "facts/progress" || b.ID == "facts/block":
			if b.State != "historical" {
				work = append(work, b.ID)
			}
		case strings.HasPrefix(b.ID, "facts/") && b.ID != "facts/state" && b.Authority == "verified" && b.State != "historical":
			verified = append(verified, b.ID)
		}
	}
	for _, id := range []string{"goal", "facts/state", "ticket", "next"} {
		if _, ok := index[id]; !ok {
			return nil, Fail("required_unavailable")
		}
	}
	var questions []Block
	ask := func(title, answer string, ids ...string) {
		refs := []SourceRef{}
		for _, id := range ids {
			b := &blocks[index[id]]
			b.Required = true
			refs = append(refs, b.Refs...)
		}
		questions = append(questions, Block{ID: fmt.Sprintf("handoff/%d", len(questions)+1), Kind: "handoff", Authority: "suggestion", Required: true, Text: title + " · " + answer + " [" + strings.Join(ids, ", ") + "]", Refs: uniqueRefs(refs)})
	}
	// Only copy complete, explicitly labelled lines. Never classify an
	// arbitrary sentence or a superseded observation as a decision.
	labelled := func(title string, ids []string) bool {
		for _, id := range ids {
			b := blocks[index[id]]
			for _, line := range strings.Split(b.Text, "\n") {
				for _, sep := range []string{" · ", "：", ": "} {
					answer, ok := strings.CutPrefix(strings.TrimSpace(line), title+sep)
					if !ok || strings.TrimSpace(answer) == "" || len([]rune(answer)) > 260 {
						continue
					}
					label := map[string]string{"reported": "进展自报", "background": "讨论记录", "requirement": "票面"}[b.Authority]
					if label != "" {
						ask(title, label+" · "+answer, id)
						return true
					}
				}
			}
		}
		return false
	}
	var formal []string
	if _, ok := index["description"]; ok {
		formal = []string{"description"}
	}
	ask("目标", blocks[index["goal"]].Text, "goal")
	switch {
	case labelled("动机", slices.Concat(formal, background)):
	case len(background) > 0:
		ask("动机", "见关联讨论中的原始诉求和更正，未核实内容仅供参考。", background...)
	default:
		ask("动机", "未知。未取得有效关联讨论，可按票核对来源。", "ticket")
	}
	if len(decisions) == 0 {
		decisions = []string{"goal"}
	}
	if !labelled("已确定事项", formal) {
		ask("已确定事项", "按当前要求核对范围和验收条件。", decisions...)
	}
	history := slices.Concat(work, background)
	switch {
	case labelled("否决方案及理由", slices.Concat(formal, history)):
	case len(history) > 0:
		ask("否决方案及理由", "见下列讨论与进展。未明确否决的方案保持未知，失败记录不能视为重试许可。", history...)
	default:
		ask("否决方案及理由", "未知。无可用讨论或进度记录，可按权限查阅历史。", "facts/state")
	}
	resultNote := "未知。未取得当前独立核验记录，可查 evidence。自报与完结不证明交付。"
	resultRefs := []string{"facts/state"}
	if len(verified) > 0 {
		var results []string
		for _, id := range verified {
			results = append(results, blocks[index[id]].Text)
		}
		resultNote = strings.Join(results, " · ") + "。未列出的结果未知。"
		resultRefs = verified
	}
	if len(receipts) > 0 {
		resultNote += " 另见历史回执，按仓库核对提交，不能据此推断当前部署。"
		resultRefs = append(resultRefs, receipts...)
	}
	ask("已验证成果", resultNote, resultRefs...)
	remaining := "按当前进展逐项对照验收条件，缺证据的完成情况未知。"
	if in.Basis.State == "todo" {
		remaining = "尚未开工。按当前要求核对待办范围。"
	}
	if in.Basis.State == "done" || in.Stopped || in.Basis.State == "cancelled" {
		remaining = "仅核对尚未确认的证据，不推断还需执行。"
	}
	if !labelled("未完成项", work) {
		ask("未完成项", remaining, append([]string{"facts/state"}, work...)...)
	}
	next := blocks[index["next"]].Text
	for _, g := range in.Missing {
		if g.Kind == "memory" && g.Reason == "no_hits" {
			next += " 知识检索无命中，仅按已列来源判断。"
			break
		}
	}
	ask("下一步", next, append([]string{"next", "facts/state"}, work...)...)
	return append(questions, blocks...), nil
}
