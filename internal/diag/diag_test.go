package diag

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"netpulse/internal/netguard"
)

func TestSafeDialerBlocksLocalServerBeforeConnect(t *testing.T) {
	var hitCount atomic.Int32
	localSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hitCount.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer localSrv.Close()

	dialer := netguard.NewSafeDialer(2 * time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	conn, err := dialer.DialContext(ctx, "tcp", localSrv.Listener.Addr().String())
	if conn != nil {
		_ = conn.Close()
		t.Fatal("expected local loopback connection to be blocked by SafeDialer.Control")
	}
	if !errors.Is(err, netguard.ErrBlockedIP) {
		t.Fatalf("expected ErrBlockedIP from SafeDialer.Control, got: %v", err)
	}
	if hitCount.Load() != 0 {
		t.Fatalf("local server received %d hits despite SafeDialer block", hitCount.Load())
	}
}

func TestProbeGateCapacityLimit(t *testing.T) {
	gate := NewProbeGate(2)

	if !gate.TryAcquire() || !gate.TryAcquire() {
		t.Fatal("expected first 2 slots to succeed")
	}
	if gate.TryAcquire() {
		t.Fatal("expected 3rd TryAcquire to fail when gate is full")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := gate.Acquire(ctx); err == nil {
		t.Fatal("expected Acquire on full gate to fail")
	}

	gate.Release()
	if !gate.TryAcquire() {
		t.Fatal("expected slot available after Release")
	}
	gate.Release()
	gate.Release()
}
