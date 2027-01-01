package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Enroll one disposable workspace registration for both processes. Only the
// native Receiver knows its transport secret. All ticket reads go through Client.
func connectJourneyClient(t *testing.T, server *httptest.Server, store db.Owners, owner, project uuid.UUID, secret string) (uuid.UUID, func(uuid.UUID)) {
	t.Helper()
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exe := os.Getenv("WUMODE_TEST_BUSINESS_EXE")
	if !filepath.IsAbs(exe) {
		t.Fatal("absolute Windows Client path required")
	}
	dir := t.TempDir()
	cert := filepath.Join(dir, "hub.pem")
	must(os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600))
	native := uuid.New()
	grants := db.Grants{Owners: store, Keys: testKeys{}}
	var raw [32]byte
	_, err := rand.Read(raw[:])
	must(err)
	hash := sha256.Sum256(raw[:])
	must(grants.ApproveDevice(ctx, owner, db.Consent{Business: true, Label: "Journey", Challenge: hex.EncodeToString(hash[:])}))
	bundle, err := grants.Connect(ctx, hex.EncodeToString(raw[:]), native, dir, "main")
	must(err)
	run := func(session uuid.UUID, input []byte, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(ctx, exe, append([]string{"--project", project.String()}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "APPDATA="+dir, "LOCALAPPDATA="+dir, "USERPROFILE="+dir, "HOME="+dir, "XDG_CONFIG_HOME="+dir, "WUMODE_SESSION_ID="+session.String(), "CODEX_THREAD_ID="+session.String())
		cmd.Stdin = bytes.NewReader(input)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("Client %s: %v", args[0], err)
		}
		return out
	}
	run(native, nil, "config", server.URL, project.String(), cert)
	run(native, []byte(bundle.Hub[project]), "login")
	command := func(session uuid.UUID, op string, in any) remote.Response {
		t.Helper()
		b, err := json.Marshal(in)
		must(err)
		var r remote.Response
		must(json.Unmarshal(run(session, b, op), &r))
		if r.Device != bundle.Device || r.Session == uuid.Nil {
			t.Fatal("wrong Client identity")
		}
		return r
	}
	digest := sha256.Sum256([]byte(secret))
	task, err := json.Marshal(map[string]any{"operation": "deck.receiver", "input": map[string]any{"registration": bundle.Device, "workspace": store.Workspace, "fingerprint": hex.EncodeToString(digest[:])}})
	must(err)
	req := remote.Request{Kind: "business", Key: uuid.New(), Task: task}
	bind := command(native, "manage", req)
	var ack struct{ Device, Root, Workspace uuid.UUID }
	must(json.Unmarshal(bind.Context, &ack))
	if ack.Device != bundle.Device || ack.Root != project || ack.Workspace != store.Workspace {
		t.Fatal("receiver registration mismatch")
	}
	return bundle.Device, func(ticket uuid.UUID) {
		t.Helper()
		next := uuid.New()
		r := command(next, "context", remote.Request{Ticket: ticket})
		var view struct {
			Ticket struct {
				ID   uuid.UUID
				Tags []string
			}
		}
		must(json.Unmarshal(r.Context, &view))
		if r.Session == bind.Session || view.Ticket.ID != ticket || !slices.Contains(view.Ticket.Tags, "Reviewed") {
			t.Fatal("second Client session did not observe the reviewed ticket")
		}
		// Model the next day only inside this schema. The approval is still valid
		// even when a short-lived receiver lease is no longer live.
		_, err := store.Pool.Exec(ctx, "UPDATE business_access SET authorized_at=now()-interval '25 hours' WHERE workspace_id=$1 AND device=$2", store.Workspace, bundle.Device)
		must(err)
		_, err = store.Pool.Exec(ctx, "UPDATE assistant_devices SET expires_at=now()-interval '1 minute' WHERE workspace_id=$1 AND device_id=$2", store.Workspace, bundle.Device)
		must(err)
		req.Key = uuid.New()
		renewed := command(next, "manage", req)
		if renewed.Session != r.Session {
			t.Fatal("lease did not renew on the original grant")
		}
		title := "Export active tasks after verification"
		body, err := json.Marshal(map[string]any{"Title": title, "Tags": view.Ticket.Tags, "Description": "Export all open tasks to a UTF-8 CSV"})
		must(err)
		saved := command(next, "manage", remote.Request{Kind: "task", Key: uuid.New(), Object: ticket, Version: r.Version, Task: body})
		got := command(native, "context", remote.Request{Ticket: ticket})
		if saved.Version != r.Version+1 || got.Version != saved.Version || !bytes.Contains(got.Context, []byte(title)) {
			t.Fatal("original session lost the revised ticket")
		}
		var count int
		must(store.Pool.QueryRow(ctx, "SELECT count(*) FROM device_consents WHERE workspace_id=$1", store.Workspace).Scan(&count))
		if count != 1 {
			t.Fatal("unexpected repeat consent")
		}
		t.Log("one workspace registration, native Receiver effect and Client write/read verified across sessions")
	}
}
