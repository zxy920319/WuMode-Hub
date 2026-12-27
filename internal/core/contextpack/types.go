// Package contextpack compiles already authorized projections without I/O.
package contextpack

const Schema = "witchup.context-package/1"
const EnvelopeLimit = 2 << 20

type SourceRef struct {
	Source   string `json:"source"`
	ObjectID string `json:"object_id"`
	Version  string `json:"version"`
	Locator  string `json:"locator"`
}
type Block struct {
	ID        string      `json:"id"`
	Kind      string      `json:"kind"`
	Authority string      `json:"authority"`
	Required  bool        `json:"required"`
	Text      string      `json:"text"`
	Refs      []SourceRef `json:"refs"`
	State     string      `json:"state,omitempty"`
	Group     string      `json:"group,omitempty"`
	Rank      int         `json:"rank,omitempty"`
}
type Basis struct {
	ProjectID           string           `json:"project_id"`
	TicketID            string           `json:"ticket_id"`
	SnapshotID          string           `json:"snapshot_id,omitempty"`
	RowVersion          int64            `json:"row_version,omitempty"`
	State               string           `json:"state,omitempty"`
	PublicationVersions map[string]int64 `json:"publication_versions,omitempty"`
	FactsRevision       string           `json:"facts_revision,omitempty"`
	IdeaVersions        map[string]int64 `json:"idea_versions,omitempty"`
	MemorySnapshot      string           `json:"memory_snapshot,omitempty"`
	MemoryCommit        string           `json:"memory_commit,omitempty"`
	CompilerVersion     string           `json:"compiler_version"`
	PolicyVersion       string           `json:"policy_version"`
}
type Gap struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
}
type Input struct {
	TicketKey                             string
	Basis                                 Basis
	Blocks                                []Block
	Missing, Conflicts                    []Gap
	Failure                               string // A reader may fail closed before any candidate is inspected.
	PendingReceipt, UnknownWrite, Stopped bool
}
type Options struct {
	Mode, Purpose, Format string
	Budget                int
}
type Metering struct {
	Units  int `json:"units"`
	Budget int `json:"budget_units"`
}
type Result struct {
	Schema       string           `json:"schema"`
	Mode         string           `json:"mode"`
	Purpose      string           `json:"purpose"`
	Status       string           `json:"status"`
	Basis        Basis            `json:"basis"`
	Payload      any              `json:"payload"`
	Citations    map[string][]int `json:"citations"`
	Sources      []SourceRef      `json:"sources"`
	Missing      []Gap            `json:"missing"`
	Conflicts    []Gap            `json:"conflicts"`
	Omitted      []string         `json:"omitted"`
	Metering     Metering         `json:"metering"`
	Restrictions []string         `json:"restrictions"`
	Advice       string           `json:"advice,omitempty"`
	ContentID    string           `json:"content_id,omitempty"`
}
