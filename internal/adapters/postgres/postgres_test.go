package postgres

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/zxy920319/WuMode-Hub/migrations"
)

func isolatedPool(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("WUMODE_TEST_POSTGRES")
	if url == "" {
		t.Skip("set WUMODE_TEST_POSTGRES to a disposable PostgreSQL database")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	t.Cleanup(cancel)
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal("invalid PostgreSQL test configuration")
	}
	cfg.MaxConns = 8
	schema := "wu_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	check(t, err)
	t.Cleanup(db.Close)
	_, err = db.Exec(ctx, "CREATE SCHEMA "+schema)
	check(t, err)
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_, err := db.Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE")
		check(t, err)
	})
	return ctx, db
}

func TestTransfers(t *testing.T) {
	ctx, db := isolatedPool(t)
	sqlDB := stdlib.OpenDBFromPool(db)
	defer sqlDB.Close()
	provider, err := migrations.Provider(sqlDB)
	check(t, err)
	_, err = provider.Up(ctx)
	check(t, err)
	q := New(db)
	w, owner := uuid.New(), uuid.New()
	check(t, q.CreateWorkspace(ctx, w))
	_, err = q.CreateActor(ctx, CreateActorParams{WorkspaceID: w, ID: owner, Role: "owner"})
	check(t, err)
	testTransfers(t, ctx, db, w, owner)
}

