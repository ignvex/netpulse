package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"netpulse/internal/config"
	"netpulse/internal/server"
)

const cliCapMarker = "netpulse-cli-v1"

var (
	version   = "dev"
	commit    = "none"
	buildTime = "unknown"
)

const usageText = `NetPulse — 网络与协议诊断台

用法:
  netpulse [serve]     启动 HTTP 服务（默认）
  netpulse version     打印版本信息
  netpulse help        显示帮助

环境变量:
  LISTEN_ADDR          监听地址（默认 127.0.0.1:9001）
  LOG_LEVEL            日志级别 DEBUG | INFO | WARN | ERROR（默认 WARN）
`

func main() {
	if handled, exitCode := handleCLIArgs(os.Args[1:]); handled {
		os.Exit(exitCode)
	}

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

func handleCLIArgs(args []string) (bool, int) {
	if len(args) == 0 {
		return false, 0
	}
	switch args[0] {
	case "serve":
		return false, 0
	case "version", "-v", "--version":
		fmt.Printf("netpulse %s (commit %s, built %s)\n", version, commit, buildTime)
		return true, 0
	case "help", "-h", "--help":
		fmt.Print(usageText)
		return true, 0
	default:
		fmt.Fprintf(os.Stderr, "error: unknown command %q (%s)\n\n%s", args[0], cliCapMarker, usageText)
		return true, 2
	}
}
