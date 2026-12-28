package contextpack

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestHistoricalReceiptIsALeadNotVerification(t *testing.T) {
	receipt := sample("receipt/closed", "historical-only-canary", true)
	receipt.Kind, receipt.State, receipt.Authority = "receipt", "historical", "reported"
	blocks := []Block{sample("ticket", "Ticket", true), sample("goal", "Goal", true), sample("facts/state", "done", true), sample("next", "review", true), receipt}
	got, err := handoff(Input{Basis: Basis{FactsRevision: "rev", State: "done"}}, blocks)
	if err != nil {
		t.Fatal(err)
	}
	q := got[4]
	if !strings.Contains(q.Text, "未知") || !strings.Contains(q.Text, "历史回执") || strings.Contains(q.Text, "canary") || !slices.Contains(q.Refs, receipt.Refs[0]) {
		t.Fatal("history is evidence of a past report only", q)
	}
}

func TestHandoffSeven(t *testing.T) {
	in := fixture()
	in.TicketKey = "DEMO-17"
	goal := sample("goal", "只核对输出", true)
	goal.Authority = "requirement"
	detail := sample("description", "动机 · 防止遗漏\n已确定事项 · 按批次计数", true)
	detail.Authority = "requirement"
	in.Blocks = append(in.Blocks, goal, detail)
	f := Facts{Schema: FactsSchema, TicketID: "17", SnapshotID: "s1", State: "in_progress", RowVersion: 2, Revision: "r1", Execution: "run1", Next: "reconcile_execution", Availability: map[string]string{}, Acceptance: map[string]string{"AC-1": "obs"}, Records: []Fact{{ID: "obs", Kind: "checks", Source: "provider_verified", Outcome: "fail", Version: "v1"}, {ID: "old", Kind: "checks", Source: "provider_verified", Outcome: "pass", Version: "v0", Historical: true}}, Progress: &Fact{Kind: "progress", Source: "agent_report", ID: "p", Version: "2", Outcome: "unknown", Summary: "自报\n否决方案及理由 · A 丢失边界行\n未完成项 · B 还缺跨页计数"}}
	if err := ApplyFacts(&in, f); err != nil {
		t.Fatal(err)
	}
	in.PendingReceipt = true
	in.Missing = []Gap{{Kind: "memory", Reason: "no_hits"}}
	for _, format := range []string{"markdown", "json"} {
		opts := Options{Mode: "full", Format: format}
		res, err := Compile(in, opts)
		if err != nil || res.Status != "complete" || res.Advice != "reconcile" {
			t.Fatal(res.Status, err)
		}
		var text string
		if format == "json" {
			var blocks []Block
			if err := json.Unmarshal(res.Payload.(json.RawMessage), &blocks); err != nil {
				t.Fatal(err)
			}
			for _, b := range blocks[:7] {
				if b.Kind != "handoff" || !b.Required || len(res.Citations[b.ID]) == 0 {
					t.Fatal(b)
				}
				text += b.Text + "\n"
			}
		} else {
			text = strings.Join(strings.Split(res.Payload.(string), "\n")[:7], "\n")
		}
		for _, s := range []string{"目标", "防止遗漏", "按批次计数", "A 丢失边界行", "fail AC-1", "B 还缺跨页计数", "先核对回执", "检索无命中"} {
			if !strings.Contains(text, s) {
				t.Fatal(format, s, text)
			}
		}
		if strings.Contains(text, "pass") {
			t.Fatal("old result was promoted")
		}
		opts.Budget = res.Metering.Units
		if exact, err := Compile(in, opts); err != nil || !reflect.DeepEqual(res.Payload, exact.Payload) {
			t.Fatal("exact", err)
		}
		opts.Budget = 512
		_, err = Compile(in, opts)
		var p *Problem
		if !errors.As(err, &p) || p.Code != "budget_required" || p.RequiredUnits <= 512 {
			t.Fatal(err)
		}
		opts.Budget = p.RequiredUnits
		extra := in
		extra.Blocks = append(slices.Clone(in.Blocks), sample("large", strings.Repeat("x", 9000), false))
		if exact, err := Compile(extra, opts); err != nil || !slices.Contains(exact.Omitted, "large") {
			t.Fatal(err)
		}
		opts.Budget--
		if _, err = Compile(extra, opts); err == nil {
			t.Fatal("short by one")
		}
	}
	for _, reason := range []string{"denied", "index_lag", "redacted", "offline"} {
		in.Missing = []Gap{{Kind: "memory", Reason: reason}}
		if _, err := Compile(in, Options{Mode: "full"}); err == nil {
			t.Fatal(reason)
		}
	}
}
