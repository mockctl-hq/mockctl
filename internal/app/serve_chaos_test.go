//go:build integration

package app

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// #95
func TestServe_Chaos_RetryAfter_Header_429_503(t *testing.T) {
	for _, code := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			base, _ := startServer(t, smokeSpec, func(o *ServeOptions) {
				o.ErrorRate = 100
				o.ErrorCode = code
				o.ErrorCodeSet = true
			})
			resp, _ := doRequest(t, "GET", base+"/orders", nil, nil)
			assertStatus(t, resp, code)
			if got := resp.Header.Get("Retry-After"); got != "1" {
				t.Errorf("expected Retry-After: 1, got %q", got)
			}
		})
	}
}

// #103
func TestServe_Chaos_TCP_Socket_Reset_Disconnect(t *testing.T) {
	base, _ := startServer(t, smokeSpec)
	client := &http.Client{Timeout: 3 * time.Second}

	expectReset := func(t *testing.T, req *http.Request) {
		t.Helper()
		resp, err := client.Do(req)
		if err == nil {
			if resp != nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
			}
			t.Errorf("expected connection reset/close, got successful response")
		}
	}

	req, _ := http.NewRequest(http.MethodGet, base+"/orders?__error=disconnect", nil)
	expectReset(t, req)

	req, _ = http.NewRequest(http.MethodGet, base+"/orders", nil)
	req.Header.Set("Prefer", "error=disconnect")
	expectReset(t, req)
}

// #130
func TestServe_PerRequest_Latency_ChaosOverride(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	start := time.Now()
	resp, _ := doRequest(t, "GET", base+"/orders?__delay=2000", nil, nil)
	elapsed := time.Since(start)
	assertStatus(t, resp, 200)
	if elapsed < 1900*time.Millisecond {
		t.Errorf("expected ~2s latency for targeted request, got %v", elapsed)
	}

	start = time.Now()
	resp, _ = doRequest(t, "GET", base+"/orders", nil, nil)
	elapsed = time.Since(start)
	assertStatus(t, resp, 200)
	if elapsed > 100*time.Millisecond {
		t.Errorf("expected subsequent request to be fast, got %v", elapsed)
	}
}

// #154
func TestServe_Chaos_RFC9264_RateLimit_Headers(t *testing.T) {
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) {
		o.ErrorRate = 100
		o.ErrorCode = http.StatusTooManyRequests
		o.ErrorCodeSet = true
	})

	resp, _ := doRequest(t, "GET", base+"/orders", nil, nil)
	assertStatus(t, resp, http.StatusTooManyRequests)

	for header, want := range map[string]string{
		"RateLimit-Limit":     "",
		"RateLimit-Remaining": "0",
		"RateLimit-Reset":     "1",
		"Retry-After":         "1",
	} {
		got := resp.Header.Get(header)
		if got == "" {
			t.Errorf("expected %s header", header)
		} else if want != "" && got != want {
			t.Errorf("%s: expected %q, got %q", header, want, got)
		}
	}
}

// #175
func TestServe_Chaos_ProgressiveSlowDrip_Flusher(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	_, normal := doRequest(t, "GET", base+"/orders", nil, nil)

	start := time.Now()
	resp, body := doRequest(t, "GET", base+"/orders?__drip=20", nil, nil)
	elapsed := time.Since(start)
	assertStatus(t, resp, 200)

	if string(body) != string(normal) {
		t.Errorf("drip response differs: %d bytes vs %d", len(body), len(normal))
	}
	// 64-byte chunks, 20ms apart: any multi-chunk body takes at least ~80ms.
	if elapsed < 80*time.Millisecond {
		t.Errorf("expected progressive drip delay, got %v for %d bytes", elapsed, len(body))
	}
}

// #222
func TestServe_Chaos_Response_Truncation_Hijacker(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, err := http.Get(base + "/orders?__error=truncate")
	if err != nil {
		t.Fatalf("expected partial response, got request error: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	data, readErr := io.ReadAll(resp.Body)
	if readErr == nil {
		t.Errorf("expected truncated body read error, got complete body")
	}
	if !strings.Contains(string(data), "truncated_payload_start") {
		t.Errorf("expected partial payload before disconnect, got %q", string(data))
	}
}

// #299
func TestServe_Chaos_Dynamic_Patch_Reconfiguration(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, _ := doJSON(t, "PATCH", base+"/__mockctl/chaos", `{"error_rate":100,"latency_ms":200}`, nil)
	assertStatus(t, resp, 200)

	start := time.Now()
	resp, _ = doRequest(t, "GET", base+"/orders", nil, nil)
	elapsed := time.Since(start)
	if resp.StatusCode < 500 {
		t.Errorf("expected injected error, got %d", resp.StatusCode)
	}
	if elapsed < 190*time.Millisecond {
		t.Errorf("expected ~200ms injected latency, got %v", elapsed)
	}

	resp, _ = doJSON(t, "PATCH", base+"/__mockctl/chaos", `{"error_rate":0,"latency_ms":0}`, nil)
	assertStatus(t, resp, 200)

	start = time.Now()
	resp, _ = doRequest(t, "GET", base+"/orders", nil, nil)
	elapsed = time.Since(start)
	assertStatus(t, resp, 200)
	if elapsed > 100*time.Millisecond {
		t.Errorf("expected reconfiguration to clear latency, got %v", elapsed)
	}
}

// #301
func TestServe_Webhook_Asynchronous_Delivery_Exponential_Backoff(t *testing.T) {
	arrivals := make(chan time.Time, 8)
	var count atomic.Int32

	base, _ := startServer(t, callbackSpec)

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrivals <- time.Now()
		if count.Add(1) <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(target.Close)

	resp, _ := doJSON(t, "POST", base+"/checkout", `{"callbackUrl":"`+target.URL+`"}`, map[string]string{
		"Prefer": "callback=paymentFailed",
	})
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected callback operation success, got %d", resp.StatusCode)
	}

	times := make([]time.Time, 0, 3)
	for len(times) < 3 {
		select {
		case at := <-arrivals:
			times = append(times, at)
		case <-time.After(5 * time.Second):
			t.Fatalf("expected 3 delivery attempts, got %d", len(times))
		}
	}

	if gap := times[1].Sub(times[0]); gap < 450*time.Millisecond {
		t.Errorf("expected ~500ms backoff after first failure, got %v", gap)
	}
	if gap := times[2].Sub(times[1]); gap < 900*time.Millisecond {
		t.Errorf("expected ~1000ms backoff after second failure, got %v", gap)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_, body := doRequest(t, "GET", base+"/__mockctl/webhooks", nil, nil)
		for _, raw := range decodeAdminArray(t, body) {
			rec := raw
			if rec["target_url"] != target.URL {
				continue
			}
			if attempts, _ := rec["attempts"].(float64); attempts != 3 {
				t.Errorf("expected 3 recorded attempts, got %v", rec["attempts"])
			}
			if status, _ := rec["status_code"].(float64); status != http.StatusOK {
				t.Errorf("expected final 200, got %v", rec["status_code"])
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Error("expected webhook history record for target")
}
