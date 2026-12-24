// Package config 从环境变量加载并校验运行配置。
package config

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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
	defaultHTTPAddr = "127.0.0.1:8080"
	defaultLogLevel = "info"
	defaultShutdown = 10 * time.Second
	defaultSlow     = 500 * time.Millisecond
)

// ObservabilityConfig 控制指标、trace 与慢请求日志。
type ObservabilityConfig struct {
	MetricsEnabled       bool
	SlowRequestThreshold time.Duration
}

// ProtocolConfig 是官方客户端协议所需的密钥与地址。
// 密钥优先从本地 JSON 配置读取，环境变量可覆盖。
type ProtocolConfig struct {
	Enabled        bool
	BootstrapMagic string
	BootstrapKey   []byte
	BootstrapIV    []byte
	ClientKey      []byte
	SessionKey     []byte
	PrivateUUID    string
	BackendHost    string
	SocketHost     string

	SessionKeyFile string
	ClientKeyFile  string
	TokenFile      string
	UUIDFile       string
}

// AuthConfig 是多租户鉴权配置。Mode=off 时保持旧的单机/本地行为；
// Mode=token 时 /api/v5 业务请求必须携带租户 token（或 admin token）。
type AuthConfig struct {
	Mode       string
	HeaderName string
	AdminToken string
}

// GMConfig 控制 GM/测试路由的放行策略。
//
//	test: 官方语义（非生产全放行，生产仅 uuid 含 fzjhtest）
//	all:  所有账号放行（单机/自用部署）
//	off:  全部 404
type GMConfig struct {
	Mode string
}

// PaymentConfig controls the local payment short-circuit.
//
//	short: check_pay_sign instantly grants the local catalog product
//	off:   keep the official failure envelope (no fake success)
type PaymentConfig struct {
	Mode string
}

// ReleaseConfig 是本地 APK/热更/更新闸门配置。
type ReleaseConfig struct {
	Dir         string
	BaseURL     string
	PublicKey   string
	VersionCode int64
	VersionName string
	Force       bool
}

// Config 是服务的全部运行配置。
type Config struct {
	Env             string
	HTTPAddr        string
	LogLevel        slog.Level
	ShutdownTimeout time.Duration
	DataDir         string
	DBPath          string
	SinglePlayer    bool
	Protocol        ProtocolConfig
	Auth            AuthConfig
	GM              GMConfig
	Payment         PaymentConfig
	Release         ReleaseConfig
	Observability   ObservabilityConfig
}

// IsProduction 报告当前是否为生产环境。
func (c Config) IsProduction() bool { return c.Env == EnvProd }

