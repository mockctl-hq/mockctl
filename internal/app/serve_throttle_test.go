//go:build integration

package app

import (
	"net/http"
	"testing"
	"time"
)

func TestServe_StandardizedNetworkThrottlingPresets(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec, func(o *ServeOptions) { o.Throttle = "lte" })

	start := time.Now()
	resp, _ := doRequest(t, "GET", base+"/orders", nil, nil)
	elapsed := time.Since(start)
	assertStatus(t, resp, 200)
	if elapsed < 40*time.Millisecond {
		t.Errorf("expected lte throttle latency (~50ms), took %v", elapsed)
	}

	client := &http.Client{Timeout: 2 * time.Second}
	_, err := client.Get(base + "/orders?__throttle=offline")
	if err == nil {
		t.Error("expected simulated offline to sever the connection")
	}
}

func TestServe_Protocols_TokenBucket_RateLimiter_And_429_Emission(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec, func(o *ServeOptions) {
		o.RateLimit = 10
		o.RateLimitBurst = 5
	})

	ok, limited := 0, 0
	retryAfter := ""
	rateLimitHeader := ""
	for i := 0; i < 15; i++ {
		resp, _ := doRequest(t, "GET", base+"/orders", nil, nil)
		switch resp.StatusCode {
		case http.StatusOK:
			ok++
		case http.StatusTooManyRequests:
			limited++
			retryAfter = resp.Header.Get("Retry-After")
			rateLimitHeader = resp.Header.Get("RateLimit-Limit")
		}
	}

	if ok < 5 || ok > 8 {
		t.Errorf("expected ~5 burst requests to pass, got %d", ok)
	}
	if limited == 0 {
		t.Error("expected at least one 429 after the burst was exhausted")
	}
	if retryAfter == "" {
		t.Error("expected Retry-After on 429 responses")
	}
	if rateLimitHeader == "" {
		t.Error("expected RFC 9264 RateLimit-Limit on 429 responses")
	}
}
