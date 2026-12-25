package main

import (
	"context"
	"errors"
	"log/slog"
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

	serveErr := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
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
