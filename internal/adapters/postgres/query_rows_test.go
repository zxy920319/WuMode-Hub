package postgres

import (
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestQueryRows(t *testing.T) {
	ctx, pool := isolatedPool(t)
	tx, err := pool.Begin(ctx)
	check(t, err)
	defer tx.Rollback(ctx)

	empty, err := QueryRows(ctx, tx, pgx.RowTo[int], "SELECT 1 WHERE false")
	check(t, err)
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected a non-nil empty slice, got %#v", empty)
	}

	failure := errors.New("stop scanning")
	_, err = QueryRows(ctx, tx, func(pgx.CollectableRow) (int, error) {
		return 0, failure
	}, "SELECT generate_series(1, 10)")
	if err != failure {
		t.Fatalf("scan error changed: %v", err)
	}
	// The same transaction must be usable immediately after the failed scan.
	values, err := QueryRows(ctx, tx, pgx.RowTo[int], "SELECT generate_series(1, $1::int)", 3)
	check(t, err)
	if !slices.Equal(values, []int{1, 2, 3}) {
		t.Fatalf("unexpected result: %v", values)
	}

	check(t, tx.Rollback(ctx))
	values, err = QueryRows(ctx, tx, pgx.RowTo[int], "SELECT 1")
	if values != nil || err != pgx.ErrTxClosed {
		t.Fatalf("query error changed: %#v, %v", values, err)
	}
}
