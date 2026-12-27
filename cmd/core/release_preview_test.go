package main

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	f "github.com/zxy920319/WuMode-Hub/internal/core/fulfillment"
	"slices"
	"strings"
	"testing"
)

func TestReleasePreviewPostgres(t *testing.T) {
	pool := migratedTestPool(t)
	ctx := t.Context()
	q := db.New(pool)
	ws, p, owner := uuid.New(), uuid.New(), uuid.New()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(q.CreateWorkspace(ctx, ws))
	_, err := q.CreateActor(ctx, db.CreateActorParams{WorkspaceID: ws, ID: owner, Role: "owner"})
	must(err)
	_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: ws, ID: p, ProjectKey: "TEST", Name: "Hub", DefaultTicketType: "code"})
	must(err)
	_, err = pool.Exec(ctx, "INSERT INTO repository_bindings(workspace_id,project_id,binding_id,revision,github_id,full_name,canonical_branch,merge_method) VALUES($1,$2,$3,1,42,'team/demo','main','merge')", ws, p, uuid.New())
	must(err)
	write := func(v int64, c f.Change) error {
		raw, err := json.Marshal(c)
		must(err)
		_, _, err = q.ChangeDelivery(ctx, db.Command{WorkspaceID: ws, ProjectID: p, ActorID: owner}, v, raw)
		return err
	}
	target := f.Target{Kind: "service", Environment: "lab", Repository: 42, FullName: "team/demo", Branch: "main"}
	targets := map[string]f.Target{"Hub": target}
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	direct := f.Change{Action: "main_commit", Version: a, Product: "Hub", Targets: targets, Evidence: "main"}
	must(write(0, direct))
	c := f.Change{Action: "request", Release: "r", Product: "Hub", Environment: "lab", Targets: targets, Version: a, Scope: "full", Commits: []string{a}, Artifacts: []string{"image"}, Preview: &f.Preview{CI: "green", Backup: "ok", Rollback: "old", Migration: "none", Downtime: "20s"}}
	if write(1, c) == nil {
		t.Fatal("hidden direct commit")
	}
	c.Preview.Changes = []f.Entry{{SHA: a, Status: "confirm_target"}}
	must(write(1, c))
	direct.Version = b
	must(write(2, direct))
	d := f.Change{Action: "decision", Product: "Hub", Version: a, Environment: "lab", Scope: "full", Release: "r", Stage: "approved"}
	if write(2, d) == nil {
		t.Fatal("stale")
	}
	must(write(3, d))
	if write(4, d) == nil {
		t.Fatal("replay")
	}
	v, err := q.DeliveryView(ctx, ws, p)
	must(err)
	if len(v.Inventory) != 1 || v.Inventory[0].Running != "" || v.Inventory[0].Main[0].Status != "await_batch" || v.Inventory[0].Main[1].Status != "approved" || v.ProjectStage != db.Developing {
		t.Fatal(v.Inventory)
	}
	targetRun := db.RunTarget{Workspace: ws, Project: p, Worker: uuid.New(), Release: "r", Product: "Hub", Version: a, RepositoryID: 42, Repository: "team/demo", Branch: "main", Environment: "lab"}
	bad := targetRun
	bad.Environment = "production"
	var calls []string
	digest := "sha256:" + strings.Repeat("c", 64)
	ready := false
	var driver db.Driver
	driver = func(ctx context.Context, phase string, r f.Release) (db.Probe, error) {
		calls = append(calls, phase)
		switch phase {
		case "preflight":
			return db.Probe{Empty: true}, nil
		case "build":
			if db.RunRelease(ctx, pool, targetRun, driver) == nil {
				t.Fatal("parallel release")
			}
			return db.Probe{Digest: digest}, nil
		case "probe":
			return db.Probe{SHA: a, Digest: digest, Healthy: true, Resource: ready, Persisted: true}, nil
		}
		return db.Probe{}, nil
	}
	if db.RunRelease(ctx, pool, bad, driver) == nil || len(calls) != 0 || write(4, f.Change{Action: "runner", Stage: "build"}) == nil {
		t.Fatal("trusted runner only")
	}
	if db.RunRelease(ctx, pool, targetRun, driver) == nil {
		t.Fatal("unverified resource")
	}
	v, err = q.DeliveryView(ctx, ws, p)
	must(err)
	if v.Releases["r"].Phase != "unknown" || v.Inventory[0].Running != "" {
		t.Fatal(v.Releases, calls)
	}
	ready = true
	must(db.RunRelease(ctx, pool, targetRun, driver))
	must(db.RunRelease(ctx, pool, targetRun, driver))
	if !slices.Equal(calls, []string{"preflight", "build", "test", "backup", "transfer", "preflight", "activate", "probe", "probe"}) {
		t.Fatal(calls)
	}
	v, err = q.DeliveryView(ctx, ws, p)
	must(err)
	if v.Inventory[0].Running != a || v.Inventory[0].Pending != 1 || v.Inventory[0].Main[1].Status != "delivered" || v.ProjectStage != db.InUse {
		t.Fatal(v.Inventory)
	}
}
