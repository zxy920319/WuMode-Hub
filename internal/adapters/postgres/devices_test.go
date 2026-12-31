package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func deviceFixture(t *testing.T, ctx context.Context, q *Queries, w, p, actor, device, profile uuid.UUID, path string) RegisterSessionParams {
	t.Helper()
	_, err := q.RegisterDevice(ctx, RegisterDeviceParams{WorkspaceID: w, ID: device, Label: "computer", PublicID: uuid.New()})
	check(t, err)
	_, err = q.RegisterAgentInstance(ctx, RegisterAgentInstanceParams{WorkspaceID: w, DeviceID: device, ID: profile, ActorID: actor, Provider: "codex", ProfileLabel: "default"})
	check(t, err)
	b, err := q.BindWorkspace(ctx, BindWorkspaceParams{WorkspaceID: w, ProjectID: p, DeviceID: device, ID: uuid.New(), LocalPath: path, Branch: "codex/test", Worktree: true})
	check(t, err)
	return RegisterSessionParams{WorkspaceID: w, ProjectID: p, ID: uuid.New(), ActorID: actor, DeviceID: device, ProfileID: profile, NativeID: "native", BindingID: b.ID}
}

func testDevices(t *testing.T, ctx context.Context, pool *pgxpool.Pool, w, p, owner uuid.UUID) {
	q := New(pool)
	profile := uuid.New()
	paths := []string{`D:\我的 Projects\..\WuMode\`, "/Users/Test/../Work Tree/"}
	var sessions []RegisterSessionParams
	var keys []ResolveNativeSessionParams
	miss := func(err error) {
		t.Helper()
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("expected no session, got %v", err)
		}
	}
	for _, path := range paths {
		actor := uuid.New()
		_, err := q.CreateActor(ctx, CreateActorParams{WorkspaceID: w, ID: actor, Role: "agent"})
		check(t, err)
		s := deviceFixture(t, ctx, q, w, p, actor, uuid.New(), profile, path)
		_, err = q.RegisterSession(ctx, s)
		check(t, err)
		sessions = append(sessions, s)
		keys = append(keys, ResolveNativeSessionParams{WorkspaceID: w, ProjectID: p, DeviceID: s.DeviceID, ProfileID: profile, NativeID: s.NativeID, ActorID: actor})
	}
	verify := func(i int) {
		t.Helper()
		r, err := q.ResolveNativeSession(ctx, keys[i])
		check(t, err)
		s := sessions[i]
		if r.SessionID != s.ID || !r.BindingID.Valid || r.BindingID.Bytes != s.BindingID || r.ActorID != s.ActorID || r.LocalPath != paths[i] || r.Provider != "codex" || r.ProfileLabel != "default" || r.Branch != "codex/test" || !r.Worktree {
			t.Fatalf("wrong session or checkout: %+v", r)
		}
	}
	verify(0)
	verify(1)
	for _, change := range []func(*ResolveNativeSessionParams){
		func(k *ResolveNativeSessionParams) { k.DeviceID = keys[1].DeviceID },
		func(k *ResolveNativeSessionParams) { k.ActorID = keys[1].ActorID },
		func(k *ResolveNativeSessionParams) { k.WorkspaceID = uuid.New() },
		func(k *ResolveNativeSessionParams) { k.ProjectID = uuid.New() },
		func(k *ResolveNativeSessionParams) { k.ProfileID = uuid.New() },
		func(k *ResolveNativeSessionParams) { k.NativeID = "other" },
	} {
		k := keys[0]
		change(&k)
		_, err := q.ResolveNativeSession(ctx, k)
		miss(err)
	}
	s := sessions[0]
	s.ID = uuid.New()
	_, err := q.RegisterSession(ctx, s)
	expectState(t, err, "23505")
	s.NativeID = "other"
	bad := s
	bad.BindingID = sessions[1].BindingID
	_, err = q.RegisterSession(ctx, bad)
	miss(err)
	_, err = q.RegisterAgentInstance(ctx, RegisterAgentInstanceParams{WorkspaceID: w, DeviceID: s.DeviceID, ID: uuid.New(), ActorID: owner, Provider: "codex", ProfileLabel: "browser"})
	expectState(t, err, "23503")
	_, err = pool.Exec(ctx, "UPDATE workspace_bindings SET local_path='changed' WHERE id=$1", s.BindingID)
	expectState(t, err, "23514")
	_, err = pool.Exec(ctx, "UPDATE agent_instances SET provider='other' WHERE device_id=$1", s.DeviceID)
	expectState(t, err, "23514")
	obs := ObserveDeviceParams{WorkspaceID: w, ID: s.DeviceID}
	d, err := q.ObserveDevice(ctx, obs)
	check(t, err)
	if !d.LastSeenAt.Valid {
		t.Fatal("device not observed")
	}
	_, err = pool.Exec(ctx, "UPDATE execution_devices SET revoked_at=clock_timestamp() WHERE workspace_id=$1 AND id=$2", w, s.DeviceID)
	check(t, err)
	_, err = q.ObserveDevice(ctx, obs)
	miss(err)
	_, err = q.ResolveNativeSession(ctx, keys[0])
	miss(err)
	_, err = q.RegisterSession(ctx, s)
	miss(err)
	ticket := uuid.New()
	check(t, q.RegisterTicket(ctx, RegisterTicketParams{WorkspaceID: w, ProjectID: p, ID: ticket}))
	claim := ClaimTicketParams{WorkspaceID: w, ProjectID: p, TicketID: ticket, ExpectedVersion: 1, SessionID: sessions[0].ID}
	_, err = q.ClaimTicket(ctx, claim)
	miss(err)
	verify(1)
	claim.SessionID = sessions[1].ID
	_, err = q.ClaimTicket(ctx, claim)
	check(t, err)
	check(t, EndSession(ctx, pool, w, p, claim.SessionID))
	_, err = q.ResolveNativeSession(ctx, keys[1])
	miss(err)
}

func seedLegacySession(t *testing.T, ctx context.Context, pool *pgxpool.Pool) func() {
	q := New(pool)
	w, p, a, id := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	check(t, q.CreateWorkspace(ctx, w))
	_, err := q.CreateActor(ctx, CreateActorParams{WorkspaceID: w, ID: a, Role: "agent"})
	check(t, err)
	// This fixture runs before the project metadata migration. Keep the
	// historical column list here, separate from the current generated client.
	_, err = pool.Exec(ctx, "INSERT INTO projects(workspace_id,id,project_key,name,default_ticket_type) VALUES($1,$2,'OLD','Older','general')", w, p)
	check(t, err)
	_, err = pool.Exec(ctx, "INSERT INTO collaboration_sessions(workspace_id,project_id,id,actor_id,device_id,profile_id,native_id) VALUES ($1,$2,$3,$4,$5,$6,'old')", w, p, id, a, uuid.New(), uuid.New())
	check(t, err)
	return func() {
		row, err := q.GetSession(ctx, GetSessionParams{WorkspaceID: w, ProjectID: p, ID: id})
		check(t, err)
		if row.BindingID.Valid {
			t.Fatal("legacy checkout fabricated")
		}
		ticket := uuid.New()
		check(t, q.RegisterTicket(ctx, RegisterTicketParams{WorkspaceID: w, ProjectID: p, ID: ticket}))
		_, err = q.ClaimTicket(ctx, ClaimTicketParams{WorkspaceID: w, ProjectID: p, TicketID: ticket, ExpectedVersion: 1, SessionID: id})
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("unbound claim: %v", err)
		}
		check(t, EndSession(ctx, pool, w, p, id))
	}
}
