package main

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/zxy920319/WuMode-Hub/migrations"
)

func migratedTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("WUMODE_TEST_POSTGRES")
	if url == "" {
		t.Skip("requires disposable postgres")
	}
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := pgxpool.ParseConfig(url)
	must(err)
	schema := "core_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	must(err)
	t.Cleanup(pool.Close)
	_, err = pool.Exec(ctx, "CREATE SCHEMA "+schema)
	must(err)
	t.Cleanup(func() { pool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE") })
	sql := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { sql.Close() })
	provider, err := migrations.Provider(sql)
	must(err)
	_, err = provider.Up(ctx)
	must(err)
	return pool
}
