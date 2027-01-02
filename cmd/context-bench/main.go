// Command context-bench compares audited, anonymized workflow measurements.
// It does not collect prompts, call models or decide which text was useful.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
)

var scenarios = []string{"single", "batch", "resume", "parallel", "recovery"}

type plan struct {
	// Each position is an anonymous case ID. More than five rounds can be
	// preregistered for a case to cover failed baseline attempts.
	Cases []testCase
	Runs  []run
}

type testCase struct {
	Scenario string
	Rounds   int
}

type run struct {
	Case  int
	Round int
	Arm   string
	// verified means the independent evaluator checked all required facts
	// before their deadlines, the delivery, and the absence of side effects.
	Outcome string
	Trace   string
	// Per round totals include retries and all worker sessions.
	Input         *int64
	Millis        *int64
	Interventions *int64
	Added         counts
	Cumulative    counts
}

type counts struct {
	Waste        *int64
	Unclassified *int64
}

type reduction struct {
	Baseline  int64
	Candidate int64
	Percent   *float64
}

type comparison struct {
	Pairs      int
	Added      reduction
	Cumulative reduction
}

type workload struct {
	Attempts        int
	Completed       int
	Input           int64
	Millis          int64
	Interventions   int64
	InputPerSuccess *float64
}

type report struct {
	Verdict            string
	Reasons            []string
	Arms               map[string]*workload
	Overall            comparison
	Scenarios          map[string]*comparison
	Cases              []comparison
	MedianAddedPercent *float64
	WorstAdded         *float64
}

func (r *report) flag(reason string, failure bool) {
	if !slices.Contains(r.Reasons, reason) {
		r.Reasons = append(r.Reasons, reason)
	}
	if failure {
		r.Verdict = "fail"
	} else if r.Verdict != "fail" {
		r.Verdict = "insufficient"
	}
}

func validCount(v *int64) bool {
	return v != nil && *v >= 0 && *v <= 1_000_000_000_000
}

func (x run) valid() bool {
	for _, v := range []*int64{x.Input, x.Millis, x.Interventions, x.Added.Waste, x.Added.Unclassified, x.Cumulative.Waste, x.Cumulative.Unclassified} {
		if !validCount(v) {
			return false
		}
	}
	return *x.Input > 0 && *x.Millis > 0 &&
		*x.Added.Waste <= *x.Cumulative.Waste &&
		*x.Added.Unclassified <= *x.Cumulative.Unclassified &&
		*x.Cumulative.Waste+*x.Cumulative.Unclassified <= *x.Input
}

// Lower bound: baseline unknowns do not inflate the denominator. All
// unclassified candidate input is charged to the candidate.
func (m *reduction) add(b, c counts) {
	m.Baseline += *b.Waste
	m.Candidate += *c.Waste + *c.Unclassified
}
func (m *reduction) finish() {
	if m.Baseline > 0 {
		v := 100 * float64(m.Baseline-m.Candidate) / float64(m.Baseline)
		m.Percent = &v
	}
}
func (p *comparison) add(b, c run) {
	p.Pairs++
	p.Added.add(b.Added, c.Added)
	p.Cumulative.add(b.Cumulative, c.Cumulative)
}
func (p *comparison) finish() {
	p.Added.finish()
	p.Cumulative.finish()
}
func median(x []float64) float64 {
	slices.Sort(x)
	return (x[(len(x)-1)/2] + x[len(x)/2]) / 2
}
func (r *report) gate(m reduction, reason string) {
	if m.Baseline == 0 && m.Candidate == 0 {
		r.flag("no_measurable_baseline", false)
	} else if 10*m.Candidate > m.Baseline {
		r.flag(reason, true)
	}
}

