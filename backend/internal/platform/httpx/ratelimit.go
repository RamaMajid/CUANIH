package httpx

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RateLimitStore abstracts distributed fixed-window counters (e.g., Redis) for multi-replica deployments.
type RateLimitStore interface {
	Allow(key string, limit int, window time.Duration) (allowed bool, retryAfter time.Duration, err error)
}

type rateBucket struct {
	count   int
	resetAt time.Time
}

// RateLimiter enforces a thread-safe, memory-bounded per-client fixed-window request rate limit,
// optionally backed by a distributed RateLimitStore with automatic local fallback.
type RateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*rateBucket
	limit   int
	window  time.Duration
	now     func() time.Time
	store   RateLimitStore
}

// NewRateLimiter constructs a RateLimiter allowing at most limit requests per window per client key.
func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	if window <= 0 {
		window = time.Minute
	}
	return &RateLimiter{
		buckets: make(map[string]*rateBucket),
		limit:   limit,
		window:  window,
		now:     func() time.Time { return time.Now().UTC() },
	}
}

// WithStore attaches an optional distributed RateLimitStore (such as Redis).
// If the store returns a transient error, Allow falls back safely to the local memory bucket.
func (rl *RateLimiter) WithStore(store RateLimitStore) *RateLimiter {
	if rl != nil {
		rl.store = store
	}
	return rl
}

// Allow consumes one token for key and reports whether the request is permitted plus retry delay.
func (rl *RateLimiter) Allow(key string) (bool, time.Duration) {
	if rl == nil || rl.limit <= 0 {
		return true, 0
	}
	if rl.store != nil {
		allowed, retryAfter, err := rl.store.Allow(key, rl.limit, rl.window)
		if err == nil {
			return allowed, retryAfter
		}
		// Fall back to in-memory limiter if distributed store is momentarily unreachable.
	}
	return rl.allowMemory(key)
}

func (rl *RateLimiter) allowMemory(key string) (bool, time.Duration) {
	now := rl.now()

	rl.mu.Lock()
	defer rl.mu.Unlock()

	// Lazy bounded sweep prevents unbounded memory growth without leaking background goroutines.
	if len(rl.buckets) > 4096 {
		for k, b := range rl.buckets {
			if !now.Before(b.resetAt) {
				delete(rl.buckets, k)
			}
		}
	}

	b, ok := rl.buckets[key]
	if !ok || !now.Before(b.resetAt) {
		rl.buckets[key] = &rateBucket{
			count:   1,
			resetAt: now.Add(rl.window),
		}
		return true, 0
	}

	if b.count >= rl.limit {
		retryAfter := b.resetAt.Sub(now)
		if retryAfter < time.Second {
			retryAfter = time.Second
		}
		return false, retryAfter
	}

	b.count++
	return true, 0
}

// Middleware wraps an http.Handler with per-client rate limiting, returning 429 + Retry-After on excess traffic.
func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	if rl == nil || rl.limit <= 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Never rate-limit liveness/readiness/metrics probes or CORS preflight requests.
		if r.Method == http.MethodOptions || r.URL.Path == "/health" || r.URL.Path == "/ready" || r.URL.Path == "/metrics" {
			next.ServeHTTP(w, r)
			return
		}

		clientKey := clientIP(r)
		allowed, retryAfter := rl.Allow(clientKey)
		if !allowed {
			secs := int(retryAfter.Seconds())
			if secs < 1 {
				secs = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			WriteError(w, r, http.StatusTooManyRequests, "RATE_LIMIT_EXCEEDED", "too many requests; please retry shortly")
			return
		}

		next.ServeHTTP(w, r)
	})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	if addr := strings.TrimSpace(r.RemoteAddr); addr != "" {
		return addr
	}
	return "unknown"
}
