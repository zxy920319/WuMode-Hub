package activity

import (
	"cmp"
	"slices"
	"time"
)

// Span references are opaque Activity v1 aliases. No text from the tool,
// workspace, identity envelope, or task report is part of the projection.
type Span struct {
	Kind, Turn, Child, Call, StartID, EndID string
	Start, End                              time.Time
	Millis                                  int64
}
type Review struct {
	Calls, Failures, Retries, Incomplete    int
	ActiveMS, WaitMS, OverlapMS, ObservedMS int64
	Turns                                   int
	Spans                                   []Span
}
type spanKey struct {
	generation              int64
	child, turn, call, kind string
}
type interval struct {
	at         time.Time
	work, wait int
}

// ReviewEvents expects one authorized, execution-scoped stream. Sequences
// restart independently for each child and reconnect generation.
func ReviewEvents(input []Event) Review {
	events := slices.Clone(input)
	slices.SortFunc(events, func(a, b Event) int {
		return cmp.Or(cmp.Compare(a.Generation, b.Generation), cmp.Compare(a.Child, b.Child), cmp.Compare(a.Sequence, b.Sequence), cmp.Compare(a.ID, b.ID))
	})
	r := Review{Spans: []Span{}}
	open := map[spanKey]Event{}
	seen := map[string]bool{}
	failed := map[spanKey]bool{}
	edges := []interval{}
	var prev Event
	terminal := false
	for _, e := range events {
		if seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		if e.Generation != prev.Generation || e.Child != prev.Child {
			terminal = false
			prev = Event{}
		}
		if terminal {
			continue
		}
		if e.Sequence <= prev.Sequence {
			r.Incomplete++
			continue
		}
		if e.Sequence != prev.Sequence+1 {
			r.Incomplete++
		}
		prev = e
		k := spanKey{e.Generation, e.Child, e.Turn, e.Call, "tool"}
		start := func() {
			if _, ok := open[k]; ok {
				r.Incomplete++
				return
			}
			open[k] = e
		}
		finish := func() {
			a, ok := open[k]
			if !ok {
				r.Incomplete++
				return
			}
			delete(open, k)
			if e.ObservedAt.Before(a.ObservedAt) {
				r.Incomplete++
				return
			}
			d := e.ObservedAt.Sub(a.ObservedAt)
			r.Spans = append(r.Spans, Span{a.Kind, a.Turn, a.Child, a.Call, a.ID, e.ID, a.ObservedAt, e.ObservedAt, d.Milliseconds()})
			if k.kind == "turn" {
				return
			}
			work, wait := 1, 0
			if k.kind == "wait" {
				work, wait = 0, 1
			}
			edges = append(edges, interval{a.ObservedAt, work, wait}, interval{e.ObservedAt, -work, -wait})
		}
		switch e.Kind {
		case "turn_start":
			if e.Turn == "" {
				r.Incomplete++
				continue
			}
			k.kind = "turn"
			k.call = ""
			start()
			r.Turns++
		case "stop":
			k.kind = "turn"
			k.call = ""
			finish()
		case "tool_start", "tool_end":
			if e.Call == "" {
				r.Incomplete++
				continue
			}
			if e.Kind == "tool_end" {
				finish()
				continue
			}
			if failed[k] {
				delete(failed, k)
				r.Retries++
			}
			if _, exists := open[k]; !exists {
				r.Calls++
			}
			start()
		case "failure":
			r.Failures++
			if _, ok := open[k]; e.Call != "" && ok {
				finish()
				failed[k] = true
			}
		case "child_start", "child_end":
			k.kind = "child"
			k.call = ""
			if e.Kind == "child_start" {
				start()
			} else {
				finish()
				terminal = true
			}
		case "wait_approval", "wait_user", "resumed":
			k.kind = "wait"
			k.call = ""
			if e.Kind == "resumed" {
				finish()
			} else {
				start()
			}
		case "session_end", "disconnect":
			terminal = true
		case "interrupt":
			for ref := range open {
				if ref.child == e.Child && ref.generation == e.Generation {
					delete(open, ref)
					r.Incomplete++
				}
			}
		}
	}
	r.Incomplete += len(open)
	// Sweep edges once. Observed wall time is a union, never a sum across tools.
	slices.SortFunc(edges, func(a, b interval) int { return a.at.Compare(b.at) })
	var last time.Time
	var active, waiting, both time.Duration
	work, wait := 0, 0
	for _, e := range edges {
		d := e.at.Sub(last)
		if work > 0 {
			active += d
		}
		if wait > 0 {
			waiting += d
		}
		if work > 0 && wait > 0 {
			both += d
		}
		work += e.work
		wait += e.wait
		last = e.at
	}
	r.ActiveMS = active.Milliseconds()
	r.WaitMS = waiting.Milliseconds()
	r.OverlapMS = both.Milliseconds()
	r.ObservedMS = (active + waiting - both).Milliseconds()
	slices.SortStableFunc(r.Spans, func(a, b Span) int { return a.Start.Compare(b.Start) })
	return r
}