// IsLoopbackAddr reports whether addr listens only on loopback interfaces.
func IsLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	return isLoopbackIP(host)
}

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

	local, err := strconv.ParseBool(getString("FF_SINGLE_PLAYER", "false"))
	if err != nil {
		return Config{}, fmt.Errorf("config: invalid FF_SINGLE_PLAYER: %w", err)
	}
	if local {
		host, _, err := net.SplitHostPort(cfg.HTTPAddr)
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid FF_HTTP_ADDR: %w", err)
		}
		if !isLoopbackIP(host) {
			return Config{}, errors.New("config: FF_SINGLE_PLAYER requires FF_HTTP_ADDR on loopback")
		}
	}
	cfg.SinglePlayer = local

	protocolCfg, err := loadProtocol(cfg.DataDir)
	if err != nil {
		return Config{}, err
	}
	if local && protocolCfg.Enabled {
		backend, err := url.Parse(protocolCfg.BackendHost)
		if err != nil || backend.Scheme != "http" || backend.User != nil ||
			!isLoopbackIP(backend.Hostname()) || backend.RawQuery != "" || backend.Fragment != "" {
			return Config{}, errors.New("config: FF_SINGLE_PLAYER requires FF_BACKEND_HOST over loopback HTTP")
		}
		socket, _, err := net.SplitHostPort(protocolCfg.SocketHost)
		if err != nil || !isLoopbackIP(socket) {
			return Config{}, errors.New("config: FF_SINGLE_PLAYER requires FF_SOCKET_HOST on loopback")
		}
	}
	cfg.Protocol = protocolCfg
	cfg.Auth = AuthConfig{
		Mode:       getString("FF_AUTH_MODE", "off"),
		HeaderName: getString("FF_AUTH_HEADER", "X-FF-Token"),
		AdminToken: getString("FF_ADMIN_TOKEN", ""),
	}
	switch cfg.Auth.Mode {
	case "off", "token":
	default:
		return Config{}, fmt.Errorf("config: FF_AUTH_MODE=%q 无效, 可选值: off|token", cfg.Auth.Mode)
	}
	if cfg.Auth.Mode == "token" && cfg.Auth.AdminToken == "" {
		return Config{}, errors.New("config: FF_AUTH_MODE=token requires FF_ADMIN_TOKEN")
	}
	defaultPay := "off"
	if cfg.SinglePlayer {
		defaultPay = "short"
	}
	cfg.Payment = PaymentConfig{Mode: getString("FF_PAY_MODE", defaultPay)}
	switch cfg.Payment.Mode {
	case "short", "off":
	default:
		return Config{}, fmt.Errorf("config: FF_PAY_MODE=%q 无效, 可选值: short|off", cfg.Payment.Mode)
	}
	if cfg.Payment.Mode == "short" && !cfg.SinglePlayer {
		return Config{}, errors.New("config: FF_PAY_MODE=short requires FF_SINGLE_PLAYER=true")
	}
	cfg.GM = GMConfig{Mode: getString("FF_GM_MODE", "test")}
	switch cfg.GM.Mode {
	case "test", "all", "off":
	default:
		return Config{}, fmt.Errorf("config: FF_GM_MODE=%q 无效, 可选值: test|all|off", cfg.GM.Mode)
	}
	releaseBase := getString("FF_RELEASE_BASE_URL", protocolCfg.BackendHost)
	cfg.Release = ReleaseConfig{
		Dir:         getString("FF_RELEASE_DIR", filepath.Join(cfg.DataDir, "release")),
		BaseURL:     strings.TrimRight(releaseBase, "/"),
		PublicKey:   getString("FF_RELEASE_PUBLIC_KEY", ""),
		VersionCode: 2102,
		VersionName: "2.1.02",
		Force:       false,
	}
	if raw := getString("FF_UPDATE_VERSION_CODE", ""); raw != "" {
		code, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || code <= 0 {
			return Config{}, fmt.Errorf("config: FF_UPDATE_VERSION_CODE=%q 必须是正整数", raw)
		}
		cfg.Release.VersionCode = code
	}
	cfg.Release.VersionName = getString("FF_UPDATE_VERSION_NAME", cfg.Release.VersionName)
	force, err := strconv.ParseBool(getString("FF_UPDATE_FORCE", "false"))
	if err != nil {
		return Config{}, fmt.Errorf("config: invalid FF_UPDATE_FORCE: %w", err)
	}
	cfg.Release.Force = force
	metricsEnabled, err := strconv.ParseBool(getString("FF_METRICS_ENABLED", "true"))
	if err != nil {
		return Config{}, fmt.Errorf("config: invalid FF_METRICS_ENABLED: %w", err)
	}
	slow := defaultSlow
	if raw := getString("FF_SLOW_REQUEST_THRESHOLD", ""); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return Config{}, fmt.Errorf("config: FF_SLOW_REQUEST_THRESHOLD=%q 无法解析: %w", raw, err)
		}
		if d < 0 {
			return Config{}, fmt.Errorf("config: FF_SLOW_REQUEST_THRESHOLD=%q 不能为负", raw)
		}
		slow = d
	}
	cfg.Observability = ObservabilityConfig{
		MetricsEnabled:       metricsEnabled,
		SlowRequestThreshold: slow,
	}
	return cfg, nil
}

func isLoopbackIP(host string) bool {
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}

type protocolFile struct {
	Magic       string `json:"magic"`
	Key         string `json:"key"`
	IV          string `json:"iv"`
	ClientKey   string `json:"client_key"`
	SessionKey  string `json:"session_key"`
	PrivateUUID string `json:"private_uuid"`
	BackendHost string `json:"backend_host"`
	SocketHost  string `json:"socket_host"`
}

