// Package remote defines the versioned HTTPS contract shared by Core and the CLI.
package remote

import (
	"encoding/json"
	"github.com/google/uuid"
)

const Prefix = "/remote/v1/"
const Version = "1"

const ResponseLimit = 32 << 20

// RequestLimit includes the project and native session added by the CLI.
func RequestLimit(action string) int64 {
	if action == "files" {
		return 12 << 20
	}
	if action == "complete" {
		return 256 << 10
	}
	if action == "manage" || action == "history" {
		return 2 << 20
	}
	return 4096
}

type Hop struct {
	PR                   int64
	Head, Result, Target string
}
type Merge struct {
	Onward       []Hop            `json:"onward,omitempty"`
	Additional   map[string][]Hop `json:"additional,omitempty"`
	Contribution string           `json:"contribution,omitempty"`
	PR           int64            `json:"pr"`
	Head         string           `json:"head"`
	Result       string           `json:"result"`
}
type Request struct {
	Launch         *uuid.UUID        `json:"launch,omitempty"`
	HistoryPage    string            `json:"history_page,omitempty"`
	BeforeRevision int64             `json:"before_revision,omitempty"`
	ExactRevision  int64             `json:"exact_revision,omitempty"`
	AfterSession   *uuid.UUID        `json:"after_session,omitempty"`
	Offset         int               `json:"offset,omitempty"`
	Kind           string            `json:"kind,omitempty"`
	Title          string            `json:"title,omitempty"`
	Source         string            `json:"source,omitempty"`
	Object         uuid.UUID         `json:"object_id,omitempty"`
	Task           json.RawMessage   `json:"task,omitempty"`
	Target         string            `json:"target_branch,omitempty"`
	Recipient      uuid.UUID         `json:"recipient_session_id,omitempty"`
	Merges         []Merge           `json:"merges,omitempty"`
	Evidence       map[string]string `json:"evidence,omitempty"`
	Project        uuid.UUID         `json:"project_id"`
	Native         string            `json:"native_id"`
	TicketKey      string            `json:"ticket_key,omitempty"`
	Ticket         uuid.UUID         `json:"ticket_id,omitempty"`
	Version        int64             `json:"row_version,omitempty"`
	Key            uuid.UUID         `json:"request_id,omitempty"`
	Snapshot       uuid.UUID         `json:"snapshot_id,omitempty"`
	Execution      uuid.UUID         `json:"execution_id,omitempty"`
	Workspace      json.RawMessage   `json:"workspace_report,omitempty"`
	Summary        string            `json:"summary,omitempty"`
}

type Response struct {
	LatestProgress string            `json:"latest_progress,omitempty"`
	ContentVersion int64             `json:"content_version,omitempty"`
	WriteOutcome   string            `json:"write_outcome,omitempty"`
	GitSHA         string            `json:"git_sha,omitempty"`
	RelatedKeys    map[string]string `json:"related_ticket_keys,omitempty"`
	CodexDevice    bool              `json:"codex_device,omitempty"`
	Continuable    *uuid.UUID        `json:"continuable_execution_id,omitempty"`
	ContextChanged bool              `json:"context_changed,omitempty"`
	Assigned       bool              `json:"assigned_to_caller,omitempty"`
	Evidence       json.RawMessage   `json:"evidence,omitempty"`
	Provenance     string            `json:"provenance,omitempty"`
	LocalPath      string            `json:"local_path,omitempty"`
	Provider       string            `json:"provider,omitempty"`
	Busy           bool              `json:"busy,omitempty"`
	Session        uuid.UUID         `json:"session_id"`
	Device         uuid.UUID         `json:"device_id"`
	TicketKey      string            `json:"ticket_key,omitempty"`
	Ticket         *uuid.UUID        `json:"ticket_id,omitempty"`
	State          string            `json:"state,omitempty"`
	Version        int64             `json:"row_version,omitempty"`
	Snapshot       *uuid.UUID        `json:"snapshot_id,omitempty"`
	Context        json.RawMessage   `json:"context,omitempty"`
	Execution      *uuid.UUID        `json:"execution_id,omitempty"`
}
