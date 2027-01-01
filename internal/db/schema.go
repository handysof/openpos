package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"

	"github.com/OpenNSW/core/database"
)

//go:embed schema/*.sql
var schemaFS embed.FS

// InitSchema applies the embedded idempotent schema for driver inside a
// transaction. Until v1.0.0, each dialect maintains a single idempotent
// schema file edited in place.
func InitSchema(ctx context.Context, sqlDB *sql.DB, driver database.Driver) error {
	var filename string
	switch driver {
	case database.SQLite:
		filename = "schema/sqlite.sql"
	case database.Postgres:
		filename = "schema/postgres.sql"
	default:
		return fmt.Errorf("db: unsupported driver %q for schema init", driver)
	}

	raw, err := schemaFS.ReadFile(filename)
	if err != nil {
		return fmt.Errorf("db: read embedded schema %q: %w", filename, err)
	}

	return WithTx(ctx, sqlDB, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, string(raw)); err != nil {
			return fmt.Errorf("db: apply schema %q: %w", filename, err)
		}
		return nil
	})
}
