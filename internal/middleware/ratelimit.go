package middleware

import (
	"context"
	"math"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"
)

const (
	numShards          = 16
	maxEntriesPerShard = 256 // 16 * 256 = 4096 hard global cap
	DefaultEntryTTL    = 10 * time.Minute
	DefaultSweepPeriod = 5 * time.Minute

	// Fast tier: echo & ping -> 5 req/sec, burst 10
	fastRatePerSec = 5.0
	fastBurst      = 10.0

	// Heavy tier: dns & tls-check -> 15 req/min (0.25 req/sec), burst 3
	heavyRatePerSec = 15.0 / 60.0
	heavyBurst      = 3.0
)

// LimitTier classifies endpoint cost for dual token-bucket enforcement.
type LimitTier uint8

const (
	TierFast LimitTier = iota
	TierHeavy
)

// bucketEntry contains zero pointers so Go's GC marks all 16 shard maps as noscan.
type bucketEntry struct {
	fastTokens  float64
	heavyTokens float64
	lastFastNs  int64
	lastHeavyNs int64
	lastSeenNs  int64
}

type rateShard struct {
	mu       sync.Mutex
	entries  map[[16]byte]bucketEntry
	peakSize int
}

// RateLimiter implements a fixed-cap, 16-shard, pointer-free token bucket limiter.
type RateLimiter struct {
	shards [numShards]rateShard
	ttlNs  int64
	nowFn  func() time.Time
}

// NewRateLimiter initializes a 16-shard limiter with a 4096 global key cap.
func NewRateLimiter(ttl time.Duration) *RateLimiter {
	if ttl <= 0 {
		ttl = DefaultEntryTTL
	}
	rl := &RateLimiter{
		ttlNs: ttl.Nanoseconds(),
		nowFn: time.Now,
	}
	for i := range rl.shards {
		rl.shards[i].entries = make(map[[16]byte]bucketEntry, 32)
	}
	return rl
}

// StartSweeper launches a periodic TTL cleanup and map compaction loop that terminates on ctx.Done().
func (rl *RateLimiter) StartSweeper(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = DefaultSweepPeriod
	}
	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				rl.Sweep(now)
			}
		}
	}()
}

// Allow checks and consumes 1 token from the specified tier for client IP.
func (rl *RateLimiter) Allow(ip netip.Addr, tier LimitTier) (bool, int) {
	nowNs := rl.nowFn().UnixNano()
	key := ip.Unmap().As16()
	idx := hashKey16(key) & (numShards - 1)
	shard := &rl.shards[idx]

	shard.mu.Lock()
	defer shard.mu.Unlock()

	entry, exists := shard.entries[key]
	if !exists {
		if len(shard.entries) >= maxEntriesPerShard {
			shard.evictOneLocked(nowNs, rl.ttlNs)
		}
		entry = bucketEntry{
			fastTokens:  fastBurst,
			heavyTokens: heavyBurst,
			lastFastNs:  nowNs,
			lastHeavyNs: nowNs,
			lastSeenNs:  nowNs,
		}
	}

	entry.lastSeenNs = nowNs

	var allowed bool
	var retrySec int

	switch tier {
	case TierHeavy:
		entry.heavyTokens = refillTokens(entry.heavyTokens, entry.lastHeavyNs, nowNs, heavyRatePerSec, heavyBurst)
		entry.lastHeavyNs = nowNs
		if entry.heavyTokens >= 1.0 {
			entry.heavyTokens -= 1.0
			allowed = true
		} else {
			retrySec = calcRetryAfter(entry.heavyTokens, heavyRatePerSec)
		}
	default:
		entry.fastTokens = refillTokens(entry.fastTokens, entry.lastFastNs, nowNs, fastRatePerSec, fastBurst)
		entry.lastFastNs = nowNs
		if entry.fastTokens >= 1.0 {
			entry.fastTokens -= 1.0
			allowed = true
		} else {
			retrySec = calcRetryAfter(entry.fastTokens, fastRatePerSec)
		}
	}

	shard.entries[key] = entry
	if n := len(shard.entries); n > shard.peakSize {
		shard.peakSize = n
	}

	return allowed, retrySec
}

// Sweep purges expired entries across all shards and compacts sparse maps so
// abandoned Go map bucket arrays can be reclaimed by the garbage collector.
func (rl *RateLimiter) Sweep(now time.Time) int {
	nowNs := now.UnixNano()
	removed := 0

	for i := range rl.shards {
		shard := &rl.shards[i]
		shard.mu.Lock()
		for k, v := range shard.entries {
			if nowNs-v.lastSeenNs > rl.ttlNs {
				delete(shard.entries, k)
				removed++
			}
		}

		alive := len(shard.entries)
		if shard.peakSize > 32 && alive*2 < shard.peakSize {
			hint := alive
			if hint < 16 {
				hint = 16
			}
			compacted := make(map[[16]byte]bucketEntry, hint)
			for k, v := range shard.entries {
				compacted[k] = v
			}
			shard.entries = compacted
			shard.peakSize = alive
		}
		shard.mu.Unlock()
	}

	return removed
}

// Len returns total tracked IP entries across all shards (for diagnostics/tests).
func (rl *RateLimiter) Len() int {
	total := 0
	for i := range rl.shards {
		shard := &rl.shards[i]
		shard.mu.Lock()
		total += len(shard.entries)
		shard.mu.Unlock()
	}
	return total
}

// Wrap enforces per-IP rate limiting around an HTTP handler function.
func (rl *RateLimiter) Wrap(tier LimitTier, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		meta := GetClientMeta(r)
		allowed, retrySec := rl.Allow(meta.IP, tier)
		if !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(retrySec))
			WriteJSONError(w, http.StatusTooManyRequests, "RATE_LIMITED", "rate limit exceeded; please slow down and retry shortly")
			return
		}
		next(w, r)
	}
}

func (s *rateShard) evictOneLocked(nowNs, ttlNs int64) {
	var oldestKey [16]byte
	var oldestNs int64
	first := true

	for k, v := range s.entries {
		if nowNs-v.lastSeenNs > ttlNs {
			delete(s.entries, k)
			return
		}
		if first || v.lastSeenNs < oldestNs {
			oldestKey = k
			oldestNs = v.lastSeenNs
			first = false
		}
	}

	if !first {
		delete(s.entries, oldestKey)
	}
}

func refillTokens(current float64, lastNs, nowNs int64, ratePerSec, burst float64) float64 {
	if nowNs <= lastNs {
		return current
	}
	elapsedSec := float64(nowNs-lastNs) / float64(time.Second)
	updated := current + elapsedSec*ratePerSec
	if updated > burst {
		return burst
	}
	return updated
}

func calcRetryAfter(tokens, ratePerSec float64) int {
	needed := 1.0 - tokens
	if needed <= 0 {
		return 1
	}
	sec := int(math.Ceil(needed / ratePerSec))
	if sec < 1 {
		return 1
	}
	return sec
}

func hashKey16(k [16]byte) uint32 {
	const (
		offset32 = 2166136261
		prime32  = 16777619
	)
	var h uint32 = offset32
	for i := 0; i < 16; i++ {
		h ^= uint32(k[i])
		h *= prime32
	}
	return h
}
