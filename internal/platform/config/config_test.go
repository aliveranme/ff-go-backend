package config

import (
	"log/slog"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	for _, key := range []string{"FF_ENV", "FF_HTTP_ADDR", "FF_LOG_LEVEL", "FF_SHUTDOWN_TIMEOUT", "FF_DATA_DIR", "FF_DB_PATH"} {
		t.Setenv(key, "")
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Env != EnvDev {
		t.Errorf("Env = %q, want %q", cfg.Env, EnvDev)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Errorf("HTTPAddr = %q, want :8080", cfg.HTTPAddr)
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Errorf("LogLevel = %v, want info", cfg.LogLevel)
	}
	if cfg.ShutdownTimeout != 10*time.Second {
		t.Errorf("ShutdownTimeout = %v, want 10s", cfg.ShutdownTimeout)
	}
	if cfg.DataDir != "data" {
		t.Errorf("DataDir = %q, want data", cfg.DataDir)
	}
	if want := filepath.Join("data", "game.db"); cfg.DBPath != want {
		t.Errorf("DBPath = %q, want %q", cfg.DBPath, want)
	}
	if cfg.IsProduction() {
		t.Error("IsProduction() = true, want false")
	}
}

func TestLoadOverrides(t *testing.T) {
	t.Setenv("FF_ENV", EnvProd)
	t.Setenv("FF_HTTP_ADDR", "127.0.0.1:9000")
	t.Setenv("FF_LOG_LEVEL", "debug")
	t.Setenv("FF_SHUTDOWN_TIMEOUT", "3s")
	t.Setenv("FF_DATA_DIR", "saves")
	t.Setenv("FF_DB_PATH", filepath.Join("saves", "custom.db"))

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Env != EnvProd || !cfg.IsProduction() {
		t.Errorf("Env = %q, IsProduction() = %v", cfg.Env, cfg.IsProduction())
	}
	if cfg.HTTPAddr != "127.0.0.1:9000" {
		t.Errorf("HTTPAddr = %q", cfg.HTTPAddr)
	}
	if cfg.LogLevel != slog.LevelDebug {
		t.Errorf("LogLevel = %v, want debug", cfg.LogLevel)
	}
	if cfg.ShutdownTimeout != 3*time.Second {
		t.Errorf("ShutdownTimeout = %v, want 3s", cfg.ShutdownTimeout)
	}
	if cfg.DataDir != "saves" {
		t.Errorf("DataDir = %q", cfg.DataDir)
	}
	if want := filepath.Join("saves", "custom.db"); cfg.DBPath != want {
		t.Errorf("DBPath = %q, want %q", cfg.DBPath, want)
	}
}

func TestLoadInvalid(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
	}{
		{"unknown env", "FF_ENV", "production"},
		{"bad log level", "FF_LOG_LEVEL", "verbose"},
		{"bad duration", "FF_SHUTDOWN_TIMEOUT", "ten seconds"},
		{"non-positive duration", "FF_SHUTDOWN_TIMEOUT", "0s"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, key := range []string{"FF_ENV", "FF_HTTP_ADDR", "FF_LOG_LEVEL", "FF_SHUTDOWN_TIMEOUT", "FF_DATA_DIR", "FF_DB_PATH"} {
				t.Setenv(key, "")
			}
			t.Setenv(tt.key, tt.value)

			if _, err := Load(); err == nil {
				t.Fatalf("Load() = nil error, want error for %s=%q", tt.key, tt.value)
			}
		})
	}
}
