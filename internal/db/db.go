package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/OpenNSW/core/database"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

// DBTX is the common query interface satisfied by both *sql.DB and *sql.Tx.
// Repositories accept DBTX so services own transaction boundaries.
type DBTX interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

var (
	_ DBTX = (*sql.DB)(nil)
	_ DBTX = (*sql.Tx)(nil)
)

var sqlitePragmas = []string{
	"PRAGMA journal_mode = WAL",
	"PRAGMA foreign_keys = ON",
	"PRAGMA busy_timeout = 5000",
}

// Open opens a database connection pool using github.com/OpenNSW/core/database.
// When using SQLite, it ensures single-connection safety for in-memory or
// default pools and applies WAL, foreign_keys, and busy_timeout pragmas.
func Open(ctx context.Context, cfg database.Config) (*sql.DB, error) {
	switch cfg.Driver {
	case database.SQLite, database.Postgres:
	default:
		return nil, fmt.Errorf("db: unsupported driver %q (expected %q or %q)", cfg.Driver, database.SQLite, database.Postgres)
	}

	sqlDB, err := database.New(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("db: open %s: %w", cfg.Driver, err)
	}

	if cfg.Driver == database.SQLite {
		if cfg.SQLite != nil && (cfg.SQLite.Path == ":memory:" || cfg.SQLite.Pool.MaxOpenConns == 0) {
			sqlDB.SetMaxOpenConns(1)
		}
		if err := applySQLitePragmas(ctx, sqlDB); err != nil {
			_ = sqlDB.Close()
			return nil, err
		}
	}

	return sqlDB, nil
}

func applySQLitePragmas(ctx context.Context, sqlDB *sql.DB) error {
	for _, pragma := range sqlitePragmas {
		if _, err := sqlDB.ExecContext(ctx, pragma); err != nil {
			return fmt.Errorf("db: apply %q: %w", pragma, err)
		}
	}
	return nil
}

// WithTx runs fn inside a database transaction. If fn returns an error or
// panics, the transaction is rolled back; otherwise it is committed.
func WithTx(ctx context.Context, sqlDB *sql.DB, fn func(ctx context.Context, tx *sql.Tx) error) (retErr error) {
	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("db: begin tx: %w", err)
	}

	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
	}()

	if err := fn(ctx, tx); err != nil {
		if rbErr := tx.Rollback(); rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
			return errors.Join(err, fmt.Errorf("db: rollback tx: %w", rbErr))
		}
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("db: commit tx: %w", err)
	}
	return nil
}

// Rebind converts ? placeholders to $1, $2, ... for Postgres while leaving
// queries unchanged for SQLite. Question marks inside quoted strings, quoted
// identifiers, or SQL comments are preserved verbatim.
func Rebind(driver database.Driver, query string) string {
	if driver != database.Postgres || !strings.ContainsRune(query, '?') {
		return query
	}

	var b strings.Builder
	b.Grow(len(query) + 16)

	argIndex := 1
	n := len(query)
	for i := 0; i < n; i++ {
		ch := query[i]
		switch ch {
		case '\'':
			b.WriteByte(ch)
			for i++; i < n; i++ {
				b.WriteByte(query[i])
				if query[i] == '\'' {
					if i+1 < n && query[i+1] == '\'' {
						i++
						b.WriteByte(query[i])
						continue
					}
					break
				}
			}
		case '"':
			b.WriteByte(ch)
			for i++; i < n; i++ {
				b.WriteByte(query[i])
				if query[i] == '"' {
					if i+1 < n && query[i+1] == '"' {
						i++
						b.WriteByte(query[i])
						continue
					}
					break
				}
			}
		case '-':
			if i+1 < n && query[i+1] == '-' {
				b.WriteString("--")
				for i += 2; i < n; i++ {
					b.WriteByte(query[i])
					if query[i] == '\n' {
						break
					}
				}
			} else {
				b.WriteByte(ch)
			}
		case '/':
			if i+1 < n && query[i+1] == '*' {
				b.WriteString("/*")
				for i += 2; i < n; i++ {
					b.WriteByte(query[i])
					if query[i] == '*' && i+1 < n && query[i+1] == '/' {
						i++
						b.WriteByte(query[i])
						break
					}
				}
			} else {
				b.WriteByte(ch)
			}
		case '?':
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(argIndex))
			argIndex++
		default:
			b.WriteByte(ch)
		}
	}
	return b.String()
}
