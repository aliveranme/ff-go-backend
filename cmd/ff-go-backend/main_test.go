package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"testing"
	"time"
)

func TestListenWithRetryWaitsForPortRelease(t *testing.T) {
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	addr := held.Addr().String()
	go func() {
		time.Sleep(30 * time.Millisecond)
		_ = held.Close()
	}()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ln, err := listenWithRetry(t.Context(), "tcp", addr, 20, 10*time.Millisecond, log)
	if err != nil {
		t.Fatalf("listenWithRetry: %v", err)
	}
	defer ln.Close()
}

func TestListenWithRetryGivesUpAndHonorsCancel(t *testing.T) {
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	defer held.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if _, err := listenWithRetry(t.Context(), "tcp", held.Addr().String(), 2, time.Millisecond, log); err == nil {
		t.Fatal("listenWithRetry succeeded on a held port")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if _, err := listenWithRetry(ctx, "tcp", held.Addr().String(), 20, time.Second, log); err == nil {
		t.Fatal("listenWithRetry succeeded after cancel")
	}
	if elapsed := time.Since(start); elapsed > 300*time.Millisecond {
		t.Fatalf("cancelled retry took %v, want immediate stop", elapsed)
	}
}
