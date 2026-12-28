package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// QueryRows collects a complete result on the caller's connection or transaction.
// CollectRows closes the rows even when scanning fails.
func QueryRows[T any](ctx context.Context, db DBTX, scan pgx.RowToFunc[T], sql string, args ...any) ([]T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scan)
}
