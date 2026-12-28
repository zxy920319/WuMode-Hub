package automation

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

type Request struct {
	Admin      json.RawMessage `json:"admin,omitempty"`
	Action     string          `json:"action"`
	Definition uuid.UUID       `json:"definition_id,omitempty"`
	Ticket     uuid.UUID       `json:"ticket_id,omitempty"`
	Label      string          `json:"label,omitempty"`
	Run        uuid.UUID       `json:"run_id,omitempty"`
	Cursor     int64           `json:"cursor,omitempty"`
	Reason     string          `json:"reason,omitempty"`
	Submission *Submission     `json:"submission,omitempty"`
}

type Progress struct {
	Supplement  string      `json:"supplement,omitempty"`
	Notice      *Notice     `json:"notice,omitempty"`
	Batch       *Batch      `json:"batch,omitempty"`
	Prior       string      `json:"paused_from,omitempty"`
	Planning    *Planning   `json:"planning,omitempty"`
	Grant       int64       `json:"grant_version,omitempty"`
	Device      uuid.UUID   `json:"device_id,omitempty"`
	DeviceLease uuid.UUID   `json:"device_lease,omitempty"`
	Wait        string      `json:"wait_reason,omitempty"`
	Status      string      `json:"status"`
	Cursor      int64       `json:"cursor"`
	Position    int         `json:"position"`
	Generation  int64       `json:"generation"`
	Attempt     int         `json:"attempt"`
	Parameters  Parameters  `json:"parameters"`
	Input       int64       `json:"input_revision"`
	Snapshot    uuid.UUID   `json:"snapshot_id"`
	Assignment  *Assignment `json:"assignment,omitempty"`
}

type Run struct {
	ID         uuid.UUID  `json:"run_id"`
	Definition uuid.UUID  `json:"definition_id"`
	Revision   uuid.UUID  `json:"revision_id"`
	Ticket     uuid.UUID  `json:"ticket_id"`
	Actor      uuid.UUID  `json:"actor_id"`
	Session    *uuid.UUID `json:"session_id,omitempty"`
	Progress   Progress   `json:"progress"`
}

type Receipt struct {
	ID     uuid.UUID `json:"run_id"`
	Status string    `json:"status"`
	Cursor int64     `json:"cursor"`
}

type Event struct {
	Seq    int64           `json:"seq"`
	Step   string          `json:"step_id"`
	Kind   string          `json:"event"`
	Actor  uuid.UUID       `json:"actor_id"`
	Effect *uuid.UUID      `json:"effect_id,omitempty"`
	Detail json.RawMessage `json:"detail"`
	At     time.Time       `json:"at"`
}

type View struct {
	Steps    []Operation     `json:"steps,omitempty"`
	Controls []string        `json:"controls,omitempty"`
	Next     string          `json:"next_action,omitempty"`
	Context  json.RawMessage `json:"context,omitempty"`
	Run
	OutputSchema json.RawMessage `json:"output_schema,omitempty"`
	Events       []Event         `json:"events"`
	Prompt       []Prompt        `json:"prompts,omitempty"`
	Title        string          `json:"ticket_title,omitempty"`
	Description  string          `json:"description,omitempty"`
}

type Fault string

func (f Fault) Error() string { return string(f) }

const (
	Denied   Fault = "forbidden"
	Stale    Fault = "stale_lease"
	Changed  Fault = "context_changed"
	Conflict Fault = "request_conflict"
	Invalid  Fault = "invalid_output"
)
