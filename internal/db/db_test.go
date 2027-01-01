package db_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OpenNSW/core/database"

	"github.com/handysof/openpos/internal/db"
	"github.com/handysof/openpos/internal/db/dbtest"
)

func TestRebind(t *testing.T) {
	tests := []struct {
		name   string
		driver database.Driver
		query  string
		want   string
	}{
		{
			name:   "sqlite unchanged",
			driver: database.SQLite,
			query:  "SELECT * FROM items WHERE tenant_id = ? AND sku = ?",
			want:   "SELECT * FROM items WHERE tenant_id = ? AND sku = ?",
		},
		{
			name:   "postgres basic placeholders",
			driver: database.Postgres,
			query:  "SELECT * FROM items WHERE tenant_id = ? AND sku = ? AND active = ?",
			want:   "SELECT * FROM items WHERE tenant_id = $1 AND sku = $2 AND active = $3",
		},
		{
			name:   "postgres no placeholders",
			driver: database.Postgres,
			query:  "SELECT 1",
			want:   "SELECT 1",
		},
		{
			name:   "postgres preserves single quoted string and escaped quotes",
			driver: database.Postgres,
			query:  "SELECT 'what''s up?' FROM items WHERE name = ? AND note = '?'",
			want:   "SELECT 'what''s up?' FROM items WHERE name = $1 AND note = '?'",
		},
		{
			name:   "postgres preserves double quoted identifier",
			driver: database.Postgres,
			query:  `SELECT "col?" FROM items WHERE id = ?`,
			want:   `SELECT "col?" FROM items WHERE id = $1`,
		},
		{
			name:   "postgres preserves line and block comments",
			driver: database.Postgres,
			query:  "SELECT /* ignore ? */ * FROM items -- also ignore ?\nWHERE id = ? AND sku = ?",
			want:   "SELECT /* ignore ? */ * FROM items -- also ignore ?\nWHERE id = $1 AND sku = $2",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := db.Rebind(tc.driver, tc.query)
			if got != tc.want {
				t.Errorf("Rebind(%q, %q)\n got: %q\nwant: %q", tc.driver, tc.query, got, tc.want)
			}
		})
	}
}

func TestOpenSQLitePragmas(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "test.db")

	sqlDB, err := db.Open(ctx, database.Config{
		Driver: database.SQLite,
		SQLite: &database.SQLiteConfig{Path: dbPath},
	})
	if err != nil {
		t.Fatalf("Open() unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	var journalMode string
	if err := sqlDB.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatalf("PRAGMA journal_mode: %v", err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		t.Errorf("journal_mode = %q, want wal", journalMode)
	}

	var foreignKeys int
	if err := sqlDB.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		t.Fatalf("PRAGMA foreign_keys: %v", err)
	}
	if foreignKeys != 1 {
		t.Errorf("foreign_keys = %d, want 1", foreignKeys)
	}

	var busyTimeout int
	if err := sqlDB.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		t.Fatalf("PRAGMA busy_timeout: %v", err)
	}
	if busyTimeout != 5000 {
		t.Errorf("busy_timeout = %d, want 5000", busyTimeout)
	}
}

func TestOpenUnsupportedDriver(t *testing.T) {
	_, err := db.Open(context.Background(), database.Config{
		Driver: database.MySQL,
		MySQL: &database.MySQLConfig{
			Host:     "localhost",
			User:     "u",
			Password: "p",
			Name:     "n",
		},
	})
	if err == nil {
		t.Fatal("Open() with mysql driver succeeded, want error")
	}
}

