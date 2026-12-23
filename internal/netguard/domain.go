package netguard

import (
	"errors"
	"net/netip"
	"strings"
)

const (
	MaxDomainLength = 253
	MaxLabelLength  = 63
	DefaultTLSPort  = 443
)

var (
	ErrInvalidDomain  = errors.New("invalid or disallowed domain name")
	ErrDisallowedPort = errors.New("port is not in allowed TLS diagnostic whitelist (443, 8443, 465, 993, 853)")
)

var reservedDomainSuffixes = []string{
	"localhost",
	"local",
	"localdomain",
	"internal",
	"home.arpa",
	"lan",
	"corp",
	"intranet",
	"home",
	"invalid",
}

var allowedTLSPorts = map[int]struct{}{
	443:  {},
	8443: {},
	465:  {},
	993:  {},
	853:  {},
}

// NormalizeAndValidateDomain validates a public FQDN per RFC 1035/1123 and rejects
// IP literals, single-label hostnames, numeric TLDs, and internal DNS suffixes.
func NormalizeAndValidateDomain(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(s, ".")
	s = strings.ToLower(s)

	if s == "" || len(s) > MaxDomainLength {
		return "", ErrInvalidDomain
	}
	if strings.ContainsAny(s, ":/\\[]@ \t\r\n") {
		return "", ErrInvalidDomain
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return "", ErrInvalidDomain
	}

	labels := strings.Split(s, ".")
	if len(labels) < 2 {
		return "", ErrInvalidDomain
	}

	for _, label := range labels {
		if len(label) == 0 || len(label) > MaxLabelLength {
			return "", ErrInvalidDomain
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return "", ErrInvalidDomain
		}
		for i := 0; i < len(label); i++ {
			ch := label[i]
			isLower := ch >= 'a' && ch <= 'z'
			isDigit := ch >= '0' && ch <= '9'
			if !isLower && !isDigit && ch != '-' {
				return "", ErrInvalidDomain
			}
		}
	}

	tld := labels[len(labels)-1]
	if len(tld) < 2 || isAllDigits(tld) {
		return "", ErrInvalidDomain
	}

	for _, suffix := range reservedDomainSuffixes {
		if s == suffix || strings.HasSuffix(s, "."+suffix) {
			return "", ErrInvalidDomain
		}
	}

	return s, nil
}

// ValidateTLSPort enforces the strict port whitelist for remote TLS handshakes.
func ValidateTLSPort(port int) (int, error) {
	if port == 0 {
		return DefaultTLSPort, nil
	}
	if _, ok := allowedTLSPorts[port]; !ok {
		return 0, ErrDisallowedPort
	}
	return port, nil
}

func isAllDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}
