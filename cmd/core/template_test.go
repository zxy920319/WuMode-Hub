package main

import (
	"encoding/json"
	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/fulfillment"
	"reflect"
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
	if ledger.ProjectStage != db.Developing || ledger.ReviewStage {
		t.Fatal("new project")
	}
	must(q.CheckDelivery(ctx, ws, p, blocked, true, false))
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
	if ledger.ProjectStage != db.Developing {
		t.Fatal("configuration is not a release")
	}
	if target := ledger.Plans[blocked.String()].Units["App"].Target; target.Repository != 82 || target.Environment != "lab" || target.Branch != "work" {
		t.Fatal(target)
	}
	// An ordinary ticket may finish development before its owner's batch.
	must(q.CheckDelivery(ctx, ws, p, blocked, true, false))
	if q.CheckDelivery(ctx, ws, p, blocked, true, true) == nil {
		t.Fatal("pending archive")
	}
	id := blocked.String()
	must(change(2, `{"Action":"request","Release":"first","Scope":"one","Version":"v1","Product":"App","Tickets":["`+id+`"]}`))
	must(change(3, `{"Action":"decision","Release":"first","Stage":"approved"}`))
	// Replay a previously accepted agent result as the migration would.
	for i, step := range []string{"deploy", "verify"} {
		event := fulfillment.Change{Action: "result", Release: "first", Scope: step, Included: []string{id}, Stage: "passed", Evidence: "receipt"}
		_, err = pool.Exec(ctx, "INSERT INTO fulfillment_events(workspace_id,project_id,revision,actor_id,session_id,recorded_at,change) VALUES($1,$2,$3,$4,$5,now(),$6)", ws, p, 5+i, owner, uuid.New(), event)
		must(err)
		l, err := q.DeliveryView(ctx, ws, p)
		must(err)
		if (l.ProjectStage == db.InUse) != (step == "verify") {
			t.Fatal(step, l.ProjectStage)
		}
	}
	_, err = pool.Exec(ctx, `INSERT INTO projects(workspace_id,id,project_key,name,default_ticket_type)
 SELECT $1,gen_random_uuid(),'PR'||n,'Empty '||n,'general' FROM generate_series(1,19) n`, ws)
	must(err)
	for _, archived := range []bool{true, false} {
		_, err = pool.Exec(ctx, "UPDATE projects SET archived=$3 WHERE workspace_id=$1 AND id=$2", ws, p, archived)
		must(err)
		l, err := q.DeliveryView(ctx, ws, p)
		must(err)
		want := 20
		if archived {
			want--
		}
		for _, inventory := range []bool{true, false} {
			before := pool.Stat().AcquireCount()
			books, e := q.DeliverySummaries(ctx, ws, inventory)
			must(e)
			n := pool.Stat().AcquireCount() - before
			t.Logf("projects=20 archived=%t inventory=%t acquisitions=%d", archived, inventory, n)
			if n > 5 || len(books) != want || (books[p] == nil) != archived {
				t.Fatal("scope or query count", len(books), n)
			}
			for project, book := range books {
				if project != p && (len(book.Inventory) > 0 || len(book.Plans) > 0 || book.Repository != nil) {
					t.Fatal("cross-project delivery")
				}
			}
			if !archived && (books[p].ProjectStage != l.ProjectStage || inventory && !reflect.DeepEqual(books[p].Inventory, l.Inventory) || !inventory && !reflect.DeepEqual(books[p].Plans, l.Plans)) {
				t.Fatal("batch and individual view differ")
			}
		}

		if archived && (l.ProjectStage != db.Archived || change(6, template) == nil) || !archived && l.ProjectStage != db.InUse || len(l.History) != 6 {
			t.Fatal("archive/restore", l.ProjectStage)
		}
	}
}
