package logging

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
)

const (
	defaultLevel  = "info"
	defaultFormat = "text"
)

// Config holds structured logging configuration.
type Config struct {
	Level  string `yaml:"level"`
	Format string `yaml:"format"`
}

// DefaultConfig returns sensible default logging settings.
func DefaultConfig() Config {
	return Config{
		Level:  defaultLevel,
		Format: defaultFormat,
	}
}

// ApplyDefaults normalizes and fills omitted fields with defaults.
func (c *Config) ApplyDefaults() {
	if strings.TrimSpace(c.Level) == "" {
		c.Level = defaultLevel
	} else {
		c.Level = strings.ToLower(strings.TrimSpace(c.Level))
	}
	if strings.TrimSpace(c.Format) == "" {
		c.Format = defaultFormat
	} else {
		c.Format = strings.ToLower(strings.TrimSpace(c.Format))
	}
}

// Validate checks that level and format are supported values.
func (c Config) Validate() error {
	if _, err := parseLevel(c.Level); err != nil {
		return err
	}
	switch c.Format {
	case "text", "json":
	default:
		return fmt.Errorf("logging: invalid format %q (expected text or json)", c.Format)
	}
	return nil
}

// NewLogger constructs a *slog.Logger writing to w according to cfg.
func NewLogger(cfg Config, w io.Writer) (*slog.Logger, error) {
	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	level, _ := parseLevel(cfg.Level)
	opts := &slog.HandlerOptions{Level: level}

	var handler slog.Handler
	switch cfg.Format {
	case "json":
		handler = slog.NewJSONHandler(w, opts)
	default:
		handler = slog.NewTextHandler(w, opts)
	}
	return slog.New(handler), nil
}

// Configure builds a logger writing to os.Stderr and installs it as slog's default.
func Configure(cfg Config) (*slog.Logger, error) {
	logger, err := NewLogger(cfg, os.Stderr)
	if err != nil {
		return nil, err
	}
	slog.SetDefault(logger)
	return logger, nil
}

func parseLevel(raw string) (slog.Level, error) {
	switch raw {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("logging: invalid level %q (expected debug, info, warn, or error)", raw)
	}
}
