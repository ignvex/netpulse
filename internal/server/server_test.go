package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"netpulse/internal/config"
	"netpulse/internal/diag"
)

func newTestHandler(t *testing.T) http.Handler {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
	srv, err := Build(context.Background(), config.Config{
		ListenAddr: config.DefaultListenAddr,
		LogLevel:   slog.LevelWarn,
	}, logger)
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	return srv.Handler
}

func TestPingUnder64BytesAndNoStore(t *testing.T) {
	h := newTestHandler(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ping", nil)
	req.RemoteAddr = "127.0.0.1:41000"
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("expected Cache-Control: no-store, got %q", cc)
	}
	bodyLen := rec.Body.Len()
	if bodyLen == 0 || bodyLen >= 64 {
		t.Fatalf("expected ping body < 64 bytes, got %d bytes: %q", bodyLen, rec.Body.String())
	}

	var parsed struct {
		TS int64 `json:"ts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil || parsed.TS <= 0 {
		t.Fatalf("invalid ping json %q: %v", rec.Body.String(), err)
	}
}

func TestEchoViaTrustedCaddyAndSecurityHeaders(t *testing.T) {
	h := newTestHandler(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/echo", nil)
	req.RemoteAddr = "127.0.0.1:50123"
	req.Header.Set("X-Forwarded-For", "10.0.0.1, 2606:4700:4700::1111")
	req.Header.Set("X-Client-Port", "55432")
	req.Header.Set("X-HTTP-Proto", "HTTP/2.0")
	req.Header.Set("X-TLS-Version", "TLSv1.3")
	req.Header.Set("X-TLS-Cipher", "TLS_AES_256_GCM_SHA384")
	req.Header.Set("User-Agent", "NetPulse-Test/1.0")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if rec.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("missing Content-Security-Policy header")
	}

	var echo diag.EchoResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &echo); err != nil {
		t.Fatalf("decode echo failed: %v", err)
	}
	if !echo.OK || echo.IP != "2606:4700:4700::1111" || echo.IPFamily != "IPv6" {
		t.Fatalf("unexpected echo IP result: %+v", echo)
	}
	if echo.TLSVersion != "TLSv1.3" || echo.HTTPProto != "HTTP/2.0" || echo.ClientPort != "55432" {
		t.Fatalf("unexpected proxied TLS/HTTP metadata: %+v", echo)
	}
}

func TestTLSCheckBlocksDisallowedPortsAndInternalHosts(t *testing.T) {
	h := newTestHandler(t)

	// Disallowed port 22 -> 400 DISALLOWED_PORT
	portReq := httptest.NewRequest(http.MethodPost, "/api/v1/tls-check", bytes.NewBufferString(`{"host":"example.com","port":22}`))
	portReq.RemoteAddr = "127.0.0.1:42001"
	portReq.Header.Set("X-Forwarded-For", "198.51.100.10")
	portReq.Header.Set("Content-Type", "application/json")
	portRec := httptest.NewRecorder()
	h.ServeHTTP(portRec, portReq)
	if portRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for port 22, got %d: %s", portRec.Code, portRec.Body.String())
	}

	// Internal host localhost / IP literal -> 400 INVALID_HOST
	ipReq := httptest.NewRequest(http.MethodPost, "/api/v1/tls-check", bytes.NewBufferString(`{"host":"127.0.0.1","port":443}`))
	ipReq.RemoteAddr = "127.0.0.1:42002"
	ipReq.Header.Set("X-Forwarded-For", "198.51.100.11")
	ipReq.Header.Set("Content-Type", "application/json")
	ipRec := httptest.NewRecorder()
	h.ServeHTTP(ipRec, ipReq)
	if ipRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for raw IP host, got %d: %s", ipRec.Code, ipRec.Body.String())
	}
}

func TestDNSValidationAndHeavyRateLimit(t *testing.T) {
	h := newTestHandler(t)

	// 4 consecutive invalid-resolver requests from same IP: first 3 hit handler (400), 4th hits 429 rate limit!
	for i := 1; i <= 4; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/dns", bytes.NewBufferString(`{"domain":"example.com","type":"A","resolver":"9.9.9.9"}`))
		req.RemoteAddr = "127.0.0.1:43000"
		req.Header.Set("X-Forwarded-For", "203.0.113.200")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if i <= 3 && rec.Code != http.StatusBadRequest {
			t.Fatalf("call #%d expected 400, got %d", i, rec.Code)
		}
		if i == 4 && rec.Code != http.StatusTooManyRequests {
			t.Fatalf("call #4 expected 429 rate limit, got %d", rec.Code)
		}
	}
}

func TestSPARoutesAndCustom404Status(t *testing.T) {
	h := newTestHandler(t)

	// Known route "/" -> 200 OK HTML
	okReq := httptest.NewRequest(http.MethodGet, "/", nil)
	okRec := httptest.NewRecorder()
	h.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /, got %d", okRec.Code)
	}

	// Unknown UI route -> genuine 404 HTML shell
	notFoundReq := httptest.NewRequest(http.MethodGet, "/does-not-exist", nil)
	notFoundRec := httptest.NewRecorder()
	h.ServeHTTP(notFoundRec, notFoundReq)
	if notFoundRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on unknown UI path, got %d", notFoundRec.Code)
	}

	// Unknown API route (e.g. speedtest) -> 404 JSON
	api404Req := httptest.NewRequest(http.MethodGet, "/api/v1/speedtest", nil)
	api404Rec := httptest.NewRecorder()
	h.ServeHTTP(api404Rec, api404Req)
	if api404Rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on /api/v1/speedtest, got %d", api404Rec.Code)
	}
}
