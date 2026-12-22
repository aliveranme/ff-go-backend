// Package logging 按运行环境构造 slog.Logger。
package logging

import (
	"log/slog"
	"os"

	"github.com/aliveranme/ff-go-backend/internal/platform/config"
)

// New 返回带级别的结构化日志器: 生产环境输出 JSON, 其余环境输出文本并附带源码位置。
func New(env string, level slog.Level) *slog.Logger {
	opts := &slog.HandlerOptions{
		Level:     level,
		AddSource: env != config.EnvProd,
	}

	var handler slog.Handler
	if env == config.EnvProd {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		handler = slog.NewTextHandler(os.Stdout, opts)
	}
	return slog.New(handler)
}
