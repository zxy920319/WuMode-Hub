package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Also consumed by the independent client. Device/session fields are
// supplied by the test transport, never stored with portable samples.
func TestPackageWire(t *testing.T) {
	raw, err := os.ReadFile("../../internal/core/contextpack/testdata/cli-ticket.json")
	if err != nil {
		t.Fatal(err)
	}
	var response remote.Response
	if err = json.Unmarshal(raw, &response); err != nil || response.Snapshot == nil || response.Ticket == nil ||
		response.State != "todo" || response.Version != 7 || response.TicketKey != "OLD-17" || response.Execution != nil || response.LatestProgress != "" {
		t.Fatal("remote shape", err)
	}
	var view struct {
		Ticket struct {
			ID         string
			Definition struct{ Acceptance []struct{ ID string } }
		}
		Instruction struct{ Body, SHA256 string }
		Specs       []json.RawMessage
	}
	if err = json.Unmarshal(response.Context, &view); err != nil || view.Ticket.ID != response.Ticket.String() ||
		len(view.Ticket.Definition.Acceptance) != 2 || view.Specs == nil || len(view.Specs) != 0 ||
		fmt.Sprintf("%x", sha256.Sum256([]byte(view.Instruction.Body))) != view.Instruction.SHA256 {
		t.Fatal("ticket projection", err)
	}
}