func loadProtocol(dataDir string) (ProtocolConfig, error) {
	fileCfg, err := readProtocolFile(getString("FF_PROTOCOL_CONFIG", filepath.Join("config", "protocol.json")))
	if err != nil {
		return ProtocolConfig{}, err
	}

	key := []byte(fileCfg.Key)
	iv := []byte(fileCfg.IV)
	if keyHex := getString("FF_BOOTSTRAP_KEY_HEX", ""); keyHex != "" || getString("FF_BOOTSTRAP_IV_HEX", "") != "" {
		ivHex := getString("FF_BOOTSTRAP_IV_HEX", "")
		if keyHex == "" || ivHex == "" {
			return ProtocolConfig{}, fmt.Errorf("config: FF_BOOTSTRAP_KEY_HEX 与 FF_BOOTSTRAP_IV_HEX 必须同时设置")
		}
		decodedKey, err := hex.DecodeString(keyHex)
		if err != nil || len(decodedKey) != 32 {
			return ProtocolConfig{}, fmt.Errorf("config: FF_BOOTSTRAP_KEY_HEX 必须是 32 字节 hex")
		}
		decodedIV, err := hex.DecodeString(ivHex)
		if err != nil || len(decodedIV) != 16 {
			return ProtocolConfig{}, fmt.Errorf("config: FF_BOOTSTRAP_IV_HEX 必须是 16 字节 hex")
		}
		key, iv = decodedKey, decodedIV
	}
	if len(key) == 0 && len(iv) == 0 {
		return ProtocolConfig{}, nil
	}
	if len(key) != 32 || len(iv) != 16 {
		return ProtocolConfig{}, fmt.Errorf("config: 协议 key/iv 必须为 32/16 字节")
	}

	magic := getString("FF_PROTOCOL_MAGIC", fileCfg.Magic)
	if magic == "" {
		magic = "JHHU02"
	}
	if len(magic) != 6 {
		return ProtocolConfig{}, fmt.Errorf("config: 协议 magic 必须为 6 字符")
	}

	clientKey := []byte(getString("FF_CLIENT_KEY", fileCfg.ClientKey))
	sessionKey := []byte(getString("FF_SESSION_KEY", fileCfg.SessionKey))
	if len(clientKey) != 0 && len(clientKey) != 32 {
		return ProtocolConfig{}, fmt.Errorf("config: client_key 必须是 32 字符")
	}
	if len(sessionKey) != 0 && len(sessionKey) != 32 {
		return ProtocolConfig{}, fmt.Errorf("config: session_key 必须是 32 字符")
	}
	privateUUID := getString("FF_PRIVATE_UUID", fileCfg.PrivateUUID)
	if privateUUID != "" && len(privateUUID) != 32 {
		return ProtocolConfig{}, fmt.Errorf("config: private_uuid 必须是 32 字符")
	}

	return ProtocolConfig{
		Enabled:        true,
		BootstrapMagic: magic,
		BootstrapKey:   key,
		BootstrapIV:    iv,
		ClientKey:      clientKey,
		SessionKey:     sessionKey,
		PrivateUUID:    privateUUID,
		BackendHost:    getString("FF_BACKEND_HOST", firstNonEmpty(fileCfg.BackendHost, "http://127.0.0.1:7901/")),
		SocketHost:     getString("FF_SOCKET_HOST", firstNonEmpty(fileCfg.SocketHost, "127.0.0.1:7901")),
		SessionKeyFile: filepath.Join(dataDir, "session_key.txt"),
		ClientKeyFile:  filepath.Join(dataDir, "client_key.txt"),
		TokenFile:      filepath.Join(dataDir, "session_token.txt"),
		UUIDFile:       filepath.Join(dataDir, "private_uuid.txt"),
	}, nil
}

func readProtocolFile(path string) (protocolFile, error) {
	var cfg protocolFile
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, fmt.Errorf("config: 读取协议配置 %s: %w", path, err)
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("config: 解析协议配置 %s: %w", path, err)
	}
	return cfg, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func getString(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
