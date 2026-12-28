package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"sync"
	"time"
)

type CachedResponse struct {
	StatusCode int
	Headers    map[string]string
	Body       []byte
	BodyHash   string
	ExpiresAt  time.Time
}

// IdempotencyCache manages Fintech idempotency keys with a 1-hour sliding TTL and circular eviction.
type IdempotencyCache struct {
	mu      sync.RWMutex
	cache   map[string]CachedResponse
	order   []string
	maxSize int
	ttl     time.Duration
	now     func() time.Time // injectable clock for deterministic TTL tests
}

func NewIdempotencyCache(maxSize int, ttl time.Duration) *IdempotencyCache {
	return &IdempotencyCache{
		cache:   make(map[string]CachedResponse, 100),
		order:   make([]string, 0, 100),
		maxSize: maxSize,
		ttl:     ttl,
		now:     time.Now,
	}
}

func (c *IdempotencyCache) makeKey(method, path, idempotencyKey string) string {
	return fmt.Sprintf("%s:%s:%s", method, path, idempotencyKey)
}

func (c *IdempotencyCache) hashBody(body []byte) string {
	h := sha256.Sum256(body)
	return hex.EncodeToString(h[:])
}

// Get checks if an idempotency key exists, is valid, and matches request payload.
// A successful lookup refreshes the entry's sliding TTL.
func (c *IdempotencyCache) Get(method, path, idempotencyKey string, body []byte) (*CachedResponse, error) {
	if idempotencyKey == "" {
		return nil, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	k := c.makeKey(method, path, idempotencyKey)
	entry, exists := c.cache[k]
	if !exists {
		return nil, nil
	}

	now := c.now()
	if now.After(entry.ExpiresAt) {
		delete(c.cache, k) // Expired, treat as fresh
		return nil, nil
	}

	bodyHash := c.hashBody(body)
	if len(body) > 0 && entry.BodyHash != "" && entry.BodyHash != bodyHash {
		return nil, fmt.Errorf("idempotency key payload mismatch: key '%s' was previously used with a different request body", idempotencyKey)
	}

	entry.ExpiresAt = now.Add(c.ttl)
	c.cache[k] = entry
	return &entry, nil
}

// Store records a response for an idempotency key.
func (c *IdempotencyCache) Store(method, path, idempotencyKey string, body []byte, statusCode int, headers http.Header, respBody []byte) {
	if idempotencyKey == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	k := c.makeKey(method, path, idempotencyKey)

	if _, exists := c.cache[k]; exists {
		// Drop the older queue entry so this key is only evictable once.
		for i, queued := range c.order {
			if queued == k {
				c.order = append(c.order[:i], c.order[i+1:]...)
				break
			}
		}
	} else if c.maxSize > 0 && len(c.cache) >= c.maxSize {
		// Evict the oldest live entry, skipping stale queue references.
		for len(c.order) > 0 {
			oldest := c.order[0]
			c.order = c.order[1:]
			if _, live := c.cache[oldest]; live {
				delete(c.cache, oldest)
				break
			}
		}
	}

	flatHeaders := make(map[string]string)
	for hk, hvs := range headers {
		if len(hvs) > 0 {
			flatHeaders[hk] = hvs[0]
		}
	}

	c.cache[k] = CachedResponse{
		StatusCode: statusCode,
		Headers:    flatHeaders,
		Body:       respBody,
		BodyHash:   c.hashBody(body),
		ExpiresAt:  c.now().Add(c.ttl),
	}
	c.order = append(c.order, k)
}

// Clear resets the idempotency cache.
func (c *IdempotencyCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cache = make(map[string]CachedResponse, 100)
	c.order = c.order[:0]
}

type BodyCtxKey struct{}

// CheckIdempotencyReplay handles cache lookup and replay for mutation endpoints.
func (e *RuntimeEngine) CheckIdempotencyReplay(w http.ResponseWriter, r *http.Request, reqBytes []byte) bool {
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		key = r.Header.Get("X-Idempotency-Key")
	}
	if key == "" {
		return false
	}

	cached, err := e.idemCache.Get(r.Method, r.URL.Path, key, reqBytes)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(fmt.Sprintf(`{"error":"IDEMPOTENCY_KEY_PAYLOAD_MISMATCH","message":%q}`, err.Error())))
		return true
	}
	if cached != nil {
		for hk, hv := range cached.Headers {
			w.Header().Set(hk, hv)
		}
		w.Header().Set("X-Mockctl-Idempotent-Replay", "true")
		w.WriteHeader(cached.StatusCode)
		_, _ = w.Write(cached.Body)
		return true
	}
	return false
}

// SaveIdempotentResponse captures successful mutation results into the cache.
func (e *RuntimeEngine) SaveIdempotentResponse(r *http.Request, reqBytes []byte, statusCode int, headers http.Header, respBytes []byte) {
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		key = r.Header.Get("X-Idempotency-Key")
	}
	if key != "" {
		e.idemCache.Store(r.Method, r.URL.Path, key, reqBytes, statusCode, headers, respBytes)
	}
}