func TestPostgres(t *testing.T) {
	ctx, db := isolatedPool(t)
	sqlDB := stdlib.OpenDBFromPool(db)
	defer sqlDB.Close()
	provider, err := migrations.Provider(sqlDB)
	check(t, err)
	_, err = provider.UpTo(ctx, 9)
	check(t, err)
	verifyLegacy := seedLegacySession(t, ctx, db)
	_, err = provider.Up(ctx)
	check(t, err)
	verifyLegacy()
	defer func() {
		_, err := db.Exec(ctx, "TRUNCATE ticket_numbers")
		check(t, err)
		_, err = provider.DownTo(ctx, 0)
		check(t, err)
		var count int
		check(t, sqlDB.QueryRowContext(ctx, "SELECT count(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name='actors'").Scan(&count))
		if count != 0 {
			t.Fatal("down migration left actors")
		}
		_, err = provider.Up(ctx)
		check(t, err)
	}()
	q := New(db)
	w, other, owner, agent, pid := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	check(t, q.CreateWorkspace(ctx, w))
	check(t, q.CreateWorkspace(ctx, other))
	_, err = q.CreateActor(ctx, CreateActorParams{WorkspaceID: w, ID: owner, Role: "owner"})
	check(t, err)
	_, err = q.CreateActor(ctx, CreateActorParams{WorkspaceID: w, ID: uuid.New(), Role: "owner"})
	expectState(t, err, "23505")
	_, err = q.CreateActor(ctx, CreateActorParams{WorkspaceID: other, ID: agent, Role: "agent"})
	check(t, err)
	_, err = q.SetDisabled(ctx, SetDisabledParams{WorkspaceID: w, ID: owner, RowVersion: 1, Disabled: true})
	expectState(t, err, "23514")
	unchanged, err := q.GetActor(ctx, GetActorParams{WorkspaceID: w, ID: owner})
	check(t, err)
	if unchanged.Disabled || unchanged.RowVersion != 1 {
		t.Fatal("owner changed despite rejected disable", unchanged)
	}
	project := CreateProjectParams{WorkspaceID: w, ID: pid, ProjectKey: "TEST", Name: "Original", DefaultTicketType: "general"}
	_, err = q.CreateProject(ctx, project)
	check(t, err)
	testOwnerMoves(t, ctx, db, w, pid, owner)
	testGroupMoves(t, ctx, db, w, pid, owner)
	project.ID = uuid.New()
	_, err = q.CreateProject(ctx, project)
	expectState(t, err, "23505")
	_, err = q.GetProject(ctx, GetProjectParams{WorkspaceID: other, ID: pid})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("foreign project visible", err)
	}
	grant := GrantScopeParams{WorkspaceID: w, ActorID: agent, ProjectID: pid, Scope: "read"}
	expectState(t, q.GrantScope(ctx, grant), "23503")
	grant.ActorID = owner
	check(t, q.GrantScope(ctx, grant))
	expectState(t, q.GrantScope(ctx, grant), "23505")
	grant.Scope = "owner_only"
	expectState(t, q.GrantScope(ctx, grant), "23514")
	disabled, err := q.SetDisabled(ctx, SetDisabledParams{WorkspaceID: other, ID: agent, RowVersion: 1, Disabled: true})
	check(t, err)
	if !disabled.Disabled || disabled.RowVersion != 2 {
		t.Fatal(disabled)
	}
	_, err = q.SetDisabled(ctx, SetDisabledParams{WorkspaceID: other, ID: agent, RowVersion: 1})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("stale identity change", err)
	}
	var group sync.WaitGroup
	results := make(chan error, 8)
	for i := range cap(results) {
		group.Go(func() {
			_, err := q.RenameProject(ctx, RenameProjectParams{WorkspaceID: w, ID: pid, RowVersion: 1, Name: fmt.Sprintf("writer-%d", i)})
			results <- err
		})
	}
	group.Wait()
	close(results)
	winners := 0
	for err := range results {
		if err == nil {
			winners++
		} else if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal(err)
		}
	}
	saved, err := q.GetProject(ctx, GetProjectParams{WorkspaceID: w, ID: pid})
	check(t, err)
	if winners != 1 || saved.RowVersion != 2 {
		t.Fatal("lost update", winners, saved)
	}
	doc := CreateDocumentParams{WorkspaceID: w, ProjectID: pid, ID: uuid.New(), Kind: "instruction", Body: "one\r\ntwo\r"}
	_, err = q.CreateDocument(ctx, doc)
	check(t, err)
	duplicate := doc
	duplicate.ID = uuid.New()
	_, err = q.CreateDocument(ctx, duplicate)
	expectState(t, err, "23505")
	pub := PublishParams{WorkspaceID: w, ProjectID: pid, ID: doc.ID, ActorID: agent, RowVersion: 1, ChangeNote: "initial"}
	_, err = q.Publish(ctx, pub)
	expectState(t, err, "23503")
	pub.ActorID = owner
	first, err := q.Publish(ctx, pub)
	check(t, err)
	if first.Revision != 1 || first.Body != "one\ntwo\n" || first.BodySha256 != fmt.Sprintf("%x", sha256.Sum256([]byte(first.Body))) {
		t.Fatalf("revision %+v", first)
	}
	_, err = q.Publish(ctx, pub)
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("stale publication", err)
	}
	_, err = q.SaveDraft(ctx, SaveDraftParams{WorkspaceID: w, ProjectID: pid, ID: doc.ID, RowVersion: 2, Body: "next"})
	check(t, err)
	current := CurrentRevisionParams{WorkspaceID: w, ProjectID: pid, ID: doc.ID}
	got, err := q.CurrentRevision(ctx, current)
	check(t, err)
	published, err := q.PublishedInstructions(ctx, w, pid)
	check(t, err)
	if len(published) != 1 || published[0].Text != first.Body || published[0].Version != "1" || published[0].ProjectID != pid.String() {
		t.Fatal("unpublished instructions")
	}
	if _, err := q.PublishedInstructions(ctx, other, pid); err == nil {
		t.Fatal("foreign workspace")
	}
	if got.Body != first.Body {
		t.Fatal("draft leaked")
	}
	pub.RowVersion = 3
	_, err = q.Publish(ctx, pub)
	check(t, err)
	got, err = q.CurrentRevision(ctx, current)
	check(t, err)
	if got.Revision != 2 || got.Body != "next" {
		t.Fatal(got)
	}
	old, err := q.GetRevision(ctx, GetRevisionParams{WorkspaceID: w, ProjectID: pid, DocumentID: doc.ID, Revision: 1})
	check(t, err)
	if old.Body != first.Body {
		t.Fatal("lost history")
	}
	spec := doc
	spec.ID = uuid.New()
	spec.Kind = "spec"
	_, err = q.CreateDocument(ctx, spec)
	expectState(t, err, "23514")
	spec.Title = "Plan"
	_, err = q.CreateDocument(ctx, spec)
	check(t, err)
	ticket := uuid.New()
	raw := fmt.Sprintf(`{"ticket":{"id":"%s","title":"a\u0000b"}}`, ticket)
	snap := StoreSnapshotParams{WorkspaceID: w, ProjectID: pid, TicketID: ticket, ID: uuid.New(), CanonicalJson: raw, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(raw))), CreatedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true}}
	check(t, q.StoreSnapshot(ctx, snap))
	originalID := snap.ID
	snap.ID = uuid.New()
	check(t, q.StoreSnapshot(ctx, snap))
	snapshot, err := q.FindSnapshot(ctx, FindSnapshotParams{WorkspaceID: w, ProjectID: pid, TicketID: ticket, Digest: snap.Digest})
	check(t, err)
	if snapshot.ID != originalID || snapshot.CanonicalJson != raw {
		t.Fatal(snapshot)
	}
	testWork(t, ctx, db, w, pid, owner, ticket, originalID)
	testOutbox(t, ctx, db, w, pid, owner)
	t.Run("reminders", func(t *testing.T) { testReminders(t, ctx, db, w, pid, owner) })
	t.Run("occurrences", func(t *testing.T) { testOccurrences(t, ctx, db, w, owner) })
	t.Run("repository", func(t *testing.T) {
		testBindings(t, ctx, db, w, pid)
		t.Run("changes", func(t *testing.T) { testChanges(t, ctx, db, w, pid, owner, ticket) })
		t.Run("ledger", func(t *testing.T) { testLedger(t, ctx, db, w, pid, ticket, originalID, snap.Digest) })
	})
	t.Run("devices", func(t *testing.T) { testDevices(t, ctx, db, w, pid, owner) })
	t.Run("calendar", func(t *testing.T) { testCalendar(t, ctx, New(db), w, pid, owner, other) })
	snap.TicketID = uuid.New()
	expectState(t, q.StoreSnapshot(ctx, snap), "23514")
	snap.TicketID = ticket
	snap.Digest = "wrong"
	expectState(t, q.StoreSnapshot(ctx, snap), "23514")
	for _, stmt := range []string{"DELETE FROM context_snapshots", "UPDATE document_revisions SET title='changed'", "DELETE FROM document_revisions", "UPDATE documents SET published=99"} {
		_, err = db.Exec(ctx, stmt)
		if strings.HasPrefix(stmt, "UPDATE documents") {
			expectState(t, err, "23503")
		} else {
			expectState(t, err, "23514")
		}
	}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func expectState(t *testing.T, err error, state string) {
	t.Helper()
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != state {
		t.Fatalf("want SQLSTATE %s, got %v", state, err)
	}
}

