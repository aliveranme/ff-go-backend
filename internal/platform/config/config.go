// Package config 从环境变量加载并校验运行配置。
package config

import (
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

// 支持的运行环境。
const (
	EnvDev     = "dev"
	EnvStaging = "staging"
	EnvProd    = "prod"
)

const (
	defaultDataDir  = "data"
	defaultDBName   = "game.db"
	defaultHTTPAddr = ":8080"
	defaultLogLevel = "info"
	defaultShutdown = 10 * time.Second
)

// ProtocolConfig 是官方客户端协议所需的密钥与地址。
// 密钥由部署方注入，不写入仓库。
type ProtocolConfig struct {
	Enabled      bool
	BootstrapKey []byte
	BootstrapIV  []byte
	BackendHost  string
	SocketHost   string

	SessionKeyFile string
	ClientKeyFile  string
	TokenFile      string
	UUIDFile       string
}

// Config 是服务的全部运行配置。
type Config struct {
	Env             string
	HTTPAddr        string
	LogLevel        slog.Level
	ShutdownTimeout time.Duration
	DataDir         string
	DBPath          string
	Protocol        ProtocolConfig
}

// IsProduction 报告当前是否为生产环境。
func (c Config) IsProduction() bool { return c.Env == EnvProd }

// Load 读取环境变量并校验, 缺省值见 README。
func Load() (Config, error) {
	cfg := Config{
		Env:             getString("FF_ENV", EnvDev),
		HTTPAddr:        getString("FF_HTTP_ADDR", defaultHTTPAddr),
		DataDir:         getString("FF_DATA_DIR", defaultDataDir),
		ShutdownTimeout: defaultShutdown,
	}

	switch cfg.Env {
	case EnvDev, EnvStaging, EnvProd:
	default:
		return Config{}, fmt.Errorf("config: FF_ENV=%q 无效, 可选值: dev|staging|prod", cfg.Env)
	}

	rawLevel := getString("FF_LOG_LEVEL", defaultLogLevel)
	if err := cfg.LogLevel.UnmarshalText([]byte(rawLevel)); err != nil {
		return Config{}, fmt.Errorf("config: FF_LOG_LEVEL=%q 无效: %w", rawLevel, err)
	}

	if raw, ok := os.LookupEnv("FF_SHUTDOWN_TIMEOUT"); ok && raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return Config{}, fmt.Errorf("config: FF_SHUTDOWN_TIMEOUT=%q 无法解析: %w", raw, err)
		}
		if d <= 0 {
			return Config{}, fmt.Errorf("config: FF_SHUTDOWN_TIMEOUT=%q 必须大于 0", raw)
		}
		cfg.ShutdownTimeout = d
	}

	cfg.DBPath = getString("FF_DB_PATH", filepath.Join(cfg.DataDir, defaultDBName))

	protocolCfg, err := loadProtocol(cfg.DataDir)
	if err != nil {
		return Config{}, err
	}
	cfg.Protocol = protocolCfg
	return cfg, nil
}

func loadProtocol(dataDir string) (ProtocolConfig, error) {
	keyHex := getString("FF_BOOTSTRAP_KEY_HEX", "")
	ivHex := getString("FF_BOOTSTRAP_IV_HEX", "")
	if keyHex == "" && ivHex == "" {
		return ProtocolConfig{}, nil
	}
	if keyHex == "" || ivHex == "" {
		return ProtocolConfig{}, fmt.Errorf("config: FF_BOOTSTRAP_KEY_HEX 与 FF_BOOTSTRAP_IV_HEX 必须同时设置")
	}

	key, err := hex.DecodeString(keyHex)
	if err != nil || len(key) != 32 {
		return ProtocolConfig{}, fmt.Errorf("config: FF_BOOTSTRAP_KEY_HEX 必须是 32 字节 hex")
	}
	iv, err := hex.DecodeString(ivHex)
	if err != nil || len(iv) != 16 {
		return ProtocolConfig{}, fmt.Errorf("config: FF_BOOTSTRAP_IV_HEX 必须是 16 字节 hex")
	}

	return ProtocolConfig{
		Enabled:        true,
		BootstrapKey:   key,
		BootstrapIV:    iv,
		BackendHost:    getString("FF_BACKEND_HOST", "http://127.0.0.1:7901/"),
		SocketHost:     getString("FF_SOCKET_HOST", "127.0.0.1:7901"),
		SessionKeyFile: filepath.Join(dataDir, "session_key.txt"),
		ClientKeyFile:  filepath.Join(dataDir, "client_key.txt"),
		TokenFile:      filepath.Join(dataDir, "session_token.txt"),
		UUIDFile:       filepath.Join(dataDir, "private_uuid.txt"),
	}, nil
}

func getString(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
