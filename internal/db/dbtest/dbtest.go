package dbtest

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"testing"

	"github.com/OpenNSW/core/database"

	"github.com/handysof/openpos/internal/db"
)

// EnvTestPGDSN is the environment variable that enables Postgres dual-dialect
// tests when set to a valid PostgreSQL connection URL.
const EnvTestPGDSN = "OPENPOS_TEST_PG_DSN"

// DB bundles an initialized test database handle with its dialect.
type DB struct {
	DB     *sql.DB
	Driver database.Driver
}

// Rebind converts ? placeholders to $1, $2, ... when running against Postgres.
func (d *DB) Rebind(query string) string {
	return db.Rebind(d.Driver, query)
}

// Run executes fn as a subtest against an isolated SQLite database (always)
// and against an isolated Postgres schema when OPENPOS_TEST_PG_DSN is set.
func Run(t *testing.T, fn func(t *testing.T, tdb *DB)) {
	t.Helper()

	t.Run("sqlite", func(t *testing.T) {
		tdb := openSQLite(t)
		fn(t, tdb)
	})

	if pgDSN := os.Getenv(EnvTestPGDSN); pgDSN != "" {
		t.Run("postgres", func(t *testing.T) {
			tdb := openPostgres(t, pgDSN)
			fn(t, tdb)
		})
	}
}

func openSQLite(t *testing.T) *DB {
	t.Helper()

	ctx := context.Background()
	sqlDB, err := db.Open(ctx, database.Config{
		Driver: database.SQLite,
		SQLite: &database.SQLiteConfig{Path: ":memory:"},
	})
	if err != nil {
		t.Fatalf("dbtest: open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	if err := db.InitSchema(ctx, sqlDB, database.SQLite); err != nil {
		t.Fatalf("dbtest: init sqlite schema: %v", err)
	}

	return &DB{DB: sqlDB, Driver: database.SQLite}
}

func openPostgres(t *testing.T, dsn string) *DB {
	t.Helper()

	ctx := context.Background()
	adminDB, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("dbtest: open postgres admin connection: %v", err)
	}
	if err := adminDB.PingContext(ctx); err != nil {
		_ = adminDB.Close()
		t.Fatalf("dbtest: ping postgres: %v", err)
	}

	schemaName, err := randomSchemaName()
	if err != nil {
		_ = adminDB.Close()
		t.Fatalf("dbtest: generate schema name: %v", err)
	}

	if _, err := adminDB.ExecContext(ctx, fmt.Sprintf("CREATE SCHEMA %s", schemaName)); err != nil {
		_ = adminDB.Close()
		t.Fatalf("dbtest: create schema %s: %v", schemaName, err)
	}

	testDSN, err := withSearchPath(dsn, schemaName)
	if err != nil {
		_, _ = adminDB.ExecContext(ctx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schemaName))
		_ = adminDB.Close()
		t.Fatalf("dbtest: build postgres search_path DSN: %v", err)
	}

	pgDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		_, _ = adminDB.ExecContext(ctx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schemaName))
		_ = adminDB.Close()
		t.Fatalf("dbtest: open postgres test connection: %v", err)
	}

	t.Cleanup(func() {
		_ = pgDB.Close()
		_, _ = adminDB.ExecContext(context.Background(), fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schemaName))
		_ = adminDB.Close()
	})

	if err := pgDB.PingContext(ctx); err != nil {
		t.Fatalf("dbtest: ping postgres test connection: %v", err)
	}

	if err := db.InitSchema(ctx, pgDB, database.Postgres); err != nil {
		t.Fatalf("dbtest: init postgres schema: %v", err)
	}

	return &DB{DB: pgDB, Driver: database.Postgres}
}

func randomSchemaName() (string, error) {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return "openpos_test_" + hex.EncodeToString(buf[:]), nil
}

func withSearchPath(rawDSN, schema string) (string, error) {
	u, err := url.Parse(rawDSN)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String(), nil
}
