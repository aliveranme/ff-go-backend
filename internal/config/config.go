// Package config 从环境变量加载运行配置。
package config

import (
	"fmt"
	"log/slog"
	"os"
	"time"
)

// 支持的运行环境。
const (
	EnvDev     = "dev"
	EnvStaging = "staging"
	EnvProd    = "prod"
)

// Config 是服务的全部运行配置。
type Config struct {
	Env             string
	HTTPAddr        string
	LogLevel        slog.Level
	ShutdownTimeout time.Duration
}

// IsProduction 报告当前是否为生产环境。
func (c Config) IsProduction() bool { return c.Env == EnvProd }

// Load 读取环境变量并校验, 缺省值见 README。
func Load() (Config, error) {
	cfg := Config{
		Env:             getString("FF_ENV", EnvDev),
		HTTPAddr:        getString("FF_HTTP_ADDR", ":8080"),
		ShutdownTimeout: 10 * time.Second,
	}

	switch cfg.Env {
	case EnvDev, EnvStaging, EnvProd:
	default:
		return Config{}, fmt.Errorf("config: FF_ENV=%q 无效, 可选值: dev|staging|prod", cfg.Env)
	}

	rawLevel := getString("FF_LOG_LEVEL", "info")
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

	return cfg, nil
}

func getString(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
