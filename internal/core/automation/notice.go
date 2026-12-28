package automation

import (
	"encoding/json"
	"github.com/google/uuid"
)

// The model classifies the persisted results. Text, links and identifiers
// never come from the model. The same compact facts drive both surfaces.
type Counts struct {
	Created     int `json:"created"`
	Skipped     int `json:"skipped"`
	Unconfirmed int `json:"unconfirmed"`
}
type Fact struct {
	Status string `json:"status"`
	Link   string `json:"link,omitempty"`
}
type Notice struct {
	Key     uuid.UUID `json:"key"`
	Channel string    `json:"channel"`
	State   string    `json:"state"`
	Summary Counts    `json:"summary"`
	Items   []Fact    `json:"items"`
	Receipt string    `json:"receipt,omitempty"`
}

func (r Recipe) Notifies() bool { return r.Planning() && len(r.Steps) == 8 }
func (b Batch) Facts(project uuid.UUID) (Counts, []Fact) {
	var totals Counts
	var facts []Fact
	for _, item := range b.Items {
		f := Fact{Status: item.Status}
		switch {
		case item.Status == "created" && item.Receipt != nil:
			totals.Created++
		case item.Status == "skipped":
			totals.Skipped++
		default:
			f.Status = "unconfirmed"
			totals.Unconfirmed++
		}
		if f.Status != "unconfirmed" {
			f.Link = "/app/#board?project=" + project.String() + "&ticket=" + item.Ticket.String()
		}
		facts = append(facts, f)
	}
	return totals, facts
}

var SummarySchema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["created","skipped","unconfirmed"],"properties":{"created":{"type":"integer","minimum":0},"skipped":{"type":"integer","minimum":0},"unconfirmed":{"type":"integer","minimum":0}}}`)

func (b Batch) SummaryInput() json.RawMessage {
	statuses := []string{}
	_, facts := b.Facts(uuid.Nil)
	for _, f := range facts {
		statuses = append(statuses, f.Status)
	}
	data, _ := json.Marshal(map[string]any{"outcomes": statuses})
	return data
}
func (b Batch) Summarize(data []byte, project uuid.UUID, channel string) (*Notice, error) {
	var counts Counts
	var fields map[string]*int
	totals, facts := b.Facts(project)
	if len(data) > MaxOutput || Strict(data, &counts) != nil || counts != totals || json.Unmarshal(data, &fields) != nil || fields["created"] == nil || fields["skipped"] == nil || fields["unconfirmed"] == nil {
		return nil, Fault("invalid_output.summary")
	}
	return &Notice{Key: uuid.New(), Channel: channel, State: "queued", Summary: totals, Items: facts}, nil
}
