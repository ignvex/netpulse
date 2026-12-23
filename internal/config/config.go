package config

import (
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strings"
)

const DefaultListenAddr = "127.0.0.1:9001"

// Config holds immutable runtime settings loaded from environment variables.
type Config struct {
	ListenAddr string
	LogLevel   slog.Level
}

// FromEnv loads service configuration from environment variables with safe defaults.
func FromEnv() Config {
	addr := strings.TrimSpace(os.Getenv("LISTEN_ADDR"))
	if addr == "" {
		addr = DefaultListenAddr
	}

	return Config{
		ListenAddr: addr,
		LogLevel:   parseLogLevel(os.Getenv("LOG_LEVEL")),
	}
}

// IsLoopbackBind reports whether addr binds strictly to a loopback interface.
func IsLoopbackBind(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return ip.Unmap().IsLoopback()
}

func parseLogLevel(raw string) slog.Level {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "DEBUG":
		return slog.LevelDebug
	case "INFO":
		return slog.LevelInfo
	case "ERROR":
		return slog.LevelError
	default:
		return slog.LevelWarn
	}
}
