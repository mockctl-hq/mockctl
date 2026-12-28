package app

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mockctl-hq/mockctl/internal/generator"
)

// TokenBucketRateLimiter implements an in-memory token bucket algorithm for rate limiting.
type TokenBucketRateLimiter struct {
	mu         sync.Mutex
	rate       float64
	capacity   float64
	tokens     float64
	lastRefill time.Time
}

// NewTokenBucketRateLimiter creates a new rate limiter with specified rate (RPS) and burst capacity.
func NewTokenBucketRateLimiter(rps float64, burst int) *TokenBucketRateLimiter {
	burstCap := float64(burst)
	if burstCap <= 0 {
		burstCap = rps
		if burstCap < 1 {
			burstCap = 1
		}
	}
	return &TokenBucketRateLimiter{
		rate:       rps,
		capacity:   burstCap,
		tokens:     burstCap,
		lastRefill: time.Now(),
	}
}

// Allow reports whether a single request is allowed under the current rate limit.
func (tb *TokenBucketRateLimiter) Allow() (bool, int, int) {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	now := time.Now()
	elapsed := now.Sub(tb.lastRefill).Seconds()
	tb.lastRefill = now

	// Refill tokens according to elapsed duration
	tb.tokens += elapsed * tb.rate
	if tb.tokens > tb.capacity {
		tb.tokens = tb.capacity
	}

	limit := int(tb.rate)
	if limit <= 0 {
		limit = int(tb.capacity)
	}

	if tb.tokens >= 1.0 {
		tb.tokens -= 1.0
		return true, int(tb.tokens), limit
	}

	return false, 0, limit
}

func handleTokenBucketRequest(limiter *TokenBucketRateLimiter, w http.ResponseWriter, r *http.Request, next http.Handler) {
	allowed, remaining, limit := limiter.Allow()
	w.Header().Set("RateLimit-Limit", strconv.Itoa(limit))
	w.Header().Set("RateLimit-Remaining", strconv.Itoa(remaining))
	w.Header().Set("RateLimit-Reset", "1")

	if !allowed {
		w.Header().Set("Retry-After", "1")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code":                "RATE_LIMIT_EXCEEDED",
			"error":               "TOO_MANY_REQUESTS",
			"message":             "Rate limit exceeded, please slow down your requests",
			"retry_after_seconds": 1,
		})
		return
	}
	next.ServeHTTP(w, r)
}

// rateLimitMiddleware returns a middleware enforcing token bucket rate limits when enabled.
func rateLimitMiddleware(rps float64, burst int) func(http.Handler) http.Handler {
	if rps <= 0 {
		return func(next http.Handler) http.Handler {
			return next
		}
	}

	limiter := NewTokenBucketRateLimiter(rps, burst)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handleTokenBucketRequest(limiter, w, r, next)
		})
	}
}

type opRateLimitEntry struct {
	method  string
	path    string
	limiter *TokenBucketRateLimiter
}

// operationRateLimitMiddleware enforces per-operation x-rate-limit / x-rate-limit-burst vendor extensions.
func operationRateLimitMiddleware(endpoints map[string]generator.EndpointHandler) func(http.Handler) http.Handler {
	var rules []opRateLimitEntry
	for _, ep := range endpoints {
		if ep.RateLimit > 0 {
			rules = append(rules, opRateLimitEntry{
				method:  ep.Method,
				path:    ep.Path,
				limiter: NewTokenBucketRateLimiter(ep.RateLimit, ep.RateLimitBurst),
			})
		}
	}
	if len(rules) == 0 {
		return func(next http.Handler) http.Handler { return next }
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, rule := range rules {
				if strings.EqualFold(rule.method, r.Method) && matchEndpointPath(rule.path, r.URL.Path) {
					handleTokenBucketRequest(rule.limiter, w, r, next)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
