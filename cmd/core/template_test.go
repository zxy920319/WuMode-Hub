package main

import (
	"encoding/json"
	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"testing"
)

func TestDeliveryTemplatePostgres(t *testing.T) {
	pool := migratedTestPool(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	q := db.New(pool)
	ws, p, owner := uuid.New(), uuid.New(), uuid.New()
	must(q.CreateWorkspace(ctx, ws))
	_, err := q.CreateActor(ctx, db.CreateActorParams{WorkspaceID: ws, ID: owner, Role: "owner"})
	must(err)
	_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: ws, ID: p, ProjectKey: "TEST", Name: "Hub", DefaultTicketType: "code"})
	must(err)
	blocked := uuid.New()
	_, err = pool.Exec(ctx, "INSERT INTO ticket_work(workspace_id,project_id,id,state) VALUES($1,$2,$3,'blocked')", ws, p, blocked)
	must(err)
	// Exercise the same template command and ledger view used by the headless and web clients.
	_, err = pool.Exec(ctx, "INSERT INTO repository_bindings(workspace_id,project_id,binding_id,revision,github_id,full_name,canonical_branch,merge_method) VALUES($1,$2,$3,1,42,'team/demo','main','merge')", ws, p, uuid.New())
	must(err)
	ledger, err := q.DeliveryView(ctx, ws, p)
	must(err)
	if ledger.Repository == nil || ledger.Repository.ID != 42 || ledger.Repository.Revision != 1 {
		t.Fatal(ledger.Repository)
	}
	change := func(revision int64, raw string) error {
		_, _, err := q.ChangeDelivery(ctx, db.Command{WorkspaceID: ws, ProjectID: p, ActorID: owner}, revision, json.RawMessage(raw))
		return err
	}
	const template = `{"Action":"template","BindingRevision":1,"Targets":{"App":{"Kind":"service","Environment":"lab","Repository":82,"FullName":"team/other","Branch":"work"}}}`
	if change(0, `{"Action":"template","BindingRevision":2,"Targets":{"App":{"Kind":"git"}}}`) == nil {
		t.Fatal("stale binding accepted")
	}
	must(change(0, template))
	if change(0, template) == nil {
		t.Fatal("stale ledger accepted")
	}
	must(change(1, `{"Action":"plan","Version":"v1","Tickets":["`+blocked.String()+`"],"Targets":{"App":{}}}`))
	ledger, err = q.DeliveryView(ctx, ws, p)
	must(err)
	if target := ledger.Plans[blocked.String()].Units["App"].Target; target.Repository != 82 || target.Environment != "lab" || target.Branch != "work" {
		t.Fatal(target)
	}
}
