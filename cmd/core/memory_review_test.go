package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"testing"
)

func reviewFixture(t *testing.T, s *ownerServer, p, id uuid.UUID, version int64, ticket uuid.UUID) string {
	t.Helper()
	ctx := t.Context()
	w := s.store.Workspace
	var owner uuid.UUID
	if err := s.store.Pool.QueryRow(ctx, "SELECT id FROM actors WHERE workspace_id=$1 AND role='owner' LIMIT 1", w).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	var key string
	if ticket != uuid.Nil {
		if version == 0 {
			if _, err := s.store.Pool.Exec(ctx, "INSERT INTO ticket_work(workspace_id,project_id,id,state) VALUES($1,$2,$3,'done')", w, p, ticket); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.store.Pool.QueryRow(ctx, "SELECT ticket_key FROM ticket_numbers WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3", w, p, ticket).Scan(&key); err != nil {
			t.Fatal(err)
		}
	}
	if err := pgx.BeginFunc(ctx, s.store.Pool, func(tx pgx.Tx) error {
		return db.AppendRetro(ctx, tx, w, p, owner, db.RetroRevision{ID: id, Ticket: ticket, Version: version, Title: "private-source-title", Body: "private-idea-attachment-raw", Kind: "comparison"})
	}); err != nil {
		t.Fatal(err)
	}
	return key
}

func testReviewExcerpts(t *testing.T, s *ownerServer, p, peer uuid.UUID) {
	owner := workCaller{owner: true, actor: s.store.Workspace, project: p}
	reader := workCaller{actor: uuid.New(), project: p, readOnly: true}
	call := func(who workCaller, c memoryCommand, want error) []byte {
		t.Helper()
		raw, e := s.runMemory(t.Context(), c, who)
		if !errors.Is(e, want) {
			t.Fatalf("%s got %v want %v", c.Action, e, want)
		}
		if bytes.Contains(raw, []byte("private-")) {
			t.Fatal("source leaked")
		}
		return raw
	}
	for _, ticket := range []uuid.UUID{uuid.New(), uuid.Nil} {
		id := uuid.New()
		key := reviewFixture(t, s, p, id, 0, ticket)
		c := memoryCommand{Project: p, Confirm: true, Evidence: "run-42"}
		c.ID = id
		c.RequestID = uuid.New()
		c.Action = "publish_review"
		c.Revision = 1
		c.Title = "Recovery"
		c.Context = "on timeout"
		c.Body = "check receipt before repeating"
		read := memoryCommand{Project: p}
		read.Action = "lessons"
		read.Query = id.String()
		empty := func() {
			t.Helper()
			if !bytes.Contains(call(reader, read, nil), []byte(`"Items":[]`)) {
				t.Fatal("unexpected review")
			}
		}
		empty()
		call(reader, c, deniedMemory)
		c.Confirm = false
		call(owner, c, deniedMemory)
		c.Confirm = true
		var receipt struct {
			ID     uuid.UUID
			Commit string
		}
		ctx := t.Context()
		var pending string
		if key != "" {
			if _, err := s.store.Pool.Exec(ctx, "ALTER TABLE memory_snapshots ADD CONSTRAINT fail_review_index CHECK(false) NOT VALID"); err != nil {
				t.Fatal(err)
			}
			raw := call(owner, c, nil)
			if err := json.Unmarshal(raw, &receipt); err != nil || !bytes.Contains(raw, []byte("saved_pending_index")) {
				t.Fatal("missing lag receipt", err)
			}
			pending = receipt.Commit
			call(reader, read, errMemoryLag)
			if _, err := s.store.Pool.Exec(ctx, "ALTER TABLE memory_snapshots DROP CONSTRAINT fail_review_index"); err != nil {
				t.Fatal(err)
			}
		}
		first := call(owner, c, nil)
		if err := json.Unmarshal(first, &receipt); err != nil || receipt.Commit == "" {
			t.Fatal("missing commit", err)
		}
		idx := s.store.MemoryIndex(s.memorySource.RepositoryID, s.memorySource.Branch)
		active, err := idx.Active(ctx)
		if err != nil || active.CommitSha != receipt.Commit || key != "" && pending != receipt.Commit {
			t.Fatal("receipt mismatch", err)
		}
		tree, err := s.localMemory.Tree(ctx, receipt.Commit)
		if err != nil {
			t.Fatal(err)
		}
		data, err := tree.Read(ctx, "data/projects/demo/lessons/"+receipt.ID.String()+".md", 128<<10)
		if err != nil || bytes.Contains(data, []byte("private-")) || !bytes.Contains(data, []byte(id.String())) {
			t.Fatal("unsafe or missing excerpt", err)
		}
		t.Log("review", key, "revision 1", receipt.Commit, "snapshot", active.ID)
		if !bytes.Equal(first, call(owner, c, nil)) {
			t.Fatal("request did not replay")
		}
		c.RequestID = uuid.New()
		if !bytes.Contains(call(owner, c, nil), []byte(receipt.Commit)) {
			t.Fatal("duplicate commit")
		}
		if key != "" {
			read.Query = key
		}
		got := call(reader, read, nil)
		if !bytes.Contains(got, []byte(id.String())) || !bytes.Contains(got, []byte("on timeout")) {
			t.Fatal("not searchable")
		}
		read.Query = id.String()
		other := reader
		other.project = peer
		call(other, read, deniedMemory)
		read.Project = peer
		if !bytes.Contains(call(other, read, nil), []byte(`"Items":[]`)) {
			t.Fatal("cross-project leak")
		}
		read.Project = p
		reviewFixture(t, s, p, id, 1, ticket)
		empty()
		c.RequestID = uuid.New()
		call(owner, c, conflictMemory)
		c.Revision = 2
		c.Body = "use the latest receipt"
		c.RequestID = uuid.New()
		if !bytes.Contains(call(owner, c, nil), []byte(receipt.ID.String())) {
			t.Fatal("unstable identifier")
		}
		if bytes.Contains(call(reader, read, nil), []byte("before repeating")) {
			t.Fatal("stale result")
		}
		read.ID = receipt.ID
		read.Query = ""
		read.Action = "history"
		if !bytes.Contains(call(reader, read, nil), []byte("before repeating")) {
			t.Fatal("history missing")
		}
		c.Action = "withdraw_review"
		c.RequestID = uuid.New()
		call(owner, c, nil)
		call(reader, read, pgx.ErrNoRows)
		read.Action = "lessons"
		empty()
		c.Action = "publish_review"
		c.RequestID = uuid.New()
		call(owner, c, conflictMemory)
		reviewFixture(t, s, p, id, 2, ticket)
		c.Revision = 3
		c.Body = "revised after withdrawal"
		c.RequestID = uuid.New()
		call(owner, c, nil)
		read.Action = "history"
		history := call(reader, read, nil)
		if bytes.Contains(history, []byte("latest receipt")) || bytes.Contains(history, []byte("before repeating")) || !bytes.Contains(history, []byte(c.Body)) {
			t.Fatal("withdrawn history restored")
		}
		c.Action = "withdraw_review"
		c.RequestID = uuid.New()
		call(owner, c, nil)
	}
}
