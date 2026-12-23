package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"netpulse/internal/config"
	"netpulse/internal/server"
)

func main() {
	cfg := config.FromEnv()

	// Strictly log to stderr only (captured by systemd-journald); default level is WARN.
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: cfg.LogLevel,
	}))

	if !config.IsLoopbackBind(cfg.ListenAddr) {
		logger.Warn("LISTEN_ADDR binds to a non-loopback interface; NetPulse is designed to run behind a local Caddy loopback reverse proxy", "addr", cfg.ListenAddr)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv, err := server.Build(ctx, cfg, logger)
	if err != nil {
		logger.Error("failed to initialize NetPulse server", "err", err)
		os.Exit(1)
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("NetPulse listening", "addr", cfg.ListenAddr)
		if listenErr := srv.ListenAndServe(); listenErr != nil && !errors.Is(listenErr, http.ErrServerClosed) {
			errCh <- listenErr
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if shutdownErr := srv.Shutdown(shutdownCtx); shutdownErr != nil {
			logger.Error("graceful shutdown error", "err", shutdownErr)
		}
	case listenErr := <-errCh:
		if listenErr != nil {
			logger.Error("HTTP server terminated with error", "err", listenErr)
			os.Exit(1)
		}
	}
}
