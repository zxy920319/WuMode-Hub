package activity

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

var now = time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

func sample(kind string, seq int64) Event {
	return Event{Version: 1, ID: uuid.NewString(), Generation: 2, Sequence: seq, Kind: kind, ObservedAt: now, TTL: 60}
}

func TestIndependentStatus(t *testing.T) {
	// One agent, two sessions. A session does not need a ticket to report.
	a, b := sample("tool_start", 1), sample("wait_approval", 1)
	sessions := map[string]Snapshot{"one": Replay([]Event{a}, now), "two": Replay([]Event{b}, now)}
	if count := Summarize(sessions); count.Running != 1 || count.Waiting != 1 || sessions["two"].WaitingFor != "approval" {
		t.Fatal(sessions)
	}
	host, svc := Health{"up", now, 60}, Health{"failed", now, 30}
	if host.At(now) != "up" || svc.At(now) != "failed" || svc.At(now.Add(30*time.Second)) != "unknown" {
		t.Fatal("independent health")
	}
}
func TestReconnectAndExpiry(t *testing.T) {
	old, a, h := sample("session_end", 99), sample("tool_start", 1), sample("heartbeat", 2)
	old.Generation = 1
	h.ObservedAt = now.Add(50 * time.Second)
	input := []Event{h, old, a, old, a}
	s := Replay(input, h.ObservedAt)
	if s.Activity != "running" || s.LastTool != now || s.Generation != 2 || s.Sequence != 2 {
		t.Fatal(s)
	}
	s = Replay(input, now.Add(time.Minute))
	if !s.Expired || s.Connection != "connected" || s.Activity != "unknown" || s.LastActivity != now || s.LastContact != h.ObservedAt {
		t.Fatal(s)
	}
	s = Replay(input, now.Add(2*time.Minute))
	if s.Connection != "unknown" || s.Availability != "unknown" {
		t.Fatal(s)
	}
}
func TestBoundaries(t *testing.T) {
	for kind, state := range map[string]string{"stop": "idle", "interrupt": "idle", "session_end": "ended", "disconnect": "unknown", "failure": "error", "wait_user": "waiting"} {
		s := Replay([]Event{sample("turn_start", 1), sample(kind, 2)}, now)
		if s.Activity != state || (s.Availability == "offline") != (kind == "disconnect") {
			t.Fatal(kind, s)
		}
	}
}
func TestDecode(t *testing.T) {
	b, _ := json.Marshal(sample("turn_start", 1))
	if _, err := Decode(b, now); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{string(b[:len(b)-1]) + `,"prompt":"forbidden"}`, string(b) + "{}", `{}`} {
		if _, err := Decode([]byte(raw), now); err == nil {
			t.Fatal("accepted invalid payload")
		}
	}
	for _, change := range []func(*Event){
		func(e *Event) { e.Kind = "complete" }, func(e *Event) { e.Kind = "child_start" }, func(e *Event) { e.Turn = "not-an-id" },
		func(e *Event) { e.TTL = 3601 }, func(e *Event) { e.ObservedAt = now.Add(time.Hour) }, func(e *Event) { e.Sequence = 0 },
	} {
		e := sample("turn_start", 1)
		change(&e)
		b, _ = json.Marshal(e)
		if _, err := Decode(b, now); err == nil {
			t.Fatal(e)
		}
	}
}
