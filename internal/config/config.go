package config

import (
	"fmt"
	"strings"
	"time"

	"github.com/OpenNSW/core/configyaml"
	"github.com/OpenNSW/core/database"

	"github.com/handysof/openpos/internal/money"
)

const (
	defaultServerAddr             = ":8080"
	defaultReadTimeoutSeconds     = 10
	defaultWriteTimeoutSeconds    = 30
	defaultShutdownTimeoutSeconds = 10
	defaultSQLitePath             = "openpos.db"
	defaultLogLevel               = "info"
	defaultCurrency               = "USD"
)

// Config holds the application configuration for OpenPOS.
type Config struct {
	Server          ServerConfig    `yaml:"server"`
	Database        database.Config `yaml:"database"`
	LogLevel        string          `yaml:"logLevel"`
	DefaultCurrency string          `yaml:"defaultCurrency"`
}

// ServerConfig holds HTTP server settings.
type ServerConfig struct {
	Addr                   string `yaml:"addr"`
	ReadTimeoutSeconds     int    `yaml:"readTimeoutSeconds"`
	WriteTimeoutSeconds    int    `yaml:"writeTimeoutSeconds"`
	ShutdownTimeoutSeconds int    `yaml:"shutdownTimeoutSeconds"`
}

// ReadTimeout returns the HTTP read timeout duration.
func (s ServerConfig) ReadTimeout() time.Duration {
	return time.Duration(s.ReadTimeoutSeconds) * time.Second
}

// WriteTimeout returns the HTTP write timeout duration.
func (s ServerConfig) WriteTimeout() time.Duration {
	return time.Duration(s.WriteTimeoutSeconds) * time.Second
}

// ShutdownTimeout returns the graceful shutdown timeout duration.
func (s ServerConfig) ShutdownTimeout() time.Duration {
	return time.Duration(s.ShutdownTimeoutSeconds) * time.Second
}

// Default returns a valid Config using local SQLite and sensible defaults.
func Default() Config {
	return Config{
		Server: ServerConfig{
			Addr:                   defaultServerAddr,
			ReadTimeoutSeconds:     defaultReadTimeoutSeconds,
			WriteTimeoutSeconds:    defaultWriteTimeoutSeconds,
			ShutdownTimeoutSeconds: defaultShutdownTimeoutSeconds,
		},
		Database: database.Config{
			Driver: database.SQLite,
			SQLite: &database.SQLiteConfig{
				Path: defaultSQLitePath,
			},
		},
		LogLevel:        defaultLogLevel,
		DefaultCurrency: defaultCurrency,
	}
}

// Load reads a YAML configuration file, expands {{env:...}} and {{file:...}}
// placeholders via configyaml.LoadAndExpand, applies defaults to omitted
// fields, and validates the resulting Config.
func Load(path string) (Config, error) {
	var cfg Config
	if err := configyaml.LoadAndExpand(path, &cfg); err != nil {
		return Config{}, fmt.Errorf("config: load %q: %w", path, err)
	}
	cfg.applyDefaults()
	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	return cfg, nil
}

func (c *Config) applyDefaults() {
	if c.Server.Addr == "" {
		c.Server.Addr = defaultServerAddr
	}
	if c.Server.ReadTimeoutSeconds == 0 {
		c.Server.ReadTimeoutSeconds = defaultReadTimeoutSeconds
	}
	if c.Server.WriteTimeoutSeconds == 0 {
		c.Server.WriteTimeoutSeconds = defaultWriteTimeoutSeconds
	}
	if c.Server.ShutdownTimeoutSeconds == 0 {
		c.Server.ShutdownTimeoutSeconds = defaultShutdownTimeoutSeconds
	}
	if c.Database.Driver == "" {
		c.Database.Driver = database.SQLite
		if c.Database.SQLite == nil {
			c.Database.SQLite = &database.SQLiteConfig{Path: defaultSQLitePath}
		}
	}
	if c.Database.Driver == database.SQLite && c.Database.SQLite != nil && c.Database.SQLite.Path == "" {
		c.Database.SQLite.Path = defaultSQLitePath
	}
	if c.LogLevel == "" {
		c.LogLevel = defaultLogLevel
	} else {
		c.LogLevel = strings.ToLower(strings.TrimSpace(c.LogLevel))
	}
	if c.DefaultCurrency == "" {
		c.DefaultCurrency = defaultCurrency
	} else {
		c.DefaultCurrency = strings.ToUpper(strings.TrimSpace(c.DefaultCurrency))
	}
}

// Validate checks that all required configuration fields are valid.
func (c Config) Validate() error {
	if strings.TrimSpace(c.Server.Addr) == "" {
		return fmt.Errorf("server.addr is required")
	}
	if c.Server.ReadTimeoutSeconds < 0 {
		return fmt.Errorf("server.readTimeoutSeconds must be non-negative")
	}
	if c.Server.WriteTimeoutSeconds < 0 {
		return fmt.Errorf("server.writeTimeoutSeconds must be non-negative")
	}
	if c.Server.ShutdownTimeoutSeconds < 0 {
		return fmt.Errorf("server.shutdownTimeoutSeconds must be non-negative")
	}

	switch c.Database.Driver {
	case database.SQLite, database.Postgres:
	default:
		return fmt.Errorf("unsupported database driver %q (expected %q or %q)", c.Database.Driver, database.SQLite, database.Postgres)
	}
	if err := c.Database.Validate(); err != nil {
		return fmt.Errorf("database: %w", err)
	}

	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("invalid logLevel %q (expected debug, info, warn, or error)", c.LogLevel)
	}

	if _, err := money.NewCurrency(c.DefaultCurrency, 2); err != nil {
		return fmt.Errorf("invalid defaultCurrency %q: %w", c.DefaultCurrency, err)
	}

	return nil
}
