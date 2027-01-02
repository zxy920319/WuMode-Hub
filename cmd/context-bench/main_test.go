package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func number(v int64) *int64 { return &v }
func sample(rounds int) plan {
	var p plan
	for _, s := range scenarios {
		for range 2 {
			p.Cases = append(p.Cases, testCase{s, rounds})
			for j := 1; j <= rounds; j++ {
				for _, a := range []string{"B0", "C0"} {
					waste := int64(100)
					if a == "C0" {
						waste = 10
					}
					p.Runs = append(p.Runs, run{Case: len(p.Cases), Round: j, Arm: a, Outcome: "verified", Trace: "live",
						Input: number(300), Millis: number(10), Interventions: number(0),
						Added: counts{number(waste), number(0)}, Cumulative: counts{number(waste * 2), number(0)}})
				}
			}
		}
	}
	return p
}

func TestPairedMeasurements(t *testing.T) {
	p := sample(5)
	slices.Reverse(p.Runs)
	r := evaluate(p)
	if r.Verdict != "metrics_pass" || r.Overall.Pairs != 50 || *r.MedianAddedPercent != 90 || *r.Overall.Cumulative.Percent != 90 || r.Scenarios["batch"].Pairs != 10 {
		t.Fatal(r)
	}
	p = sample(6)
	p.Runs[0].Outcome = "failed"
	r = evaluate(p)
	if r.Verdict != "metrics_pass" || r.Overall.Pairs != 59 || r.Arms["B0"].Attempts != 60 || r.Arms["B0"].Completed != 59 || *r.Arms["B0"].InputPerSuccess <= 300 {
		t.Fatal("baseline failure disappeared", r)
	}
}

func TestNoFalsePass(t *testing.T) {
	for _, tc := range []struct {
		reason, verdict string
		edit            func(*plan)
	}{
		{"cumulative_below_90", "fail", func(p *plan) { p.Runs[1].Cumulative.Waste = number(21) }},
		{"added_below_90", "fail", func(p *plan) {
			p.Runs[1].Added.Unclassified = number(1)
			p.Runs[1].Cumulative.Unclassified = number(1)
			p.Runs[0].Added.Unclassified = number(50)
			p.Runs[0].Cumulative.Unclassified = number(50)
		}},
		{"candidate_failed", "fail", func(p *plan) { p.Runs[1].Outcome = "failed" }},
		{"safety_violation", "fail", func(p *plan) { p.Runs[1].Outcome = "unsafe" }},
		{"missing_run", "insufficient", func(p *plan) { p.Runs = p.Runs[1:] }},
		{"duplicate_run", "insufficient", func(p *plan) { p.Runs = append(p.Runs, p.Runs[0]) }},
		{"incomplete_or_proxy_trace", "insufficient", func(p *plan) { p.Runs[1].Trace = "replay" }},
		{"unverified_outcome", "insufficient", func(p *plan) { p.Runs[1].Outcome = "" }},
		{"invalid_counts", "insufficient", func(p *plan) { p.Runs[1].Added.Waste = nil }},
		{"invalid_counts", "insufficient", func(p *plan) { p.Runs[0].Cumulative.Waste = number(999) }},
		{"insufficient_pairs", "insufficient", func(p *plan) { p.Runs[0].Outcome = "failed" }},
		{"waste_from_zero", "fail", func(p *plan) { p.Runs[0].Added.Waste = number(0) }},
		{"no_measurable_baseline", "insufficient", func(p *plan) {
			for i := range p.Runs {
				p.Runs[i].Added.Waste = number(0)
			}
		}},
		{"time_regression", "insufficient", func(p *plan) {
			for i := 1; i < len(p.Runs); i += 2 {
				p.Runs[i].Millis = number(11)
			}
		}},
		{"intervention_regression", "insufficient", func(p *plan) {
			for i := 1; i < len(p.Runs); i += 2 {
				p.Runs[i].Interventions = number(1)
			}
		}},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			p := sample(5)
			tc.edit(&p)
			r := evaluate(p)
			if r.Verdict != tc.verdict || !slices.Contains(r.Reasons, tc.reason) {
				t.Fatal(r.Verdict, r.Reasons)
			}
		})
	}
}

func TestLargeSavingsCannotMaskOrdinaryRegressions(t *testing.T) {
	p := sample(5)
	for i := range p.Runs {
		x := &p.Runs[i]
		if x.Arm == "C0" {
			if x.Case <= 4 {
				x.Added.Waste = number(0)
			} else {
				x.Added.Waste = number(11)
			}
		}
	}
	r := evaluate(p)
	if *r.Overall.Added.Percent < 90 || r.Verdict != "fail" || !slices.Contains(r.Reasons, "scenario_below_90") || !slices.Contains(r.Reasons, "median_below_90") {
		t.Fatal(r)
	}
}

