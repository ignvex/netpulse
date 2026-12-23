package diag

import (
	"context"
	"errors"
	"net"
	"time"

	"netpulse/internal/netguard"
)

const (
	DefaultMaxConcurrentProbes = 32
	gateWaitTimeout            = 250 * time.Millisecond
)

var ErrProbeGateBusy = errors.New("diagnostic probe concurrency capacity reached")

// ProbeGate bounds total simultaneous outbound DNS/TLS operations across all clients
// to prevent transient heap spikes under distributed multi-IP bursts.
type ProbeGate struct {
	sem chan struct{}
}

// NewProbeGate creates a bounded concurrency semaphore with maxSlots capacity.
func NewProbeGate(maxSlots int) *ProbeGate {
	if maxSlots <= 0 {
		maxSlots = DefaultMaxConcurrentProbes
	}
	return &ProbeGate{
		sem: make(chan struct{}, maxSlots),
	}
}

// TryAcquire attempts to acquire a slot immediately without blocking.
func (g *ProbeGate) TryAcquire() bool {
	select {
	case g.sem <- struct{}{}:
		return true
	default:
		return false
	}
}

// Acquire waits briefly for an outbound probe slot or fails fast on contention/cancellation.
func (g *ProbeGate) Acquire(ctx context.Context) error {
	timer := time.NewTimer(gateWaitTimeout)
	defer timer.Stop()

	select {
	case g.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ErrProbeGateBusy
	}
}

// Release frees one acquired probe slot.
func (g *ProbeGate) Release() {
	select {
	case <-g.sem:
	default:
	}
}

// Service aggregates reusable stateless resolvers, SSRF-safe dialers, and concurrency bounds.
type Service struct {
	gate               *ProbeGate
	safeDialer         *net.Dialer
	dnsDialer          *net.Dialer
	systemResolver     *net.Resolver
	cloudflareResolver *net.Resolver
	googleResolver     *net.Resolver
}

// NewService constructs a diagnostic service with singleton resolvers and bounded dialers.
func NewService(maxConcurrent int) *Service {
	dnsDialer := &net.Dialer{
		Timeout:   2500 * time.Millisecond,
		KeepAlive: -1,
	}

	return &Service{
		gate:       NewProbeGate(maxConcurrent),
		safeDialer: netguard.NewSafeDialer(4 * time.Second),
		dnsDialer:  dnsDialer,
		systemResolver: &net.Resolver{
			PreferGo: true,
		},
		cloudflareResolver: newUpstreamResolver(dnsDialer, "1.1.1.1:53"),
		googleResolver:     newUpstreamResolver(dnsDialer, "8.8.8.8:53"),
	}
}

func newUpstreamResolver(d *net.Dialer, upstreamAddr string) *net.Resolver {
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return d.DialContext(ctx, network, upstreamAddr)
		},
	}
}
