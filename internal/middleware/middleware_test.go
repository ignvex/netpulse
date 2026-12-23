package middleware

import (
	"bytes"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestExtractClientMetaTrustBoundary(t *testing.T) {
	// Case 1: Trusted loopback (127.0.0.1) picks rightmost XFF appended by Caddy, ignoring spoofed left XFF.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/echo", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("X-Forwarded-For", "1.2.3.4, 198.51.100.77")
	req.Header.Set("X-Client-Port", "61234")
	req.Header.Set("X-HTTP-Proto", "HTTP/3.0")
	req.Header.Set("X-TLS-Version", "TLSv1.3")
	req.Header.Set("X-TLS-Cipher", "TLS_AES_128_GCM_SHA256")

	meta := ExtractClientMeta(req)
	if !meta.TrustedProxy {
		t.Fatal("expected TrustedProxy=true for 127.0.0.1")
	}
	if meta.IP.String() != "198.51.100.77" {
		t.Fatalf("expected rightmost XFF IP 198.51.100.77, got %s", meta.IP)
	}
	if meta.Port != "61234" || meta.HTTPProto != "HTTP/3.0" || meta.TLSVersion != "TLSv1.3" {
		t.Fatalf("unexpected proxied metadata: %+v", meta)
	}

	// Case 2: Untrusted non-loopback RemoteAddr MUST ignore all spoofed X-Forwarded-* and X-TLS-* headers.
	untrusted := httptest.NewRequest(http.MethodGet, "/api/v1/echo", nil)
	untrusted.RemoteAddr = "203.0.113.9:44112"
	untrusted.Header.Set("X-Forwarded-For", "8.8.8.8")
	untrusted.Header.Set("X-TLS-Version", "SPOOFED")
	untrusted.Header.Set("X-HTTP-Proto", "SPOOFED")

	uMeta := ExtractClientMeta(untrusted)
	if uMeta.TrustedProxy {
		t.Fatal("expected TrustedProxy=false for public RemoteAddr")
	}
	if uMeta.IP.String() != "203.0.113.9" {
		t.Fatalf("expected socket IP 203.0.113.9, got %s", uMeta.IP)
	}
	if uMeta.TLSVersion != "" || uMeta.HTTPProto == "SPOOFED" {
		t.Fatalf("spoofed headers leaked through untrusted connection: %+v", uMeta)
	}

	// Case 3: Malformed rightmost XFF token must NOT fall back to attacker-controlled left token.
	malformed := httptest.NewRequest(http.MethodGet, "/api/v1/echo", nil)
	malformed.RemoteAddr = "[::1]:40000"
	malformed.Header.Set("X-Forwarded-For", "8.8.4.4, garbage")
	mMeta := ExtractClientMeta(malformed)
	if mMeta.IP.String() != "::1" {
		t.Fatalf("expected fallback to ::1 on malformed rightmost XFF, got %s", mMeta.IP)
	}
}

func TestRateLimiterTiersHardCapAndSweep(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	var clockMu sync.Mutex

	rl := NewRateLimiter(10 * time.Minute)
	rl.nowFn = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		now = now.Add(d)
		clockMu.Unlock()
	}

	ip := netip.MustParseAddr("203.0.113.42")

	// Heavy tier allows burst of 3, blocks 4th.
	for i := 0; i < 3; i++ {
		if ok, _ := rl.Allow(ip, TierHeavy); !ok {
			t.Fatalf("expected heavy burst #%d allowed", i+1)
		}
	}
	if ok, retry := rl.Allow(ip, TierHeavy); ok || retry < 1 {
		t.Fatalf("expected 4th heavy call rate-limited, got ok=%v retry=%d", ok, retry)
	}

	// Fast tier on the same IP still has its independent burst of 10.
	for i := 0; i < 10; i++ {
		if ok, _ := rl.Allow(ip, TierFast); !ok {
			t.Fatalf("expected fast burst #%d allowed", i+1)
		}
	}
	if ok, _ := rl.Allow(ip, TierFast); ok {
		t.Fatal("expected 11th fast call rate-limited")
	}

	// After 4 seconds, heavy tier (0.25/s) refills 1 token.
	advance(4 * time.Second)
	if ok, _ := rl.Allow(ip, TierHeavy); !ok {
		t.Fatal("expected heavy token refilled after 4s")
	}

	// Flood with 10,000 distinct random IPs -> global size MUST never exceed 4096.
	for i := uint32(1); i <= 10_000; i++ {
		var raw [4]byte
		binary.BigEndian.PutUint32(raw[:], 0x10000000+i)
		floodIP := netip.AddrFrom4(raw)
		rl.Allow(floodIP, TierFast)
	}
	if got := rl.Len(); got > 4096 {
		t.Fatalf("rate limiter exceeded hard cap 4096: got %d", got)
	}

	// Advance beyond 10m TTL and sweep -> all entries purged & maps compacted.
	advance(11 * time.Minute)
	removed := rl.Sweep(rl.nowFn())
	if removed == 0 || rl.Len() != 0 {
		t.Fatalf("expected sweep to clear all expired keys, removed=%d remaining=%d", removed, rl.Len())
	}
}

func TestRateLimiterConcurrentRace(t *testing.T) {
	rl := NewRateLimiter(5 * time.Minute)
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 300; i++ {
				var raw [4]byte
				binary.BigEndian.PutUint32(raw[:], uint32(worker*1000+i+1))
				rl.Allow(netip.AddrFrom4(raw), LimitTier(i%2))
			}
		}(g)
	}
	wg.Wait()
	if rl.Len() > 4096 {
		t.Fatalf("concurrent size exceeded 4096: %d", rl.Len())
	}
}

func TestDecodeStrictJSON4KBLimit(t *testing.T) {
	type sample struct {
		Domain string `json:"domain"`
	}

	oversized := `{"domain":"` + strings.Repeat("a", 5000) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/dns", bytes.NewBufferString(oversized))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	var dst sample
	status, code, err := DecodeStrictJSON(rec, req, MaxJSONBodyBytes, &dst)
	if err == nil || status != http.StatusRequestEntityTooLarge || code != "PAYLOAD_TOO_LARGE" {
		t.Fatalf("expected 413 PAYLOAD_TOO_LARGE, got status=%d code=%s err=%v", status, code, err)
	}
}