func TestWithTx(t *testing.T) {
	dbtest.Run(t, func(t *testing.T, tdb *dbtest.DB) {
		ctx := context.Background()
		now := time.Now().UTC().Format(time.RFC3339Nano)
		insertTenant := tdb.Rebind("INSERT INTO tenants (id, name, slug, created_at, updated_at) VALUES (?, ?, ?, ?, ?)")
		countTenant := tdb.Rebind("SELECT COUNT(*) FROM tenants WHERE id = ?")

		// 1. Commit succeeds and persists data.
		err := db.WithTx(ctx, tdb.DB, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, insertTenant, "t-commit", "Committed", "committed", now, now)
			return err
		})
		if err != nil {
			t.Fatalf("WithTx commit error: %v", err)
		}

		var count int
		if err := tdb.DB.QueryRowContext(ctx, countTenant, "t-commit").Scan(&count); err != nil {
			t.Fatalf("count committed tenant: %v", err)
		}
		if count != 1 {
			t.Errorf("committed tenant count = %d, want 1", count)
		}

		// 2. Returned error rolls back the transaction.
		sentinel := errors.New("boom")
		err = db.WithTx(ctx, tdb.DB, func(ctx context.Context, tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, insertTenant, "t-rollback", "Rolled Back", "rolled-back", now, now); err != nil {
				return err
			}
			return sentinel
		})
		if !errors.Is(err, sentinel) {
			t.Fatalf("WithTx error = %v, want %v", err, sentinel)
		}

		if err := tdb.DB.QueryRowContext(ctx, countTenant, "t-rollback").Scan(&count); err != nil {
			t.Fatalf("count rolled-back tenant: %v", err)
		}
		if count != 0 {
			t.Errorf("rolled-back tenant count = %d, want 0", count)
		}

		// 3. Panic rolls back the transaction and re-panics.
		func() {
			defer func() {
				if r := recover(); r == nil {
					t.Fatal("expected panic to propagate")
				}
			}()
			_ = db.WithTx(ctx, tdb.DB, func(ctx context.Context, tx *sql.Tx) error {
				if _, err := tx.ExecContext(ctx, insertTenant, "t-panic", "Panicked", "panicked", now, now); err != nil {
					return err
				}
				panic("unexpected panic")
			})
		}()

		if err := tdb.DB.QueryRowContext(ctx, countTenant, "t-panic").Scan(&count); err != nil {
			t.Fatalf("count panicked tenant: %v", err)
		}
		if count != 0 {
			t.Errorf("panicked tenant count = %d, want 0", count)
		}
	})
}

func TestInitSchemaIdempotentAndM1Tables(t *testing.T) {
	dbtest.Run(t, func(t *testing.T, tdb *dbtest.DB) {
		ctx := context.Background()

		// Re-running InitSchema must be idempotent.
		if err := db.InitSchema(ctx, tdb.DB, tdb.Driver); err != nil {
			t.Fatalf("second InitSchema() failed: %v", err)
		}

		now := time.Now().UTC().Format(time.RFC3339Nano)

		// Exercise all 7 M1 tables with relational inserts.
		stmts := []struct {
			name  string
			query string
			args  []any
		}{
			{
				name:  "tenants",
				query: "INSERT INTO tenants (id, name, slug, created_at, updated_at) VALUES (?, ?, ?, ?, ?)",
				args:  []any{"ten-1", "Acme Shop", "acme", now, now},
			},
			{
				name:  "currencies",
				query: "INSERT INTO currencies (tenant_id, code, name, symbol, decimals, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
				args:  []any{"ten-1", "USD", "US Dollar", "$", 2, now, now},
			},
			{
				name:  "stores",
				query: "INSERT INTO stores (id, tenant_id, code, name, currency_code, rounding_mode, cash_rounding_step, active, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
				args:  []any{"store-1", "ten-1", "MAIN", "Main Branch", "USD", "half_up", 1, true, now, now},
			},
			{
				name:  "item_groups",
				query: "INSERT INTO item_groups (id, tenant_id, name, description, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)",
				args:  []any{"grp-1", "ten-1", "T-Shirts", "Cotton tees", now, now},
			},
			{
				name:  "items",
				query: "INSERT INTO items (id, tenant_id, group_id, sku, name, unit, price_mode, base_price, currency_code, tax_class, attributes, tracking, stocked, active, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
				args:  []any{"item-1", "ten-1", "grp-1", "TSHIRT-M-NVY", "Navy T-Shirt M", "each", "fixed", int64(1999), "USD", "standard", `{"size":"M","colour":"navy"}`, "none", true, true, now, now},
			},
			{
				name:  "item_barcodes",
				query: "INSERT INTO item_barcodes (id, tenant_id, item_id, barcode, created_at) VALUES (?, ?, ?, ?, ?)",
				args:  []any{"bc-1", "ten-1", "item-1", "0123456789012", now},
			},
			{
				name:  "store_items",
				query: "INSERT INTO store_items (tenant_id, store_id, item_id, price_override, available, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
				args:  []any{"ten-1", "store-1", "item-1", int64(1799), true, now, now},
			},
		}

		for _, s := range stmts {
			if _, err := tdb.DB.ExecContext(ctx, tdb.Rebind(s.query), s.args...); err != nil {
				t.Fatalf("insert into %s failed: %v", s.name, err)
			}
		}

		// Verify foreign key enforcement blocks orphan inserts on both dialects.
		orphan := tdb.Rebind("INSERT INTO item_groups (id, tenant_id, name, description, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)")
		if _, err := tdb.DB.ExecContext(ctx, orphan, "grp-orphan", "missing-tenant", "Orphan", "", now, now); err == nil {
			t.Fatal("expected foreign key violation for missing tenant, got nil")
		}
	})
}
