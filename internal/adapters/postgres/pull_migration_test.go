package postgres

import (
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/zxy920319/WuMode-Hub/migrations"
	"testing"
)

func TestPullLinkMigration(t *testing.T) {
	ctx, db := isolatedPool(t)
	pool := stdlib.OpenDBFromPool(db)
	defer pool.Close()
	m, err := migrations.Provider(pool)
	check(t, err)
	_, err = m.UpTo(ctx, 98)
	check(t, err)
	for range 2 {
		_, err = m.UpTo(ctx, 99)
		check(t, err)
		var count int
		check(t, db.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name IN ('pull_ticket_scans','pull_ticket_links','pull_ticket_checks')`).Scan(&count))
		if count != 3 {
			t.Fatal(count)
		}
		_, err = m.Down(ctx)
		check(t, err)
		check(t, db.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name IN ('pull_ticket_scans','pull_ticket_links','pull_ticket_checks')`).Scan(&count))
		if count != 0 {
			t.Fatal("rollback left tables")
		}
	}
}
