package config

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIsLoopbackAddr(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1:8080": true,
		"[::1]:8080":     true,
		"localhost:8080": true,
		":8080":          false,
		"0.0.0.0:8080":   false,
		"[::]:8080":      false,
		"bad":            false,
	}
	for addr, want := range cases {
		if got := IsLoopbackAddr(addr); got != want {
			t.Errorf("IsLoopbackAddr(%q) = %v, want %v", addr, got, want)
		}
	}
}

func TestLoadDefaults(t *testing.T) {
	for _, key := range configEnvKeys() {
		t.Setenv(key, "")
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Env != EnvDev {
		t.Errorf("Env = %q, want %q", cfg.Env, EnvDev)
	}
	if cfg.HTTPAddr != "127.0.0.1:8080" {
		t.Errorf("HTTPAddr = %q, want 127.0.0.1:8080", cfg.HTTPAddr)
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
	if cfg.Payment.Mode != "off" {
		t.Errorf("Payment.Mode = %q, want off outside single-player mode", cfg.Payment.Mode)
	}
}

func TestLoadOverrides(t *testing.T) {
	t.Setenv("FF_ENV", EnvProd)
	t.Setenv("FF_HTTP_ADDR", "127.0.0.1:9000")
	t.Setenv("FF_LOG_LEVEL", "debug")
	t.Setenv("FF_SHUTDOWN_TIMEOUT", "3s")
	t.Setenv("FF_DATA_DIR", "saves")
	t.Setenv("FF_DB_PATH", filepath.Join("saves", "custom.db"))
	t.Setenv("FF_RELEASE_PUBLIC_KEY", "config/release_ed25519.pub.pem")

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
	if cfg.Release.PublicKey != "config/release_ed25519.pub.pem" {
		t.Errorf("Release.PublicKey = %q", cfg.Release.PublicKey)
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
		{"invalid single player mode", "FF_SINGLE_PLAYER", "local"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, key := range configEnvKeys() {
				t.Setenv(key, "")
			}
			t.Setenv(tt.key, tt.value)

			if _, err := Load(); err == nil {
				t.Fatalf("Load() = nil error, want error for %s=%q", tt.key, tt.value)
			}
		})
	}
}

func TestLoadSinglePlayer(t *testing.T) {
	for _, key := range configEnvKeys() {
		t.Setenv(key, "")
	}
	t.Setenv("FF_SINGLE_PLAYER", "1")
	for _, addr := range []string{"127.0.0.1:7901", "[::1]:7901", ":7901", "0.0.0.0:7901"} {
		t.Run(addr, func(t *testing.T) {
			t.Setenv("FF_HTTP_ADDR", addr)
			cfg, err := Load()
			want := addr == "127.0.0.1:7901" || addr == "[::1]:7901"
			if want && (err != nil || !cfg.SinglePlayer) {
				t.Fatalf("loopback single player config: enabled=%t, error=%v", cfg.SinglePlayer, err)
			}
			if !want && err == nil {
				t.Fatalf("allowed a non-loopback address %q", addr)
			}
		})
	}
}

func TestLoadSinglePlayerHosts(t *testing.T) {
	for _, key := range configEnvKeys() {
		t.Setenv(key, "")
	}
	t.Setenv("FF_PROTOCOL_CONFIG", filepath.Join(t.TempDir(), "protocol.json"))
	t.Setenv("FF_BOOTSTRAP_KEY_HEX", strings.Repeat("00", 32))
	t.Setenv("FF_BOOTSTRAP_IV_HEX", strings.Repeat("00", 16))
	t.Setenv("FF_HTTP_ADDR", "127.0.0.1:7902")
	t.Setenv("FF_SINGLE_PLAYER", "1")
	for _, tc := range []struct {
		backend string
		socket  string
		wantErr bool
	}{
		{"http://127.0.0.1:7901/", "127.0.0.1:7901", false},
		{"http://[::1]:7901/", "[::1]:7901", false},
		{"http://192.0.2.1/", "127.0.0.1:7901", true},
		{"http://127.0.0.1:7901/", "192.0.2.1:7901", true},
	} {
		t.Run(tc.backend+tc.socket, func(t *testing.T) {
			t.Setenv("FF_BACKEND_HOST", tc.backend)
			t.Setenv("FF_SOCKET_HOST", tc.socket)
			if _, err := Load(); (err != nil) != tc.wantErr {
				t.Fatalf("Load() = %v, want error %t", err, tc.wantErr)
			}
		})
	}
}

func TestLoadPaymentAndAuthGuards(t *testing.T) {
	for _, key := range configEnvKeys() {
		t.Setenv(key, "")
	}
	t.Setenv("FF_PAY_MODE", "short")
	if _, err := Load(); err == nil {
		t.Fatal("payment short-circuit without FF_SINGLE_PLAYER was accepted")
	}
	t.Setenv("FF_SINGLE_PLAYER", "1")
	t.Setenv("FF_HTTP_ADDR", "127.0.0.1:7901")
	t.Setenv("FF_BACKEND_HOST", "http://127.0.0.1:7901/")
	t.Setenv("FF_SOCKET_HOST", "127.0.0.1:7901")
	cfg, err := Load()
	if err != nil || cfg.Payment.Mode != "short" {
		t.Fatalf("single-player payment config: mode=%q err=%v", cfg.Payment.Mode, err)
	}

	t.Setenv("FF_AUTH_MODE", "token")
	t.Setenv("FF_ADMIN_TOKEN", "")
	if _, err := Load(); err == nil {
		t.Fatal("token auth without FF_ADMIN_TOKEN was accepted")
	}
	t.Setenv("FF_ADMIN_TOKEN", "admin-secret")
	if _, err := Load(); err != nil {
		t.Fatalf("token auth with admin token: %v", err)
	}
}

func configEnvKeys() []string {
	return []string{
		"FF_ENV", "FF_HTTP_ADDR", "FF_LOG_LEVEL", "FF_SHUTDOWN_TIMEOUT",
		"FF_DATA_DIR", "FF_DB_PATH", "FF_BOOTSTRAP_KEY_HEX", "FF_BOOTSTRAP_IV_HEX",
		"FF_BACKEND_HOST", "FF_SOCKET_HOST", "FF_SINGLE_PLAYER",
		"FF_AUTH_MODE", "FF_AUTH_HEADER", "FF_ADMIN_TOKEN", "FF_GM_MODE", "FF_PAY_MODE",
		"FF_RELEASE_DIR", "FF_RELEASE_BASE_URL", "FF_RELEASE_PUBLIC_KEY", "FF_UPDATE_VERSION_CODE",
		"FF_UPDATE_VERSION_NAME", "FF_UPDATE_FORCE",
		"FF_METRICS_ENABLED", "FF_SLOW_REQUEST_THRESHOLD",
	}
}

func TestLoadObservabilityConfig(t *testing.T) {
	for _, key := range configEnvKeys() {
		t.Setenv(key, "")
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !cfg.Observability.MetricsEnabled || cfg.Observability.SlowRequestThreshold != 500*time.Millisecond {
		t.Fatalf("default observability = %+v", cfg.Observability)
	}

	t.Setenv("FF_METRICS_ENABLED", "false")
	t.Setenv("FF_SLOW_REQUEST_THRESHOLD", "2s")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Observability.MetricsEnabled || cfg.Observability.SlowRequestThreshold != 2*time.Second {
		t.Fatalf("overridden observability = %+v", cfg.Observability)
	}
	t.Setenv("FF_SLOW_REQUEST_THRESHOLD", "-1s")
	t.Setenv("FF_METRICS_ENABLED", "true")
	if _, err := Load(); err == nil {
		t.Fatal("negative slow threshold was accepted")
	}
}

func TestLoadProtocolConfig(t *testing.T) {
	key := strings.Repeat("ab", 32)
	iv := strings.Repeat("cd", 16)
	t.Setenv("FF_BOOTSTRAP_KEY_HEX", key)
	t.Setenv("FF_BOOTSTRAP_IV_HEX", iv)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !cfg.Protocol.Enabled {
		t.Fatal("Protocol.Enabled = false, want true")
	}
	if len(cfg.Protocol.BootstrapKey) != 32 || len(cfg.Protocol.BootstrapIV) != 16 {
		t.Fatalf("unexpected key/iv lengths: %d/%d", len(cfg.Protocol.BootstrapKey), len(cfg.Protocol.BootstrapIV))
	}
	if cfg.Protocol.BackendHost != "http://127.0.0.1:7901/" {
		t.Errorf("BackendHost = %q", cfg.Protocol.BackendHost)
	}
	if cfg.Protocol.SessionKeyFile == "" {
		t.Error("SessionKeyFile is empty")
	}
}

func TestLoadProtocolRejectsPartialKey(t *testing.T) {
	t.Setenv("FF_BOOTSTRAP_KEY_HEX", strings.Repeat("ab", 32))
	if _, err := Load(); err == nil {
		t.Fatal("Load() = nil error, want error for partial protocol config")
	}
}

func TestLoadProtocolFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "protocol.json")
	content := `{
		"magic": "MJJH01",
		"key": "0123456789abcdef0123456789abcdef",
		"iv": "0123456789abcdef",
		"client_key": "abcdef0123456789abcdef0123456789",
		"session_key": "fedcba9876543210fedcba9876543210",
		"private_uuid": "00112233445566778899aabbccddeeff",
		"backend_host": "https://api.aliveranme.io/",
		"socket_host": "socket.aliveranme.io:9529"
	}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"FF_PROTOCOL_MAGIC", "FF_BOOTSTRAP_KEY_HEX", "FF_BOOTSTRAP_IV_HEX", "FF_CLIENT_KEY", "FF_SESSION_KEY", "FF_PRIVATE_UUID", "FF_BACKEND_HOST", "FF_SOCKET_HOST"} {
		t.Setenv(key, "")
	}
	t.Setenv("FF_PROTOCOL_CONFIG", path)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !cfg.Protocol.Enabled || cfg.Protocol.BootstrapMagic != "MJJH01" {
		t.Fatalf("protocol = %+v", cfg.Protocol)
	}
	if string(cfg.Protocol.BootstrapKey) != "0123456789abcdef0123456789abcdef" || string(cfg.Protocol.BootstrapIV) != "0123456789abcdef" {
		t.Fatalf("key/iv mismatch")
	}
	if cfg.Protocol.BackendHost != "https://api.aliveranme.io/" || cfg.Protocol.SocketHost != "socket.aliveranme.io:9529" {
		t.Fatalf("hosts = %q %q", cfg.Protocol.BackendHost, cfg.Protocol.SocketHost)
	}
	if string(cfg.Protocol.ClientKey) != "abcdef0123456789abcdef0123456789" || string(cfg.Protocol.SessionKey) != "fedcba9876543210fedcba9876543210" {
		t.Fatalf("static keys mismatch")
	}
	if cfg.Protocol.PrivateUUID != "00112233445566778899aabbccddeeff" {
		t.Fatalf("uuid = %q", cfg.Protocol.PrivateUUID)
	}
}

func TestRepositoryProtocolConfig(t *testing.T) {
	path := filepath.Join("..", "..", "..", "config", "protocol.json")
	for _, key := range []string{"FF_PROTOCOL_MAGIC", "FF_BOOTSTRAP_KEY_HEX", "FF_BOOTSTRAP_IV_HEX", "FF_CLIENT_KEY", "FF_SESSION_KEY", "FF_PRIVATE_UUID", "FF_BACKEND_HOST", "FF_SOCKET_HOST"} {
		t.Setenv(key, "")
	}
	t.Setenv("FF_PROTOCOL_CONFIG", path)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !cfg.Protocol.Enabled {
		t.Fatal("repository config must enable protocol")
	}
	if len(cfg.Protocol.BootstrapKey) != 32 || len(cfg.Protocol.BootstrapIV) != 16 || len(cfg.Protocol.ClientKey) != 32 || len(cfg.Protocol.SessionKey) != 32 {
		t.Fatalf("invalid key material: key=%d iv=%d client=%d session=%d",
			len(cfg.Protocol.BootstrapKey), len(cfg.Protocol.BootstrapIV), len(cfg.Protocol.ClientKey), len(cfg.Protocol.SessionKey))
	}
}
