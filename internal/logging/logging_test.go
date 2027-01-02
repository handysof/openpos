package logging_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/handysof/openpos/internal/logging"
)

func TestDefaultConfig(t *testing.T) {
	cfg := logging.DefaultConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("DefaultConfig() should be valid, got: %v", err)
	}
	if cfg.Level != "info" || cfg.Format != "text" {
		t.Errorf("DefaultConfig() = %+v, want info/text", cfg)
	}
}

func TestNewLoggerFormatsAndFiltering(t *testing.T) {
	var buf bytes.Buffer
	logger, err := logging.NewLogger(logging.Config{Level: "WARN", Format: "JSON"}, &buf)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}

	logger.Info("ignored info message")
	logger.Warn("kept warn message", "code", 42)

	output := strings.TrimSpace(buf.String())
	if strings.Contains(output, "ignored") {
		t.Errorf("expected info message to be filtered out, got: %s", output)
	}

	var parsed map[string]any
	if err := json.Unmarshal([]byte(output), &parsed); err != nil {
		t.Fatalf("expected valid JSON log line, got %q: %v", output, err)
	}
	if parsed["msg"] != "kept warn message" {
		t.Errorf("parsed msg = %v, want kept warn message", parsed["msg"])
	}
}

func TestConfigValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		cfg  logging.Config
	}{
		{name: "invalid level", cfg: logging.Config{Level: "verbose", Format: "text"}},
		{name: "invalid format", cfg: logging.Config{Level: "info", Format: "xml"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.cfg.Validate(); err == nil {
				t.Fatalf("Validate() succeeded for %s, want error", tc.name)
			}
		})
	}
}
