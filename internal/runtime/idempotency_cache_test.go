package runtime

import (
	"net/http"
	"testing"
	"time"
)

// #191 (IMP-009 Section 16): fintech idempotency keys use a sliding TTL and
// evict the oldest live entry when capacity is exceeded. Exercised at the cache
// level with an injected clock because the production TTL (1 hour) and capacity
// (10k) cannot be observed end-to-end in a test; the HTTP wiring is covered by
// the serve idempotency replay scenario.
func TestFintech_IdempotencyCache_SlidingTTLAndEviction(t *testing.T) {
	cache := NewIdempotencyCache(2, time.Hour)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cache.now = func() time.Time { return now }
	reqBody := []byte(`{"amount":10}`)

	cache.Store(http.MethodPost, "/pay", "k1", reqBody, 201, http.Header{}, []byte(`{"id":"p1"}`))
	if got, _ := cache.Get(http.MethodPost, "/pay", "k1", reqBody); got == nil {
		t.Fatal("expected cached replay within TTL")
	}

	// 50 minutes later the entry is still alive and the hit refreshes it.
	now = now.Add(50 * time.Minute)
	if got, _ := cache.Get(http.MethodPost, "/pay", "k1", reqBody); got == nil {
		t.Fatal("expected sliding TTL refresh to keep entry alive")
	}
	// 100 minutes after the store: past the original expiry, before the
	// refreshed one (110 minutes) — only a sliding TTL keeps it alive.
	now = now.Add(50 * time.Minute)
	if got, _ := cache.Get(http.MethodPost, "/pay", "k1", reqBody); got == nil {
		t.Error("expected second sliding TTL refresh to keep entry alive")
	}

	now = now.Add(61 * time.Minute)
	if got, _ := cache.Get(http.MethodPost, "/pay", "k1", reqBody); got != nil {
		t.Error("expected expired entry to be treated as fresh")
	}

	cache.Store(http.MethodPost, "/pay", "k2", reqBody, 201, http.Header{}, []byte(`{"id":"p2"}`))
	cache.Store(http.MethodPost, "/pay", "k3", reqBody, 201, http.Header{}, []byte(`{"id":"p3"}`))
	cache.Store(http.MethodPost, "/pay", "k4", reqBody, 201, http.Header{}, []byte(`{"id":"p4"}`))
	if got, _ := cache.Get(http.MethodPost, "/pay", "k2", reqBody); got != nil {
		t.Error("expected oldest key k2 to be evicted at capacity")
	}
	if got, _ := cache.Get(http.MethodPost, "/pay", "k4", reqBody); got == nil {
		t.Error("expected newest key k4 to remain cached")
	}
}
