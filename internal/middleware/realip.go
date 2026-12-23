package middleware

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
)

type clientMetaKey struct{}

var (
	loopbackV4 = netip.MustParseAddr("127.0.0.1")
	loopbackV6 = netip.MustParseAddr("::1")
)

// ClientMeta carries verified visitor connection metadata extracted from either
// the trusted local Caddy reverse proxy or the direct socket.
type ClientMeta struct {
	IP           netip.Addr
	Port         string
	HTTPProto    string
	TLSVersion   string
	TLSCipher    string
	TrustedProxy bool
}

// WithClientMeta parses and attaches verified ClientMeta to the request context.
func WithClientMeta(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		meta := ExtractClientMeta(r)
		ctx := context.WithValue(r.Context(), clientMetaKey{}, meta)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// GetClientMeta retrieves ClientMeta from context, falling back to direct parsing.
func GetClientMeta(r *http.Request) ClientMeta {
	if v, ok := r.Context().Value(clientMetaKey{}).(ClientMeta); ok && v.IP.IsValid() {
		return v
	}
	return ExtractClientMeta(r)
}

// ExtractClientMeta enforces the Caddy loopback trust rule: forwarded headers are
// honored ONLY when r.RemoteAddr is strictly 127.0.0.1 or ::1.
func ExtractClientMeta(r *http.Request) ClientMeta {
	remoteIP, remotePort := parseRemoteAddr(r.RemoteAddr)
	meta := ClientMeta{
		IP:         remoteIP,
		Port:       remotePort,
		HTTPProto:  r.Proto,
		TLSVersion: directTLSVersion(r.TLS),
		TLSCipher:  directTLSCipher(r.TLS),
	}

	if !isStrictLoopback(remoteIP) {
		return meta
	}

	meta.TrustedProxy = true

	// Trust ONLY the rightmost token appended by local Caddy in X-Forwarded-For.
	// Never scan leftward on invalid tokens, as earlier entries are client-controlled.
	if xffValues := r.Header.Values("X-Forwarded-For"); len(xffValues) > 0 {
		lastHeader := xffValues[len(xffValues)-1]
		rightmost := lastHeader
		if idx := strings.LastIndexByte(lastHeader, ','); idx >= 0 {
			rightmost = lastHeader[idx+1:]
		}
		if parsed, err := netip.ParseAddr(strings.TrimSpace(rightmost)); err == nil {
			meta.IP = parsed.Unmap()
		}
	}

	if portHdr := sanitizeToken(r.Header.Get("X-Client-Port"), 8); isValidPort(portHdr) {
		meta.Port = portHdr
	}
	if proto := sanitizeToken(r.Header.Get("X-HTTP-Proto"), 16); proto != "" {
		meta.HTTPProto = proto
	}
	if tlsVer := sanitizeToken(r.Header.Get("X-TLS-Version"), 32); tlsVer != "" {
		meta.TLSVersion = tlsVer
	}
	if tlsCipher := sanitizeToken(r.Header.Get("X-TLS-Cipher"), 96); tlsCipher != "" {
		meta.TLSCipher = tlsCipher
	}

	return meta
}

func isStrictLoopback(ip netip.Addr) bool {
	if !ip.IsValid() {
		return false
	}
	u := ip.Unmap()
	return u == loopbackV4 || u == loopbackV6
}

func parseRemoteAddr(raw string) (netip.Addr, string) {
	if ap, err := netip.ParseAddrPort(raw); err == nil {
		return ap.Addr().Unmap(), strconv.Itoa(int(ap.Port()))
	}
	host, port, err := net.SplitHostPort(raw)
	if err == nil {
		if ip, parseErr := netip.ParseAddr(host); parseErr == nil {
			return ip.Unmap(), port
		}
	}
	if ip, err := netip.ParseAddr(strings.TrimSpace(raw)); err == nil {
		return ip.Unmap(), ""
	}
	return loopbackV4, ""
}

func isValidPort(s string) bool {
	if s == "" {
		return false
	}
	n, err := strconv.Atoi(s)
	return err == nil && n >= 1 && n <= 65535
}

func sanitizeToken(raw string, maxLen int) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) > maxLen {
		s = s[:maxLen]
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch >= 0x20 && ch <= 0x7e {
			b.WriteByte(ch)
		}
	}
	return strings.TrimSpace(b.String())
}

func directTLSVersion(state *tls.ConnectionState) string {
	if state == nil {
		return ""
	}
	return tls.VersionName(state.Version)
}

func directTLSCipher(state *tls.ConnectionState) string {
	if state == nil {
		return ""
	}
	return tls.CipherSuiteName(state.CipherSuite)
}