func testOwnerMoves(t *testing.T, ctx context.Context, pool *pgxpool.Pool, w, p, owner uuid.UUID) {
	t.Helper()
	tx, err := pool.Begin(ctx)
	check(t, err)
	defer tx.Rollback(ctx)
	q := New(tx)
	id, b := uuid.New(), uuid.New()
	for _, ticket := range []uuid.UUID{id, b} {
		check(t, q.CaptureBoardTask(ctx, w, owner, BoardEdit{Project: p, ID: ticket, Title: "Move"}))
	}
	var confirmed []string
	move := func(version int64, from, to, note string, ids ...uuid.UUID) error {
		e := BoardEdit{Project: p, ID: id, Request: uuid.New(), Version: version, Placement: &Placement{Lane: to, SourceLane: from, Expected: ids, Note: note, ConfirmedWarnings: confirmed}}
		if len(ids) > 0 {
			e.Placement.Anchor = ids[0]
		}
		_, _, err := q.ArrangeOwnerCard(ctx, w, owner, e)
		return err
	}
	check(t, move(1, "todo", "in_progress", ""))
	t.Run("owner holds work until returned to todo", func(t *testing.T) {
		sp, err := tx.Begin(ctx)
		check(t, err)
		defer sp.Rollback(ctx)
		sq := New(sp)
		actor := uuid.New()
		_, err = sq.CreateActor(ctx, CreateActorParams{WorkspaceID: w, ID: actor, Role: "agent"})
		check(t, err)
		session := deviceFixture(t, ctx, sq, w, p, actor, uuid.New(), uuid.New(), "opaque")
		_, err = sq.RegisterSession(ctx, session)
		check(t, err)
		claim := ClaimTicketParams{WorkspaceID: w, ProjectID: p, TicketID: id, SessionID: session.ID}
		for _, version := range []int64{1, 2} {
			claim.ExpectedVersion = version
			if _, err = sq.ClaimTicket(ctx, claim); !errors.Is(err, pgx.ErrNoRows) {
				t.Fatalf("claim during manual work at %d: %v", version, err)
			}
		}
		check(t, move(2, "in_progress", "todo", "", b))
		claim.ExpectedVersion = 3
		_, err = sq.ClaimTicket(ctx, claim)
		check(t, err)
		if !errors.Is(move(3, "todo", "in_progress", ""), pgx.ErrNoRows) {
			t.Fatal("stale owner move after claim")
		}
		warning, ok := move(4, "todo", "in_progress", "").(*MoveWarning)
		if !ok || !strings.Contains(strings.Join(warning.Warnings, ","), ":assigned") {
			t.Fatal("missing assignment warning")
		}
		confirmed = warning.Warnings
		check(t, move(4, "todo", "in_progress", ""))
		confirmed = nil
	})
	if !errors.Is(move(1, "todo", "done", ""), pgx.ErrNoRows) {
		t.Fatal("stale move allowed")
	}
	check(t, move(2, "in_progress", "done", "Reviewed output"))
	warning, ok := move(3, "done", "todo", "", b).(*MoveWarning)
	if !ok {
		t.Fatal("missing reopen warning")
	}
	confirmed = warning.Warnings
	check(t, move(3, "done", "todo", "", b))
	confirmed = nil
	var state string
	var version, rank, count int
	check(t, tx.QueryRow(ctx, `SELECT state,row_version,position,(SELECT count(*) FROM owner_board_moves WHERE ticket_id=$1) FROM ticket_work t JOIN board_positions bp ON bp.ticket_id=t.id WHERE t.id=$1`, id).Scan(&state, &version, &rank, &count))
	if state != "todo" || version != 4 || rank != 1 || count != 3 {
		t.Fatal(state, version, rank, count)
	}
	_, err = tx.Exec(ctx, "UPDATE owner_captures SET task_type='code' WHERE id=$1", id)
	check(t, err)
	warning, ok = move(4, "todo", "done", "").(*MoveWarning)
	if !ok || !strings.Contains(strings.Join(warning.Warnings, ","), ":gate") {
		t.Fatal("missing gate warning")
	}
	confirmed = warning.Warnings
	check(t, move(4, "todo", "done", ""))
}

