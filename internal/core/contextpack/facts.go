package contextpack

// Facts is the wire allowlist. It deliberately contains no owner DTO, workspace paths,
// actor identifiers, conversations, external sessions, credentials or raw event payloads.
const FactsSchema = "wumode.context-facts/1"
const FactsLimit = 64 << 10

type Facts struct {
	Schema       string            `json:"schema"`
	TicketID     string            `json:"ticket_id"`
	SnapshotID   string            `json:"snapshot_id"`
	RowVersion   int64             `json:"row_version"`
	Revision     string            `json:"facts_revision"`
	AsOf         string            `json:"as_of"`
	State        string            `json:"state"`
	Execution    string            `json:"execution"`
	Base         string            `json:"base_commit"`
	Progress     *Fact             `json:"progress,omitempty"`
	Block        *Fact             `json:"block,omitempty"`
	Stop         string            `json:"stop"`
	Next         string            `json:"next"`
	Acceptance   map[string]string `json:"acceptance"`
	Availability map[string]string `json:"availability"`
	Records      []Fact            `json:"records"`
}
type Fact struct {
	RelatedTicket string `json:"related_ticket,omitempty"`
	Snapshot      string `json:"snapshot_id,omitempty"`
	Criterion     string `json:"criterion,omitempty"`
	PR            int64  `json:"pr,omitempty"`
	ID            string `json:"id"`
	Kind          string `json:"kind"`
	Source        string `json:"source"`
	Outcome       string `json:"outcome"`
	Summary       string `json:"summary,omitempty"`
	At            string `json:"at,omitempty"`
	Historical    bool   `json:"historical,omitempty"`
	Omitted       bool   `json:"omitted,omitempty"`
	Version       string `json:"version,omitempty"`
	Supersedes    string `json:"supersedes,omitempty"`
}
