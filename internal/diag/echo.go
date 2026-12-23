package diag

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"time"

	"netpulse/internal/middleware"
	"netpulse/internal/netguard"
)

const (
	ptrLookupTimeout = 1500 * time.Millisecond
	maxPTREntries    = 8
	maxEchoHeaders   = 64
	maxHeaderValLen  = 1024
)

// HeaderEntry represents a single canonicalized HTTP request header pair.
type HeaderEntry struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// EchoResponse returns the visitor's connection fingerprint and normalized request headers.
type EchoResponse struct {
	OK            bool          `json:"ok"`
	IP            string        `json:"ip"`
	IPFamily      string        `json:"ip_family"`
	ClientPort    string        `json:"client_port"`
	PTR           []string      `json:"ptr"`
	PTRStatus     string        `json:"ptr_status"`
	PTRDurationMs float64       `json:"ptr_duration_ms"`
	HTTPProto     string        `json:"http_proto"`
	TLSVersion    string        `json:"tls_version"`
	TLSCipher     string        `json:"tls_cipher"`
	UserAgent     string        `json:"user_agent"`
	Headers       []HeaderEntry `json:"headers"`
	ServerTimeUTC string        `json:"server_time_utc"`
}

// HandleEcho serves GET /api/v1/echo.
func (s *Service) HandleEcho(w http.ResponseWriter, r *http.Request) {
	meta := middleware.GetClientMeta(r)
	ip := meta.IP.Unmap()

	family := "IPv4"
	if ip.Is6() {
		family = "IPv6"
	}

	ptrRecords, ptrStatus, ptrMs := s.lookupPTRSafe(r.Context(), ip)

	resp := EchoResponse{
		OK:            true,
		IP:            ip.String(),
		IPFamily:      family,
		ClientPort:    meta.Port,
		PTR:           ptrRecords,
		PTRStatus:     ptrStatus,
		PTRDurationMs: ptrMs,
		HTTPProto:     meta.HTTPProto,
		TLSVersion:    meta.TLSVersion,
		TLSCipher:     meta.TLSCipher,
		UserAgent:     truncateASCII(r.UserAgent(), maxHeaderValLen),
		Headers:       normalizeHeaders(r.Header),
		ServerTimeUTC: time.Now().UTC().Format(time.RFC3339),
	}

	middleware.WriteJSON(w, http.StatusOK, resp)
}

func (s *Service) lookupPTRSafe(parent context.Context, ip netip.Addr) ([]string, string, float64) {
	if err := netguard.ValidatePublicUnicastIP(ip); err != nil {
		return []string{}, "skipped_non_public", 0
	}
	if !s.gate.TryAcquire() {
		return []string{}, "skipped_busy", 0
	}
	defer s.gate.Release()

	ctx, cancel := context.WithTimeout(parent, ptrLookupTimeout)
	defer cancel()

	start := time.Now()
	names, err := s.systemResolver.LookupAddr(ctx, ip.String())
	elapsedMs := roundMs(time.Since(start))

	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return []string{}, "timeout", elapsedMs
		}
		return []string{}, "no_record", elapsedMs
	}

	out := make([]string, 0, min(len(names), maxPTREntries))
	for _, raw := range names {
		cleaned := strings.TrimSuffix(strings.TrimSpace(raw), ".")
		if cleaned == "" {
			continue
		}
		out = append(out, truncateASCII(cleaned, netguard.MaxDomainLength))
		if len(out) >= maxPTREntries {
			break
		}
	}

	if len(out) == 0 {
		return []string{}, "no_record", elapsedMs
	}
	return out, "resolved", elapsedMs
}

func normalizeHeaders(h http.Header) []HeaderEntry {
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	if len(keys) > maxEchoHeaders {
		keys = keys[:maxEchoHeaders]
	}

	entries := make([]HeaderEntry, 0, len(keys))
	for _, k := range keys {
		canonical := http.CanonicalHeaderKey(k)
		joined := strings.Join(h.Values(k), ", ")
		entries = append(entries, HeaderEntry{
			Name:  truncateASCII(canonical, 128),
			Value: truncateASCII(joined, maxHeaderValLen),
		})
	}
	return entries
}

func truncateASCII(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}

func roundMs(d time.Duration) float64 {
	ms := float64(d.Microseconds()) / 1000.0
	return math.Round(ms*100) / 100
}
