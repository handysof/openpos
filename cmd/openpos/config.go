package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/OpenNSW/core/configyaml"
	"github.com/OpenNSW/core/database"

	"github.com/handysof/openpos/internal/db"
	"github.com/handysof/openpos/internal/logging"
	"github.com/handysof/openpos/internal/money"
)

const (
	envConfigPath                 = "OPENPOS_CONFIG"
	defaultConfigFile             = "config.yaml"
	defaultServerAddr             = ":8080"
	defaultReadTimeoutSeconds     = 10
	defaultWriteTimeoutSeconds    = 30
	defaultShutdownTimeoutSeconds = 10
	defaultCurrency               = "USD"
)

// Config holds the top-level YAML configuration for cmd/openpos.
type Config struct {
	Server          ServerConfig    `yaml:"server"`
	Database        database.Config `yaml:"database"`
	Logging         logging.Config  `yaml:"logging"`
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

// defaultConfig returns a valid Config using local SQLite and sensible defaults.
func defaultConfig() Config {
	return Config{
		Server: ServerConfig{
			Addr:                   defaultServerAddr,
			ReadTimeoutSeconds:     defaultReadTimeoutSeconds,
			WriteTimeoutSeconds:    defaultWriteTimeoutSeconds,
			ShutdownTimeoutSeconds: defaultShutdownTimeoutSeconds,
		},
		Database:        db.DefaultConfig(),
		Logging:         logging.DefaultConfig(),
		DefaultCurrency: defaultCurrency,
	}
}

// resolveAndLoadConfig loads configuration using the following precedence:
//  1. flagPath (from -config) — must exist.
//  2. OPENPOS_CONFIG environment variable — must exist.
//  3. ./config.yaml in the current working directory — loaded if present;
//     otherwise falls back to defaultConfig().
//
// It returns the loaded Config and the path used (empty when defaults were used).
func resolveAndLoadConfig(flagPath string) (Config, string, error) {
	if path := strings.TrimSpace(flagPath); path != "" {
		cfg, err := loadConfig(path)
		return cfg, path, err
	}

	if path := strings.TrimSpace(os.Getenv(envConfigPath)); path != "" {
		cfg, err := loadConfig(path)
		return cfg, path, err
	}

	if _, err := os.Stat(defaultConfigFile); err != nil {
		if os.IsNotExist(err) {
			return defaultConfig(), "", nil
		}
		return Config{}, "", fmt.Errorf("config: stat %q: %w", defaultConfigFile, err)
	}

	cfg, err := loadConfig(defaultConfigFile)
	return cfg, defaultConfigFile, err
}

// loadConfig reads a YAML configuration file, expands {{env:...}} and
// {{file:...}} placeholders via configyaml.LoadAndExpand, applies defaults to
// omitted fields, and validates the resulting Config.
func loadConfig(path string) (Config, error) {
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
	db.ApplyDefaults(&c.Database)
	c.Logging.ApplyDefaults()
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

	if err := db.ValidateConfig(c.Database); err != nil {
		return err
	}
	if err := c.Logging.Validate(); err != nil {
		return err
	}

	if _, err := money.NewCurrency(c.DefaultCurrency, 2); err != nil {
		return fmt.Errorf("invalid defaultCurrency %q: %w", c.DefaultCurrency, err)
	}

	return nil
}
