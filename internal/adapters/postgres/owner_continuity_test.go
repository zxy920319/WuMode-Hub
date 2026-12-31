package postgres

import (
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/zxy920319/WuMode-Hub/migrations"
	"testing"
)

func TestOwnerContinuityMigration(t *testing.T) {
	ctx, db := isolatedPool(t)
	pool := stdlib.OpenDBFromPool(db)
	defer pool.Close()
	m, err := migrations.Provider(pool)
	check(t, err)
	_, err = m.UpTo(ctx, 125)
	check(t, err)
	w := uuid.New()
	owner := Owners{Pool: db, Workspace: w}
	check(t, owner.Bootstrap(ctx, uuid.NewString()))
	id := uuid.New()
	_, err = db.Exec(ctx, `INSERT INTO owner_sessions(workspace_id,id,verifier,expires_at)
 VALUES ($1,$2,sha256('current'),statement_timestamp()+interval '12 hours')`, w, id)
	check(t, err)
	_, err = db.Exec(ctx, `INSERT INTO owner_sessions(workspace_id,id,verifier,created_at,expires_at,revoked_at,revoked_by)
 VALUES ($1,gen_random_uuid(),sha256('past'),now()-interval '13 hours',now()-interval '1 hour',null,null),
 ($1,gen_random_uuid(),sha256('limited'),now(),now()+interval '8 hours',null,null),
 ($1,gen_random_uuid(),sha256('revoked'),now(),now()+interval '12 hours',now(),$2)`, w, id)
	check(t, err)
	for range 2 {
		_, err = m.UpTo(ctx, 126)
		check(t, err)
		var good int
		check(t, db.QueryRow(ctx, `SELECT count(*) FROM owner_sessions WHERE workspace_id=$1 AND
   ((id=$2 AND expires_at='9999-12-31 00:00:00+00' AND revoked_at IS NULL)
    OR (verifier=sha256('revoked') AND revoked_by=$2 AND expires_at-created_at=interval '12 hours')
    OR (verifier=sha256('limited') AND expires_at-created_at=interval '8 hours')
    OR (verifier=sha256('past') AND expires_at<now()))`, w, id).Scan(&good))
		if good != 4 {
			t.Fatalf("unexpected owner session changes: %d", good)
		}
		_, err = m.Down(ctx)
		check(t, err)
	}
}
