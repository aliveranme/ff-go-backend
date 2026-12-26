package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"syscall"
	"time"

	"aliveranme.io/ff-go-backend/internal/app"
	"aliveranme.io/ff-go-backend/internal/platform/config"
	"aliveranme.io/ff-go-backend/internal/platform/logging"
	"aliveranme.io/ff-go-backend/internal/version"
)

func main() {
	// The single-player Android build runs under arm64 translation on some
	// x86 emulators (Houdini), where concurrent mark can hit the runtime
	// casfrom_Gscanstatus bug. A single local player does not need cyclic GC;
	// keep the service alive until the process exits.
	if runtime.GOOS == "android" {
		debug.SetGCPercent(-1)
	}
	if err := run(); err != nil {
		slog.Error("服务退出", "err", err)
		os.Exit(1)
	}
}

func run() (err error) {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	log := logging.New(cfg.Env, cfg.LogLevel)
	slog.SetDefault(log)
	if cfg.Auth.Mode == "off" && !config.IsLoopbackAddr(cfg.HTTPAddr) {
		log.Warn("auth is disabled on a non-loopback listen address; /api/v5 accepts unauthenticated uuid headers",
			"addr", cfg.HTTPAddr, "hint", "set FF_AUTH_MODE=token or bind to 127.0.0.1")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	application, err := app.New(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := application.Close(); cerr != nil {
			err = errors.Join(err, cerr)
		}
	}()

	info := version.Get()
	log.Info("starting server",
		"env", cfg.Env,
		"addr", cfg.HTTPAddr,
		"db", cfg.DBPath,
		"version", info.Version,
		"commit", info.Commit,
		"content_version", info.ContentVersion,
		"content_digest", info.ContentDigest,
		"go", info.GoVersion,
	)

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           application.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// 升级覆盖时旧进程可能尚未释放端口: 启动时每 250ms 重试一次, 最多 20 次
	// (5 秒), 避免一次 bind 失败就永久退出造成「初始化失败，请检查网络」。
	ln, err := listenWithRetry(ctx, "tcp", cfg.HTTPAddr, 20, 250*time.Millisecond, log)
	if err != nil {
		return fmt.Errorf("listen %s: %w", cfg.HTTPAddr, err)
	}
	serveErr := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
			return
		}
		serveErr <- nil
	}()

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
		log.Info("收到退出信号, 开始优雅关闭", "timeout", cfg.ShutdownTimeout)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	return <-serveErr
}

// listenWithRetry 在端口暂被旧进程占用时按固定间隔重试，最多 attempts 次。
// 调用方取消 ctx 时立即停止等待并返回 ctx 错误。
func listenWithRetry(ctx context.Context, network, addr string, attempts int, interval time.Duration, log *slog.Logger) (net.Listener, error) {
	if attempts < 0 {
		attempts = 0
	}
	var lastErr error
	for attempt := 0; attempt <= attempts; attempt++ {
		ln, err := net.Listen(network, addr)
		if err == nil {
			if attempt > 0 && log != nil {
				log.Info("listener bound after retry", "addr", addr, "attempt", attempt)
			}
			return ln, nil
		}
		lastErr = err
		if attempt == attempts {
			break
		}
		if log != nil {
			log.Warn("listen failed, retrying", "addr", addr, "attempt", attempt+1, "err", err)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(interval):
		}
	}
	return nil, lastErr
}
