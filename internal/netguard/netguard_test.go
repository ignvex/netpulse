package netguard

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
)

func TestValidatePublicUnicastIP(t *testing.T) {
	blocked := []string{
		"0.0.0.0",
		"0.1.2.3",
		"127.0.0.1",
		"127.255.255.254",
		"10.0.0.1",
		"172.16.0.1",
		"172.31.255.255",
		"192.168.1.1",
		"169.254.169.254", // Cloud metadata SSRF vector
		"169.254.0.1",
		"100.64.0.1", // CGNAT / overlay mesh
		"100.127.255.254",
		"192.0.2.1",
		"198.18.0.1",
		"224.0.0.1",
		"240.0.0.1",
		"255.255.255.255",
		"::",
		"::1",
		"::ffff:127.0.0.1",       // IPv4-mapped loopback bypass attempt
		"::ffff:169.254.169.254", // IPv4-mapped metadata bypass attempt
		"::ffff:10.0.0.8",
		"fc00::1",
		"fd12:3456:789a::1",
		"fe80::1",
		"ff02::1",
		"64:ff9b::127.0.0.1", // NAT64 SSRF vector
		"2002:7f00:0001::1",  // 6to4 embedded 127.0.0.1 vector
		"2001::1",            // Teredo
		"2001:db8::1",
	}

	for _, raw := range blocked {
		ip := netip.MustParseAddr(raw)
		if err := ValidatePublicUnicastIP(ip); err == nil {
			t.Errorf("expected IP %s to be blocked, but it was allowed", raw)
		}
	}

	allowed := []string{
		"1.1.1.1",
		"8.8.8.8",
		"93.184.216.34",
		"172.15.255.255",
		"172.32.0.1",
		"100.63.255.255",
		"100.128.0.1",
		"2606:4700:4700::1111",
		"2001:4860:4860::8888",
	}

	for _, raw := range allowed {
		ip := netip.MustParseAddr(raw)
		if err := ValidatePublicUnicastIP(ip); err != nil {
			t.Errorf("expected public IP %s to be allowed, got error: %v", raw, err)
		}
	}
}

func TestVerifySocketAddressHook(t *testing.T) {
	if err := VerifySocketAddress("tcp", "127.0.0.1:443", nil); !errors.Is(err, ErrBlockedIP) {
		t.Fatalf("expected ErrBlockedIP for 127.0.0.1:443, got %v", err)
	}
	if err := VerifySocketAddress("tcp", "[::ffff:169.254.169.254]:443", nil); !errors.Is(err, ErrBlockedIP) {
		t.Fatalf("expected ErrBlockedIP for mapped metadata IP, got %v", err)
	}
	if err := VerifySocketAddress("tcp", "1.1.1.1:443", nil); err != nil {
		t.Fatalf("expected 1.1.1.1:443 to pass, got %v", err)
	}
}

func TestNormalizeAndValidateDomain(t *testing.T) {
	validCases := map[string]string{
		"  NET.IGNVEX.CC. ": "net.ignvex.cc",
		"cloudflare.com":    "cloudflare.com",
		"xn--fiqs8s.cn":     "xn--fiqs8s.cn",
		"a-b.example.org":   "a-b.example.org",
	}
	for input, want := range validCases {
		got, err := NormalizeAndValidateDomain(input)
		if err != nil || got != want {
			t.Errorf("NormalizeAndValidateDomain(%q) = (%q, %v), want (%q, nil)", input, got, err, want)
		}
	}

	invalidCases := []string{
		"",
		"localhost",
		"api.localhost",
		"printer.local",
		"metadata.internal",
		"router.home.arpa",
		"nas.lan",
		"127.0.0.1",
		"::1",
		"2130706433",
		"0x7f.0.0.1",
		"-bad.example.com",
		"bad-.example.com",
		"https://example.com",
		"example.com:443",
		strings.Repeat("a", 64) + ".com",
		strings.Repeat("a.", 128) + "com",
	}
	for _, input := range invalidCases {
		if got, err := NormalizeAndValidateDomain(input); err == nil {
			t.Errorf("expected invalid domain %q to fail, got %q", input, got)
		}
	}
}

func TestValidateTLSPort(t *testing.T) {
	if p, err := ValidateTLSPort(0); err != nil || p != 443 {
		t.Fatalf("expected default port 443, got (%d, %v)", p, err)
	}
	for _, allowed := range []int{443, 8443, 465, 993, 853} {
		if p, err := ValidateTLSPort(allowed); err != nil || p != allowed {
			t.Errorf("expected port %d allowed, got (%d, %v)", allowed, p, err)
		}
	}
	for _, denied := range []int{-1, 22, 25, 53, 80, 3306, 6379, 9001, 65535} {
		if _, err := ValidateTLSPort(denied); !errors.Is(err, ErrDisallowedPort) {
			t.Errorf("expected port %d denied, got %v", denied, err)
		}
	}
}
