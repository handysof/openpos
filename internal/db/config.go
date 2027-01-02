package db

import (
	"fmt"

	"github.com/OpenNSW/core/database"
)

const defaultSQLitePath = "openpos.db"

// DefaultConfig returns the default local SQLite database configuration.
func DefaultConfig() database.Config {
	return database.Config{
		Driver: database.SQLite,
		SQLite: &database.SQLiteConfig{
			Path: defaultSQLitePath,
		},
	}
}

// ApplyDefaults fills omitted database fields with OpenPOS defaults (local SQLite).
func ApplyDefaults(cfg *database.Config) {
	if cfg.Driver == "" {
		cfg.Driver = database.SQLite
		if cfg.SQLite == nil {
			cfg.SQLite = &database.SQLiteConfig{Path: defaultSQLitePath}
		}
	}
	if cfg.Driver == database.SQLite && cfg.SQLite != nil && cfg.SQLite.Path == "" {
		cfg.SQLite.Path = defaultSQLitePath
	}
}

// ValidateConfig checks that cfg selects an OpenPOS-supported driver (SQLite or
// Postgres) and passes github.com/OpenNSW/core/database validation.
func ValidateConfig(cfg database.Config) error {
	switch cfg.Driver {
	case database.SQLite, database.Postgres:
	default:
		return fmt.Errorf("db: unsupported driver %q (expected %q or %q)", cfg.Driver, database.SQLite, database.Postgres)
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("db: %w", err)
	}
	return nil
}
