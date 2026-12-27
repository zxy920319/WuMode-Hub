package activity

import (
	"github.com/google/uuid"
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestReviewIntervals(t *testing.T) {
	turn, a, b, child := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	var events []Event
	add := func(kind, call, sub string, seq, at int64) {
		events = append(events, Event{Kind: kind, ID: uuid.NewString(), Sequence: seq, Generation: 1, ObservedAt: time.Unix(at, 0), Turn: turn, Call: call, Child: sub})
	}
	add("turn_start", "", "", 1, 0)
	add("tool_start", a, "", 2, 1)
	add("tool_start", b, "", 3, 2)
	add("failure", a, "", 4, 3)
	add("tool_start", a, "", 5, 4)
	add("tool_end", b, "", 6, 5)
	add("tool_end", a, "", 7, 6)
	add("wait_user", "", "", 8, 7)
	add("resumed", "", "", 9, 12)
	add("stop", "", "", 10, 40)
	add("child_start", "", child, 1, 3)
	add("child_end", "", child, 2, 9)
	got := ReviewEvents(events)
	if got.ObservedMS != 11000 || got.ActiveMS != 8000 || got.WaitMS != 5000 || got.OverlapMS != 2000 || got.Turns != 1 || got.Calls != 3 || got.Retries != 1 || got.Failures != 1 || got.Incomplete != 0 {
		t.Fatal(got)
	}
	slices.Reverse(events)
	if !reflect.DeepEqual(got, ReviewEvents(append(events, events...))) {
		t.Fatal("unstable replay")
	}
	if gap := ReviewEvents(events[1:]); gap.Incomplete == 0 {
		t.Fatal("invented child end")
	}
	if empty := ReviewEvents(nil); empty.ObservedMS != 0 || empty.Retries != 0 {
		t.Fatal(empty)
	}
}
