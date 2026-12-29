package main

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Compare separate processes against one ephemeral HTTPS Hub. Desktop here
// checks local encrypted binding selection only. The native host and its
// local RPC evidence are owned by the Desktop integration suite.
func testClientCompatibility(t *testing.T, run func(uuid.UUID, bool, string, ...string) []byte, chat, other, project, ticket uuid.UUID, origin, cert string, switchVersion func(bool)) {
	t.Helper()
	read := func(session uuid.UUID) remote.Response {
		t.Helper()
		raw := run(session, true, `{"ticket_id":"`+ticket.String()+`"}`, "--project", project.String(), "context")
		var r remote.Response
		if json.Unmarshal(raw, &r) != nil || r.Session == uuid.Nil || r.Device == uuid.Nil || r.Ticket == nil || *r.Ticket != ticket || r.Snapshot == nil {
			t.Fatal("missing ticket identity")
		}
		return r
	}
	// Hub reads must not depend on a matching Desktop execution.
	original := read(chat)
	if read(other).Session == original.Session {
		t.Fatal("another agent inherited the session")
	}
	run(chat, false, "{}", "--project", uuid.NewString(), "status")
	execution := uuid.NewString()
	init := run(chat, true, "", "desktop", "init", project.String(), execution, origin, cert)
	check := func() {
		t.Helper()
		if got := run(other, true, "", "desktop", "check-binding", project.String(), execution, origin); !bytes.Equal(got, init) || bytes.Contains(got, []byte("wd1_")) {
			t.Fatal("desktop fingerprint changed")
		}
		run(chat, false, "", "desktop", "check-binding", project.String(), uuid.NewString(), origin)
		run(chat, false, "", "desktop", "check-binding", uuid.NewString(), execution, origin)
		run(chat, false, "", "desktop", "check-binding", project.String(), execution, "https://wrong.invalid")
	}
	for _, old := range []bool{false, true, false} {
		switchVersion(old)
		check()
		next := read(chat)
		if next.Session != original.Session || next.Device != original.Device || next.Version != original.Version || *next.Snapshot != *original.Snapshot {
			t.Fatal("upgrade or rollback changed ticket binding")
		}
	}
	t.Log("Generic shell: old login, new Hub-only query, coexisting local Desktop binding, rollback and upgrade without re-pairing")
}
