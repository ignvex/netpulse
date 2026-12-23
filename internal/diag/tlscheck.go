package diag

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"netpulse/internal/middleware"
	"netpulse/internal/netguard"
)

const (
	tlsHandshakeTimeout = 4 * time.Second
	maxReturnedSANs     = 64
	maxChainCerts       = 6
)

// TLSCheckRequest specifies the POST /api/v1/tls-check payload.
type TLSCheckRequest struct {
	Host string `json:"host"`
	Port int    `json:"port,omitempty"`
}

// CertChainNode summarizes one certificate in the presented chain without retaining ASN.1 buffers.
type CertChainNode struct {
	Subject           string `json:"subject"`
	Issuer            string `json:"issuer"`
	NotBefore         string `json:"not_before"`
	NotAfter          string `json:"not_after"`
	IsCA              bool   `json:"is_ca"`
	FingerprintSHA256 string `json:"fingerprint_sha256"`
}

// TLSCheckResponse returns the extracted certificate metadata and TLS negotiation state.
type TLSCheckResponse struct {
	OK                bool            `json:"ok"`
	Host              string          `json:"host"`
	Port              int             `json:"port"`
	RemoteAddr        string          `json:"remote_addr"`
	Verified          bool            `json:"verified"`
	VerifyNote        string          `json:"verify_note,omitempty"`
	TLSVersion        string          `json:"tls_version"`
	CipherSuite       string          `json:"cipher_suite"`
	ALPN              string          `json:"alpn"`
	Subject           string          `json:"subject"`
	SubjectCN         string          `json:"subject_cn"`
	Issuer            string          `json:"issuer"`
	IssuerCN          string          `json:"issuer_cn"`
	IssuerOrg         string          `json:"issuer_org"`
	SANs              []string        `json:"sans"`
	TotalSANs         int             `json:"total_sans"`
	NotBefore         string          `json:"not_before"`
	NotAfter          string          `json:"not_after"`
	DaysRemaining     int             `json:"days_remaining"`
	FingerprintSHA256 string          `json:"fingerprint_sha256"`
	Chain             []CertChainNode `json:"chain"`
	DurationMs        float64         `json:"duration_ms"`
}

// HandleTLSCheck serves POST /api/v1/tls-check.
func (s *Service) HandleTLSCheck(w http.ResponseWriter, r *http.Request) {
	var req TLSCheckRequest
	if status, code, err := middleware.DecodeStrictJSON(w, r, middleware.MaxJSONBodyBytes, &req); err != nil {
		middleware.WriteJSONError(w, status, code, err.Error())
		return
	}

	host, err := netguard.NormalizeAndValidateDomain(req.Host)
	if err != nil {
		middleware.WriteJSONError(w, http.StatusBadRequest, "INVALID_HOST", "host must be a valid public domain name (max 253 chars)")
		return
	}

	port, err := netguard.ValidateTLSPort(req.Port)
	if err != nil {
		middleware.WriteJSONError(w, http.StatusBadRequest, "DISALLOWED_PORT", "port must be one of 443, 8443, 465, 993, or 853")
		return
	}

	if err := s.gate.Acquire(r.Context()); err != nil {
		middleware.WriteJSONError(w, http.StatusServiceUnavailable, "PROBE_BUSY", "diagnostic engine busy; please retry momentarily")
		return
	}
	defer s.gate.Release()

	ctx, cancel := context.WithTimeout(r.Context(), tlsHandshakeTimeout)
	defer cancel()

	start := time.Now()
	resp, status, code, msg := s.inspectRemoteTLS(ctx, host, port, start)
	if status != http.StatusOK {
		middleware.WriteJSONError(w, status, code, msg)
		return
	}

	middleware.WriteJSON(w, http.StatusOK, resp)
}

