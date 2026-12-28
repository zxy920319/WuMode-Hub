package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// CC-00 locks the existing read surface before adding a local compiler.
// A01 here guards SQL scope, not a substitute for the client journey.
func TestPackageReadBaseline(t *testing.T) {
	t.Run("A01", func(t *testing.T) {
		for _, query := range []string{resolveTicketSQL, ticketKeySQL} {
			for _, predicate := range []string{"workspace_id=$1", "project_id=$2", "=$3"} {
				if !strings.Contains(query, predicate) {
					t.Fatalf("missing scope %s", predicate)
				}
			}
		}
	})
	t.Run("A17", func(t *testing.T) {
		for _, action := range []string{"context", "status", "evidence"} {
			if remoteScopes[action] != authority.Read {
				t.Fatalf("%s changed scope", action)
			}
		}
		if _, ok := remoteScopes["compile-context"]; ok {
			t.Fatal("local compilation must not become a remote action")
		}
	})
	t.Run("A20", func(t *testing.T) {
		const legacy = `{"ticket_key":"OLD-17","ticket_id":"00000000-0000-4000-8000-000000000017","state":"todo","row_version":2,"context":{"specs":[]}}`
		var r remote.Response
		if err := json.Unmarshal([]byte(legacy), &r); err != nil || r.LatestProgress != "" || r.Execution != nil || r.Ticket == nil {
			t.Fatal("legacy reply", err)
		}
		r.LatestProgress = "unverified"
		wire, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		var old struct {
			Key     string `json:"ticket_key"`
			Version int    `json:"row_version"`
			Context json.RawMessage
		}
		if err = json.Unmarshal(wire, &old); err != nil || old.Key != "OLD-17" || old.Version != 2 || string(old.Context) != `{"specs":[]}` {
			t.Fatal("old reader", err)
		}
	})
}
