// Package migrations embeds the PostgreSQL schema. Callers supply an explicit
// database connection. The preview server never migrates storage on startup.
package migrations

import (
	"database/sql"
	"embed"
	"strconv"
	"strings"

	"github.com/pressly/goose/v3"
)

//go:embed *.sql
var files embed.FS

// LatestVersion is the upper bound for offline restores into this build.
func LatestVersion() int64 {
	entries, err := files.ReadDir(".")
	if err != nil {
		return 0
	}
	var latest int64
	for _, file := range entries {
		prefix, _, _ := strings.Cut(file.Name(), "_")
		n, err := strconv.ParseInt(prefix, 10, 64)
		if err != nil {
			return 0
		}
		latest = max(latest, n)
	}
	return latest
}

func Provider(db *sql.DB) (*goose.Provider, error) {
	return goose.NewProvider(goose.DialectPostgres, db, files)
}