func (s *Service) inspectRemoteTLS(ctx context.Context, host string, port int, start time.Time) (*TLSCheckResponse, int, string, string) {
	target := net.JoinHostPort(host, strconv.Itoa(port))

	// SafeDialer invokes VerifySocketAddress before connect(), preventing DNS rebinding SSRF.
	rawConn, err := s.safeDialer.DialContext(ctx, "tcp", target)
	if err != nil {
		if errors.Is(err, netguard.ErrBlockedIP) {
			return nil, http.StatusForbidden, "SSRF_BLOCKED", "target domain resolved to a restricted or non-public IP address"
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, http.StatusGatewayTimeout, "TLS_CONNECT_TIMEOUT", "TCP connection timed out (4s limit)"
		}
		return nil, http.StatusBadGateway, "TCP_CONNECT_FAILED", "unable to reach remote host on specified port"
	}

	remoteAddr := ""
	if rawConn.RemoteAddr() != nil {
		remoteAddr = rawConn.RemoteAddr().String()
	}

	// Note on diagnostic verification:
	// Zero application payload bytes are ever sent over tlsConn, and tlsConn.Close() executes
	// immediately upon HandshakeContext return. Performing x509.Certificate.Verify explicitly
	// right after the handshake allows NetPulse to inspect expired or mismatched certificates
	// (a primary diagnostic use case) while still accurately reporting chain/hostname validity.
	// ClientSessionCache is explicitly nil so session tickets are never retained in heap memory.
	tlsCfg := &tls.Config{
		ServerName:         host,
		MinVersion:         tls.VersionTLS12,
		NextProtos:         alpnForPort(port),
		InsecureSkipVerify: true, // Verified explicitly below via x509.VerifyOptions on zero-payload socket
		ClientSessionCache: nil,
	}

	tlsConn := tls.Client(rawConn, tlsCfg)
	defer tlsConn.Close()

	if deadline, ok := ctx.Deadline(); ok {
		_ = tlsConn.SetDeadline(deadline)
	}

	if err := tlsConn.HandshakeContext(ctx); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, http.StatusGatewayTimeout, "TLS_HANDSHAKE_TIMEOUT", "TLS handshake timed out (4s limit)"
		}
		return nil, http.StatusBadGateway, "TLS_HANDSHAKE_FAILED", "TLS handshake failed with remote endpoint"
	}

	elapsedMs := roundMs(time.Since(start))
	state := tlsConn.ConnectionState()
	// Close immediately after capturing state; send zero HTTP/application bytes.
	_ = tlsConn.Close()

	if len(state.PeerCertificates) == 0 {
		return nil, http.StatusBadGateway, "NO_PEER_CERTIFICATE", "remote endpoint did not present any X.509 certificate"
	}

	now := time.Now().UTC()
	leaf := state.PeerCertificates[0]
	verified, verifyNote := verifyPresentedChain(host, state.PeerCertificates, now)
	sans, totalSANs := extractBoundedSANs(leaf)
	daysRemaining := int(math.Floor(leaf.NotAfter.Sub(now).Hours() / 24.0))

	issuerOrg := ""
	if len(leaf.Issuer.Organization) > 0 {
		issuerOrg = leaf.Issuer.Organization[0]
	}

	chainNodes := make([]CertChainNode, 0, min(len(state.PeerCertificates), maxChainCerts))
	for i, cert := range state.PeerCertificates {
		if i >= maxChainCerts {
			break
		}
		chainNodes = append(chainNodes, CertChainNode{
			Subject:           cert.Subject.String(),
			Issuer:            cert.Issuer.String(),
			NotBefore:         cert.NotBefore.UTC().Format(time.RFC3339),
			NotAfter:          cert.NotAfter.UTC().Format(time.RFC3339),
			IsCA:              cert.IsCA,
			FingerprintSHA256: formatCertSHA256(cert.Raw),
		})
	}

	resp := &TLSCheckResponse{
		OK:                true,
		Host:              host,
		Port:              port,
		RemoteAddr:        remoteAddr,
		Verified:          verified,
		VerifyNote:        verifyNote,
		TLSVersion:        tls.VersionName(state.Version),
		CipherSuite:       tls.CipherSuiteName(state.CipherSuite),
		ALPN:              state.NegotiatedProtocol,
		Subject:           leaf.Subject.String(),
		SubjectCN:         leaf.Subject.CommonName,
		Issuer:            leaf.Issuer.String(),
		IssuerCN:          leaf.Issuer.CommonName,
		IssuerOrg:         issuerOrg,
		SANs:              sans,
		TotalSANs:         totalSANs,
		NotBefore:         leaf.NotBefore.UTC().Format(time.RFC3339),
		NotAfter:          leaf.NotAfter.UTC().Format(time.RFC3339),
		DaysRemaining:     daysRemaining,
		FingerprintSHA256: formatCertSHA256(leaf.Raw),
		Chain:             chainNodes,
		DurationMs:        elapsedMs,
	}

	return resp, http.StatusOK, "", ""
}

func verifyPresentedChain(host string, certs []*x509.Certificate, now time.Time) (bool, string) {
	intermediates := x509.NewCertPool()
	for _, ic := range certs[1:] {
		intermediates.AddCert(ic)
	}
	opts := x509.VerifyOptions{
		DNSName:       host,
		Intermediates: intermediates,
		CurrentTime:   now,
	}
	if _, err := certs[0].Verify(opts); err != nil {
		return false, truncateASCII(err.Error(), 240)
	}
	return true, ""
}

func extractBoundedSANs(cert *x509.Certificate) ([]string, int) {
	total := len(cert.DNSNames) + len(cert.IPAddresses)
	limit := min(total, maxReturnedSANs)
	out := make([]string, 0, limit)

	for _, dns := range cert.DNSNames {
		if len(out) >= maxReturnedSANs {
			break
		}
		out = append(out, truncateASCII(dns, netguard.MaxDomainLength))
	}
	for _, ip := range cert.IPAddresses {
		if len(out) >= maxReturnedSANs {
			break
		}
		out = append(out, ip.String())
	}
	return out, total
}

func formatCertSHA256(rawDER []byte) string {
	sum := sha256.Sum256(rawDER)
	var hexRaw [64]byte
	hex.Encode(hexRaw[:], sum[:])

	var b strings.Builder
	b.Grow(95)
	for i := 0; i < 32; i++ {
		if i > 0 {
			b.WriteByte(':')
		}
		hi := hexRaw[i*2]
		lo := hexRaw[i*2+1]
		if hi >= 'a' && hi <= 'f' {
			hi -= 'a' - 'A'
		}
		if lo >= 'a' && lo <= 'f' {
			lo -= 'a' - 'A'
		}
		b.WriteByte(hi)
		b.WriteByte(lo)
	}
	return b.String()
}

func alpnForPort(port int) []string {
	switch port {
	case 443, 8443:
		return []string{"h2", "http/1.1"}
	case 853:
		return []string{"dot"}
	default:
		return nil
	}
}
