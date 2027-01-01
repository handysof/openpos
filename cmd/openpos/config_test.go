package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OpenNSW/core/database"
)

func TestDefaultConfig(t *testing.T) {
	cfg := defaultConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("defaultConfig() should be valid, got: %v", err)
	}
	if cfg.Server.Addr != ":8080" {
		t.Errorf("Server.Addr = %q, want :8080", cfg.Server.Addr)
	}
	if cfg.Database.Driver != database.SQLite {
		t.Errorf("Database.Driver = %q, want %q", cfg.Database.Driver, database.SQLite)
	}
	if cfg.Database.SQLite == nil || cfg.Database.SQLite.Path != "openpos.db" {
		t.Errorf("Database.SQLite = %+v, want path openpos.db", cfg.Database.SQLite)
	}
	if cfg.Logging.Level != "info" || cfg.Logging.Format != "text" {
		t.Errorf("Logging = %+v, want info/text", cfg.Logging)
	}
	if cfg.DefaultCurrency != "USD" {
		t.Errorf("DefaultCurrency = %q, want USD", cfg.DefaultCurrency)
	}
}

func TestLoadConfigAppliesDefaultsOnEmptyYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatalf("loadConfig() unexpected error: %v", err)
	}
	if cfg.Server.Addr != ":8080" {
		t.Errorf("Server.Addr = %q, want :8080", cfg.Server.Addr)
	}
	if cfg.Server.ReadTimeout() != 10*time.Second {
		t.Errorf("ReadTimeout = %v, want 10s", cfg.Server.ReadTimeout())
	}
	if cfg.Database.Driver != database.SQLite {
		t.Errorf("Database.Driver = %q, want sqlite", cfg.Database.Driver)
	}
	if cfg.DefaultCurrency != "USD" {
		t.Errorf("DefaultCurrency = %q, want USD", cfg.DefaultCurrency)
	}
}

func TestLoadConfigExpandsEnvAndFileSecrets(t *testing.T) {
	dir := t.TempDir()
	secretPath := filepath.Join(dir, "db_password")
	if err := os.WriteFile(secretPath, []byte("s3cr3t-from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("TEST_OPENPOS_HOST", "db.internal")
	t.Setenv("TEST_OPENPOS_CURRENCY", "lkr")

	yamlContent := `
server:
  addr: "127.0.0.1:9090"
  readTimeoutSeconds: 15
  writeTimeoutSeconds: 45
  shutdownTimeoutSeconds: 5
logging:
  level: "DEBUG"
  format: "JSON"
defaultCurrency: "{{env:TEST_OPENPOS_CURRENCY}}"
database:
  driver: postgres
  postgres:
    host: "{{env:TEST_OPENPOS_HOST}}"
    port: 5432
    user: "openpos"
    password: "{{file:` + secretPath + `}}"
    name: "openpos_prod"
    sslMode: "require"
    pool:
      maxOpenConns: 20
      maxIdleConns: 5
      maxConnLifetimeSeconds: 300
`
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte(yamlContent), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := loadConfig(cfgPath)
	if err != nil {
		t.Fatalf("loadConfig() unexpected error: %v", err)
	}

	if cfg.Server.Addr != "127.0.0.1:9090" {
		t.Errorf("Server.Addr = %q, want 127.0.0.1:9090", cfg.Server.Addr)
	}
	if cfg.Server.ReadTimeout() != 15*time.Second {
		t.Errorf("ReadTimeout = %v, want 15s", cfg.Server.ReadTimeout())
	}
	if cfg.Server.WriteTimeout() != 45*time.Second {
		t.Errorf("WriteTimeout = %v, want 45s", cfg.Server.WriteTimeout())
	}
	if cfg.Server.ShutdownTimeout() != 5*time.Second {
		t.Errorf("ShutdownTimeout = %v, want 5s", cfg.Server.ShutdownTimeout())
	}
	if cfg.Logging.Level != "debug" || cfg.Logging.Format != "json" {
		t.Errorf("Logging = %+v, want debug/json", cfg.Logging)
	}
	if cfg.DefaultCurrency != "LKR" {
		t.Errorf("DefaultCurrency = %q, want LKR", cfg.DefaultCurrency)
	}
	if cfg.Database.Driver != database.Postgres {
		t.Fatalf("Database.Driver = %q, want postgres", cfg.Database.Driver)
	}
	if cfg.Database.Postgres == nil {
		t.Fatal("Database.Postgres is nil")
	}
	if cfg.Database.Postgres.Host != "db.internal" {
		t.Errorf("Postgres.Host = %q, want db.internal", cfg.Database.Postgres.Host)
	}
	if cfg.Database.Postgres.Password != "s3cr3t-from-file" {
		t.Errorf("Postgres.Password = %q, want s3cr3t-from-file", cfg.Database.Postgres.Password)
	}
	if cfg.Database.SQLite != nil {
		t.Errorf("Database.SQLite = %+v, want nil when driver is postgres", cfg.Database.SQLite)
	}
}

func TestLoadExampleConfig(t *testing.T) {
	cfg, err := loadConfig(filepath.Join("..", "..", "config.example.yaml"))
	if err != nil {
		t.Fatalf("loadConfig(config.example.yaml) unexpected error: %v", err)
	}
	if cfg.Database.Driver != database.SQLite {
		t.Errorf("example Database.Driver = %q, want sqlite", cfg.Database.Driver)
	}
}

func TestLoadConfigValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		yaml string
	}{
		{
			name: "unsupported driver mysql",
			yaml: "database:\n  driver: mysql\n  mysql:\n    host: localhost\n    user: u\n    password: p\n    name: n\n",
		},
		{
			name: "missing postgres block",
			yaml: "database:\n  driver: postgres\n",
		},
		{
			name: "invalid log level",
			yaml: "logging:\n  level: verbose\n",
		},
		{
			name: "invalid log format",
			yaml: "logging:\n  format: xml\n",
		},
		{
			name: "invalid currency",
			yaml: "defaultCurrency: US\n",
		},
		{
			name: "negative read timeout",
			yaml: "server:\n  readTimeoutSeconds: -1\n",
		},
		{
			name: "missing env var",
			yaml: "defaultCurrency: \"{{env:OPENPOS_NONEXISTENT_ENV_VAR_XYZ}}\"\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(tc.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := loadConfig(path); err == nil {
				t.Fatalf("loadConfig() succeeded, want error for %s", tc.name)
			}
		})
	}
}