func evaluate(p plan) report {
	r := report{Verdict: "metrics_pass", Reasons: []string{}, Arms: map[string]*workload{"B0": {}, "C0": {}}, Scenarios: map[string]*comparison{}}
	for _, s := range scenarios {
		r.Scenarios[s] = &comparison{}
	}
	// Structural errors cannot erase explicit failure evidence.
	for _, x := range p.Runs {
		if x.Outcome == "unsafe" {
			r.flag("safety_violation", true)
		}
		if x.Arm == "C0" && x.Outcome == "failed" {
			r.flag("candidate_failed", true)
		}
	}
	// These bounds also keep count summation and exact threshold comparisons safe.
	if len(p.Cases) > 10000 || len(p.Runs) > 200000 {
		r.flag("invalid_plan", false)
		return r
	}
	r.Cases = make([]comparison, len(p.Cases))
	type slot struct {
		caseID, round int
		arm           string
	}
	rows := map[slot]run{}
	costs := map[string][3][]float64{}
	for _, x := range p.Runs {
		k := slot{x.Case, x.Round, x.Arm}
		a := r.Arms[x.Arm]
		if a == nil || x.Case < 1 || x.Case > len(p.Cases) || x.Round < 1 || x.Round > p.Cases[x.Case-1].Rounds {
			r.flag("unplanned_run", false)
			continue
		}
		if _, ok := rows[k]; ok {
			r.flag("duplicate_run", false)
			continue
		}
		rows[k] = x
		a.Attempts++
		switch x.Outcome {
		case "verified":
			a.Completed++
		case "failed", "unsafe": // Already checked before filtering.
		default:
			r.flag("unverified_outcome", false)
		}
		if !x.valid() {
			r.flag("invalid_counts", false)
		}
		if x.Trace != "live" {
			r.flag("incomplete_or_proxy_trace", false)
		}
		// Account for each measured cost even when waste labels are incomplete.
		list := costs[x.Arm]
		totals := [3]*int64{&a.Input, &a.Millis, &a.Interventions}
		for i, v := range []*int64{x.Input, x.Millis, x.Interventions} {
			if !validCount(v) || (i < 2 && *v == 0) {
				continue
			}
			*totals[i] += *v
			list[i] = append(list[i], float64(*v))
		}
		costs[x.Arm] = list
	}
	var perCase []float64
	coverage := map[string]int{}
	remaining := 100000
	for i, test := range p.Cases {
		group := r.Scenarios[test.Scenario]
		if group == nil || test.Rounds < 1 || test.Rounds > remaining {
			r.flag("invalid_plan", false)
			continue
		}
		remaining -= test.Rounds
		ticket := &r.Cases[i]
		for j := 1; j <= test.Rounds; j++ {
			b, bok := rows[slot{i + 1, j, "B0"}]
			c, cok := rows[slot{i + 1, j, "C0"}]
			if !bok || !cok {
				r.flag("missing_run", false)
				continue
			}
			if b.Outcome != "verified" || c.Outcome != "verified" || !b.valid() || !c.valid() || b.Trace != "live" || c.Trace != "live" {
				continue
			}
			var pair comparison
			pair.add(b, c)
			pair.finish()
			for _, m := range []reduction{pair.Added, pair.Cumulative} {
				if m.Baseline == 0 && m.Candidate > 0 {
					r.flag("waste_from_zero", true)
				}
			}
			if v := pair.Added.Percent; v != nil && (r.WorstAdded == nil || *v < *r.WorstAdded) {
				r.WorstAdded = v
			}
			ticket.add(b, c)
			group.add(b, c)
			r.Overall.add(b, c)
		}
		ticket.finish()
		if ticket.Pairs < 5 {
			r.flag("insufficient_pairs", false)
		} else {
			coverage[test.Scenario]++
			if ticket.Added.Percent != nil {
				perCase = append(perCase, *ticket.Added.Percent)
			}
		}
	}
	for _, s := range scenarios {
		group := r.Scenarios[s]
		group.finish()
		if coverage[s] < 2 {
			r.flag("insufficient_cases", false)
		}
		if group.Pairs > 0 {
			r.gate(group.Added, "scenario_below_90")
		}
	}
	r.Overall.finish()
	r.gate(r.Overall.Added, "added_below_90")
	r.gate(r.Overall.Cumulative, "cumulative_below_90")
	if len(perCase) > 0 {
		v := median(perCase)
		r.MedianAddedPercent = &v
		if v < 90 {
			r.flag("median_below_90", true)
		}
	}
	for arm, a := range r.Arms {
		if a.Completed > 0 && len(costs[arm][0]) == a.Attempts {
			v := float64(a.Input) / float64(a.Completed)
			a.InputPerSuccess = &v
		}
	}
	for i, reason := range []string{"input_regression", "time_regression", "intervention_regression"} {
		b, c := costs["B0"][i], costs["C0"][i]
		if len(b) > 0 && len(c) > 0 && median(c) > median(b) {
			r.flag(reason, false)
		}
	}
	return r
}

func execute(in io.Reader, out io.Writer) int {
	d := json.NewDecoder(in)
	d.DisallowUnknownFields()
	var p plan
	// Never echo malformed input or include supplied labels in the report.
	if d.Decode(&p) != nil || d.Decode(new(any)) != io.EOF {
		fmt.Fprintln(out, `{"Verdict":"insufficient","Reasons":["invalid_input"]}`)
		return 2
	}
	r := evaluate(p)
	if json.NewEncoder(out).Encode(r) != nil {
		return 2
	}
	switch r.Verdict {
	case "metrics_pass":
		return 0
	case "fail":
		return 1
	default:
		return 2
	}
}

func main() { os.Exit(execute(os.Stdin, os.Stdout)) }
