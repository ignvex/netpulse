package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"netpulse/internal/config"
	"netpulse/internal/diag"
	"netpulse/internal/middleware"
	"netpulse/internal/ui"
)

// Build constructs the configured HTTP server with bounded timeouts, rate limiting,
// security headers, diagnostic endpoints, and embedded SPA UI.
func Build(ctx context.Context, cfg config.Config, logger *slog.Logger) (*http.Server, error) {
	uiHandler, err := ui.NewHandler()
	if err != nil {
		return nil, err
	}

	limiter := middleware.NewRateLimiter(middleware.DefaultEntryTTL)
	limiter.StartSweeper(ctx, middleware.DefaultSweepPeriod)

	diagSvc := diag.NewService(diag.DefaultMaxConcurrentProbes)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/echo", limiter.Wrap(middleware.TierFast, diagSvc.HandleEcho))
	mux.HandleFunc("GET /api/v1/ping", limiter.Wrap(middleware.TierFast, diag.HandlePing))
	mux.HandleFunc("POST /api/v1/dns", limiter.Wrap(middleware.TierHeavy, diagSvc.HandleDNS))
	mux.HandleFunc("POST /api/v1/tls-check", limiter.Wrap(middleware.TierHeavy, diagSvc.HandleTLSCheck))

	// Explicit JSON 404 for any unmatched /api/* routes (including banned speedtest paths).
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		middleware.WriteJSONError(w, http.StatusNotFound, "NOT_FOUND", "API endpoint does not exist")
	})

	// Embedded frontend static assets & SPA / custom 404 router.
	mux.Handle("/", uiHandler)

	var root http.Handler = mux
	root = middleware.WithClientMeta(root)
	root = middleware.WithSecurityHeaders(root)
	root = middleware.WithRecoverer(logger, root)

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           root,
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      8 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    8 << 10, // 8KB max request header block
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}

	return srv, nil
}
