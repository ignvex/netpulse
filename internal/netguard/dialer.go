package netguard

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// NewSafeDialer returns a net.Dialer equipped with a kernel pre-connect Control hook
// that blocks connections to non-public IPs, eliminating DNS rebinding (TOCTOU) SSRF.
func NewSafeDialer(timeout time.Duration) *net.Dialer {
	return &net.Dialer{
		Timeout:   timeout,
		KeepAlive: -1, // One-shot diagnostic probes close immediately; disable background keepalive timers.
		Resolver: &net.Resolver{
			PreferGo: true,
		},
		Control: VerifySocketAddress,
	}
}

// VerifySocketAddress is invoked by net.Dialer after socket creation and strictly
// before the connect() syscall, inspecting the exact resolved IP:port.
func VerifySocketAddress(_ string, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err == nil {
		if ipErr := ValidatePublicUnicastIP(ap.Addr()); ipErr != nil {
			return fmt.Errorf("%w: %s", ipErr, ap.Addr().Unmap())
		}
		return nil
	}

	host, _, splitErr := net.SplitHostPort(address)
	if splitErr != nil {
		return fmt.Errorf("%w: malformed socket address", ErrBlockedIP)
	}
	ip, parseErr := netip.ParseAddr(host)
	if parseErr != nil {
		return fmt.Errorf("%w: unparseable target IP", ErrBlockedIP)
	}
	if ipErr := ValidatePublicUnicastIP(ip); ipErr != nil {
		return fmt.Errorf("%w: %s", ipErr, ip.Unmap())
	}
	return nil
}

// NewBoundedHTTPClient builds an SSRF-protected http.Client with capped idle pools
// and disabled automatic redirects for any bounded outbound HTTP operations.
func NewBoundedHTTPClient(timeout time.Duration) *http.Client {
	dialer := NewSafeDialer(timeout)
	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          8,
		MaxIdleConnsPerHost:   2,
		MaxConnsPerHost:       4,
		IdleConnTimeout:       15 * time.Second,
		TLSHandshakeTimeout:   4 * time.Second,
		ResponseHeaderTimeout: timeout,
		ExpectContinueTimeout: 1 * time.Second,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// ReadBounded reads at most maxBytes from r, returning an error if the stream exceeds maxBytes.
func ReadBounded(r io.Reader, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		return nil, errors.New("maxBytes must be positive")
	}
	limited := io.LimitReader(r, maxBytes+1)
	buf, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if int64(len(buf)) > maxBytes {
		return nil, fmt.Errorf("stream exceeded limit of %d bytes", maxBytes)
	}
	return buf, nil
}