func testGroupMoves(t *testing.T, ctx context.Context, pool *pgxpool.Pool, w, p, owner uuid.UUID) {
	t.Helper()
	for _, closed := range []bool{true, false} {
		tx, err := pool.Begin(ctx)
		check(t, err)
		q := New(tx)
		root, child := uuid.New(), uuid.New()
		for _, id := range []uuid.UUID{root, child} {
			check(t, q.CaptureBoardTask(ctx, w, owner, BoardEdit{Project: p, ID: id, Title: "Group"}))
		}
		_, err = tx.Exec(ctx, "INSERT INTO board_parent_edges VALUES($1,$2,$3,$4)", w, p, child, root)
		check(t, err)
		// Imported grouping cards can be code/work_completed even without a PR gate.
		_, err = tx.Exec(ctx, "INSERT INTO legacy_imports VALUES ($1,now(),repeat('0',64),'{}')", w)
		check(t, err)
		_, err = tx.Exec(ctx, `INSERT INTO workspace_evidence SELECT $1,'tickets',0,$2,raw::json,encode(sha256(convert_to(raw,'UTF8')),'hex') FROM (VALUES ('{"type":"code","completion_gate":"work_completed"}')) AS v(raw)`, w, root.String())
		check(t, err)
		placement := &Placement{Lane: "done", SourceLane: "todo"}
		e := BoardEdit{Project: p, ID: root, Request: uuid.New(), Version: 1, Placement: placement}
		if closed {
			_, err = tx.Exec(ctx, "UPDATE ticket_work SET state='done',row_version=2 WHERE id=$1", child)
			check(t, err)
			placement.Expected = []uuid.UUID{child}
		}
		placement.Descendants = map[uuid.UUID]int64{child: 99}
		if _, _, err = q.ArrangeOwnerCard(ctx, w, owner, e); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal("stale subtree", err)
		}
		placement.Descendants[child] = 1
		if closed {
			placement.Descendants[child] = 2
		} else {
			_, err = tx.Exec(ctx, "UPDATE owner_captures SET task_type='code' WHERE id=$1", child)
			check(t, err)
			_, _, err = q.ArrangeOwnerCard(ctx, w, owner, e)
			warning, ok := err.(*MoveWarning)
			if !ok || len(warning.Warnings) != 2 {
				t.Fatal("expected subtree and gate together", err)
			}
			placement.ConfirmedWarnings = warning.Warnings
		}
		_, _, err = q.ArrangeOwnerCard(ctx, w, owner, e)
		check(t, err)
		var done, audited int
		check(t, tx.QueryRow(ctx, `SELECT count(*) FROM ticket_work WHERE id IN ($1,$2) AND state='done' AND row_version=2`, root, child).Scan(&done))
		check(t, tx.QueryRow(ctx, `SELECT count(*) FROM owner_board_moves WHERE ticket_id=$1 AND actor_id=$2 AND note LIKE $3`, child, owner, "%"+root.String()+"%").Scan(&audited))
		if done != 2 || (closed && audited != 0) || (!closed && audited != 1) {
			t.Fatal(closed, done, audited)
		}
		check(t, tx.Rollback(ctx))
	}
}
