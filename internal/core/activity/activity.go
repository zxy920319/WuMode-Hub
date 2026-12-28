// Package activity projects observations only. It never mutates ticket ownership.
package activity

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"time"

	"github.com/google/uuid"
)

// Event is scoped by the authenticated device, provider and session. Optional
// references are local opaque aliases, never prompts, native IDs or tool input.
type Event struct {
	Version    int       `json:"version"`
	ID         string    `json:"event_id"`
	Generation int64     `json:"generation"`
	Sequence   int64     `json:"sequence"`
	ObservedAt time.Time `json:"observed_at"`
	TTL        int       `json:"ttl_seconds"`
	Kind       string    `json:"kind"`
	Turn       string    `json:"turn,omitempty"`
	Child      string    `json:"child,omitempty"`
	Call       string    `json:"call,omitempty"`
}

var ErrInvalid = errors.New("invalid activity observation")

func Decode(raw []byte, now time.Time) (Event, error) {
	var e Event
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&e) != nil || dec.Decode(new(any)) != io.EOF || e.Version != 1 || e.Generation < 1 || e.Sequence < 1 ||
		e.TTL < 1 || e.TTL > 3600 || e.ObservedAt.IsZero() || e.ObservedAt.After(now) || e.ID == "" {
		return Event{}, ErrInvalid
	}
	for _, ref := range []string{e.ID, e.Turn, e.Child, e.Call} {
		if ref != "" {
			id, err := uuid.Parse(ref)
			if err != nil || id == uuid.Nil || id.String() != ref {
				return Event{}, ErrInvalid
			}
		}
	}
	switch e.Kind {
	case "session_start", "turn_start", "tool_start", "tool_end", "wait_user", "wait_approval", "resumed", "stop", "interrupt", "session_end", "failure", "heartbeat", "disconnect":
	case "child_start", "child_end":
		if e.Child == "" {
			return Event{}, ErrInvalid
		}
	default:
		return Event{}, ErrInvalid
	}
	return e, nil
}

type Snapshot struct {
	Activity     string    `json:"activity"`
	Availability string    `json:"availability"`
	Connection   string    `json:"connection"`
	WaitingFor   string    `json:"waiting_for,omitempty"`
	LastContact  time.Time `json:"last_contact"`
	LastActivity time.Time `json:"last_activity"`
	LastTool     time.Time `json:"last_tool"`
	ExpiresAt    time.Time `json:"expires_at"`
	Expired      bool      `json:"expired"`
	Generation   int64     `json:"generation"`
	Sequence     int64     `json:"sequence"`
}

// Replay accepts one session (or one child) in any delivery order. Sequence
// numbers are unique within a generation. Reconnects use a new generation.
func Replay(events []Event, now time.Time) Snapshot {
	s := Snapshot{Activity: "unknown", Availability: "unknown", Connection: "unknown"}
	for _, e := range events {
		s.Generation = max(s.Generation, e.Generation)
	}
	ordered := slices.Clone(events)
	slices.SortFunc(ordered, func(a, b Event) int {
		if a.Sequence < b.Sequence {
			return -1
		}
		if a.Sequence > b.Sequence {
			return 1
		}
		return 0
	})
	var contactExpiry time.Time
	for _, e := range ordered {
		if e.Generation != s.Generation || e.Sequence <= s.Sequence || s.Activity == "ended" || s.Availability == "offline" {
			continue
		}
		s.Sequence = e.Sequence
		s.LastContact = e.ObservedAt
		contactExpiry = e.ObservedAt.Add(time.Duration(e.TTL) * time.Second)
		s.Connection = "connected"
		if e.Kind == "heartbeat" {
			continue
		}
		s.ExpiresAt = contactExpiry
		s.LastActivity = e.ObservedAt
		s.Availability = "available"
		s.WaitingFor = ""
		switch e.Kind {
		case "session_start":
			s.Activity = "unknown"
		case "turn_start", "resumed", "child_start":
			s.Activity = "running"
		case "tool_start", "tool_end":
			s.Activity = "running"
			s.LastTool = e.ObservedAt
		case "wait_approval", "wait_user":
			s.Activity = "waiting"
			s.WaitingFor = e.Kind[5:]
		case "stop", "interrupt":
			s.Activity = "idle"
		case "failure":
			s.Activity = "error"
		case "session_end", "child_end":
			s.Activity = "ended"
			s.Availability = "ended"
			s.Connection = "unknown"
		case "disconnect":
			s.Activity = "unknown"
			s.Availability = "offline"
			s.Connection = "disconnected"
		}
	}
	if s.Connection == "connected" && !now.Before(contactExpiry) {
		s.Connection = "unknown"
	}
	if s.Availability != "ended" && !s.ExpiresAt.IsZero() && !now.Before(s.ExpiresAt) {
		s.Activity = "unknown"
		s.Availability = "unknown"
		s.WaitingFor = ""
		s.Expired = true
		if s.Connection == "disconnected" {
			s.Connection = "unknown"
		}
	}
	return s
}

// Summary counts unique, authorized session observations for one agent.
// A waiting session is visible even while another session is running.
type Summary struct {
	Running int `json:"running"`
	Waiting int `json:"waiting"`
	Unknown int `json:"unknown"`
}

func Summarize(sessions map[string]Snapshot) (s Summary) {
	for _, v := range sessions {
		switch v.Activity {
		case "running":
			s.Running++
		case "waiting":
			s.Waiting++
		case "unknown":
			s.Unknown++
		}
	}
	return s
}

// Health represents an independently authorized device or service sample.
// A device being up says nothing about a service running on it.
type Health struct {
	State      string    `json:"state"`
	ObservedAt time.Time `json:"observed_at"`
	TTL        int       `json:"ttl_seconds"`
}

func (h Health) At(now time.Time) string {
	if h.TTL >= 1 && h.TTL <= 3600 && !h.ObservedAt.After(now) && now.Before(h.ObservedAt.Add(time.Duration(h.TTL)*time.Second)) {
		switch h.State {
		case "up", "down", "degraded", "failed", "recovered":
			return h.State
		}
	}
	return "unknown"
}