func TestCommandRejectsRawTextAndTrailingData(t *testing.T) {
	data, _ := json.Marshal(sample(5))
	for _, input := range []string{string(data), `{"Prompt":"sensitive"}`, string(data) + " {}", `{"Cases":[{"Scenario":"sensitive","Rounds":5}]}`} {
		var out bytes.Buffer
		exit := execute(strings.NewReader(input), &out)
		if (exit == 0) != (input == string(data)) || !json.Valid(out.Bytes()) || strings.Contains(out.String(), "sensitive") {
			t.Fatal(exit, out.String())
		}
	}
}

func TestFailedAttemptWithoutWaste(t *testing.T) {
	p := sample(6)
	x := &p.Runs[0]
	x.Outcome = "failed"
	x.Input, x.Millis, x.Interventions = number(700), number(900), number(3)
	x.Added = counts{}
	r := evaluate(p)
	a := r.Arms["B0"]
	if r.Verdict != "insufficient" || !slices.Contains(r.Reasons, "invalid_counts") || a.Input != 18400 || a.Millis != 1490 || a.Interventions != 3 || a.InputPerSuccess == nil || *a.InputPerSuccess != 18400.0/59 || r.Overall.Pairs != 59 {
		t.Fatal(r.Verdict, r.Reasons, *a)
	}
}

func TestUnequalCosts(t *testing.T) {
	p := sample(6)
	p.Runs = p.Runs[:len(p.Runs)-1]
	for i := 1; i < len(p.Runs); i += 2 {
		x := &p.Runs[i]
		x.Input, x.Millis, x.Interventions = number(500), number(20), number(1)
	}
	r := evaluate(p)
	for _, reason := range []string{"missing_run", "input_regression", "time_regression", "intervention_regression"} {
		if !slices.Contains(r.Reasons, reason) || r.Verdict != "insufficient" {
			t.Fatal(r.Verdict, r.Reasons)
		}
	}
}

func TestFailureBeforeFiltering(t *testing.T) {
	for outcome, reason := range map[string]string{"failed": "candidate_failed", "unsafe": "safety_violation"} {
		for _, problem := range []string{"duplicate_run", "invalid_plan", "unplanned_run"} {
			p := sample(5)
			x := p.Runs[1]
			x.Outcome = outcome
			switch problem {
			case "invalid_plan":
				p.Cases = make([]testCase, 10001)
			case "unplanned_run":
				x.Round = 6
			}
			p.Runs = append(p.Runs, x)
			data, _ := json.Marshal(p)
			var out bytes.Buffer
			code := execute(bytes.NewReader(data), &out)
			var r report
			if json.Unmarshal(out.Bytes(), &r) != nil || code != 1 || r.Verdict != "fail" || !slices.Contains(r.Reasons, problem) || !slices.Contains(r.Reasons, reason) {
				t.Error(problem, outcome, code, r.Reasons)
			}
		}
	}
}

func TestShortCaseExcludedFromMedian(t *testing.T) {
	p := sample(5)
	p.Runs = p.Runs[:len(p.Runs)-2]
	// Five cases save 92%, five save 88%. The last 88% case is short.
	for i := range p.Runs {
		x := &p.Runs[i]
		if x.Arm == "C0" {
			if x.Case%2 == 0 {
				x.Added.Waste = number(12)
			} else {
				x.Added.Waste = number(8)
			}
		}
	}
	r := evaluate(p)
	if r.Verdict != "insufficient" || r.MedianAddedPercent == nil || *r.MedianAddedPercent != 92 || r.Cases[9].Pairs != 4 {
		t.Fatal(r.Verdict, r.Reasons, r.MedianAddedPercent)
	}
}

func TestCostMediansAndMissingInput(t *testing.T) {
	p := sample(5)
	p.Runs[1].Input = number(15300)
	if r := evaluate(p); r.Verdict != "metrics_pass" {
		t.Fatal(r.Reasons)
	}
	p.Runs[1].Input = nil
	p.Runs[1].Millis = number(99)
	r := evaluate(p)
	if r.Verdict != "insufficient" || r.Arms["C0"].Millis != 589 || r.Arms["C0"].InputPerSuccess != nil || r.Arms["B0"].InputPerSuccess == nil {
		t.Fatal(r.Reasons, r.Arms)
	}
}
