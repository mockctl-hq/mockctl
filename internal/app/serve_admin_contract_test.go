//go:build integration

package app

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// batch6FakeClock is a frozen shared.Clock for deterministic timestamps.
type batch6FakeClock struct{ now time.Time }

func (c batch6FakeClock) Now() time.Time                         { return c.now }
func (c batch6FakeClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// Batch 3 Step A regression tests (V-027-03/V-027-04/V-027-05/V2-027-13/V2-027-14).

func TestServe_AdminContract_AcceptVersionRequired(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, body := doRequest(t, "GET", base+"/__mockctl/requests", nil, map[string]string{
		"Authorization":  "Bearer " + testAdminToken,
		"Accept-Version": "",
	})
	assertStatus(t, resp, http.StatusBadRequest)
	if !strings.Contains(string(body), `"code":"BAD_REQUEST"`) {
		t.Errorf("expected BAD_REQUEST envelope, got: %s", string(body))
	}

	// Health carve-out needs no version header.
	resp, _ = doRequest(t, "GET", base+"/__mockctl/health", nil, map[string]string{"Accept-Version": ""})
	assertStatus(t, resp, http.StatusOK)
}

func TestServe_AdminContract_ContentType415(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, body := doRequest(t, "POST", base+"/__mockctl/reset", strings.NewReader("plain-text-body"), map[string]string{
		"Authorization":  "Bearer " + testAdminToken,
		"Accept-Version": "v1",
		"Content-Type":   "text/plain",
	})
	assertStatus(t, resp, http.StatusUnsupportedMediaType)
	if !strings.Contains(string(body), `"code":"UNSUPPORTED_MEDIA_TYPE"`) {
		t.Errorf("expected UNSUPPORTED_MEDIA_TYPE envelope, got: %s", string(body))
	}

	// JSON bodies pass the contract guard.
	resp, _ = doJSON(t, "POST", base+"/__mockctl/reset", `{}`, nil)
	assertStatus(t, resp, http.StatusOK)
}

func TestServe_AdminContract_UnknownRouteEnvelope404(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, body := doRequest(t, "GET", base+"/__mockctl/does-not-exist", nil, nil)
	assertStatus(t, resp, http.StatusNotFound)
	if !strings.Contains(string(body), `"code":"NOT_FOUND"`) || !strings.Contains(string(body), `"success":false`) {
		t.Errorf("expected NOT_FOUND error envelope (not plain-text mux 404), got: %s", string(body))
	}
}

func TestAdminRateLimiter_Burst100(t *testing.T) {
	lim := newAdminRateLimiter()
	for i := 0; i < 100; i++ {
		if !lim.allow("127.0.0.1") {
			t.Fatalf("request %d within burst expected allowed", i+1)
		}
	}
	if lim.allow("127.0.0.1") {
		t.Fatal("expected request 101 within the same window to be rate limited")
	}
	if !lim.allow("203.0.113.9") {
		t.Error("different client key should have its own bucket")
	}
}

// Batch 3 (V-027-08/V9-027-01): pagination contract on /__mockctl/requests —
// limit capped at 100, page slicing, createdAt_desc sorting.
func TestServe_AdminPagination_RequestsPageLimitSort(t *testing.T) {
	spec := `
openapi: 3.0.0
info:
  title: Page API
  version: 1.0.0
paths:
  /items:
    get:
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  ok:
                    type: boolean
                    example: true
`
	base, _ := startServer(t, spec)
	for i := 0; i < 3; i++ {
		resp, _ := doRequest(t, "GET", base+"/items", nil, nil)
		assertStatus(t, resp, http.StatusOK)
	}

	// limit is capped at 100 (PKS-027 §4): asking for 999 reports limit=100.
	_, body := doRequest(t, "GET", base+"/__mockctl/requests?limit=999", nil, nil)
	obj := decodeObject(t, body)
	data, _ := obj["data"].(map[string]any)
	if data["limit"] != float64(100) {
		t.Errorf("expected limit capped at 100, got %v", data["limit"])
	}
	if data["total"] == float64(0) {
		t.Errorf("expected total > 0, got %v", data["total"])
	}

	// page=2 with limit=2 returns the remaining entries.
	_, body = doRequest(t, "GET", base+"/__mockctl/requests?limit=2&page=2", nil, nil)
	obj = decodeObject(t, body)
	data, _ = obj["data"].(map[string]any)
	if data["page"] != float64(2) || data["count"] != float64(1) {
		t.Errorf("expected page 2 with 1 entry (of 3), got page=%v count=%v", data["page"], data["count"])
	}

	// sort=createdAt_desc orders newest first.
	_, body = doRequest(t, "GET", base+"/__mockctl/requests?limit=100&sort=createdAt_desc", nil, nil)
	obj = decodeObject(t, body)
	data, _ = obj["data"].(map[string]any)
	entries, _ := data["requests"].([]any)
	if len(entries) >= 2 {
		first, _ := entries[0].(map[string]any)["timestamp"].(string)
		last, _ := entries[len(entries)-1].(map[string]any)["timestamp"].(string)
		if first < last {
			t.Errorf("expected descending timestamps, first=%s last=%s", first, last)
		}
	}
}

// Batch 3 (V5-027-02 canonical): explicit method guards — DLQ retry is
// POST-only (side effect), /__mockctl/requests is GET/DELETE only.
func TestServe_AdminMethodGuards(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, body := doRequest(t, "GET", base+"/__mockctl/webhooks/dlq/some-id/retry", nil, nil)
	assertStatus(t, resp, http.StatusMethodNotAllowed)
	if !strings.Contains(string(body), `"code":"METHOD_NOT_ALLOWED"`) {
		t.Errorf("expected METHOD_NOT_ALLOWED envelope, got: %s", string(body))
	}

	resp, _ = doJSON(t, "POST", base+"/__mockctl/requests", `{}`, nil)
	assertStatus(t, resp, http.StatusMethodNotAllowed)

	resp, _ = doRequest(t, "POST", base+"/__mockctl/metrics", nil, nil)
	assertStatus(t, resp, http.StatusMethodNotAllowed)
}

// Batch 6 (PKS-029 §3.3): business timestamps (tx createdAt/updatedAt) come
// from the injected ServeOptions.Clock, so a frozen clock is deterministic.
func TestServe_TxTimestampsUseInjectedClock(t *testing.T) {
	frozen := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	base, hs := startServer(t, txOrdersSpec, func(o *ServeOptions) {
		o.EmptyStore = true
		o.Clock = batch6FakeClock{now: frozen}
	})

	resp, _ := doJSON(t, "POST", base+"/__mockctl/tx", `{"operations":[{"op":"insert","collection":"orders","data":{"id":"ts1","name":"TS","stock":5}}]}`, nil)
	assertStatus(t, resp, http.StatusOK)

	// Verify at the store level: GET responses are schema-projected and may
	// omit createdAt/updatedAt when the collection schema lacks them.
	doc, err := hs.memoryStore.Get(context.Background(), "orders", "ts1")
	if err != nil {
		t.Fatalf("get stored doc: %v", err)
	}
	want := frozen.Format(time.RFC3339)
	if doc["createdAt"] != want {
		t.Errorf("expected createdAt=%s from injected clock, got %v", want, doc["createdAt"])
	}
	if doc["updatedAt"] != want {
		t.Errorf("expected updatedAt=%s from injected clock, got %v", want, doc["updatedAt"])
	}
}

// EDL-062 extension: the inbound webhook receiver is mock surface — external
// senders cannot hold a Mockctl admin token, so no Authorization and no
// Accept-Version are required (HMAC verification still applies when a
// secret is configured). Regression test for the Batch 6 follow-up.
func TestServe_WebhookReceiverIsMockSurface(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	// Loopback, no token, no Accept-Version (explicit empty values suppress
	// harness auto-injection): must be accepted as mock traffic.
	resp, _ := doRequest(t, "POST", base+"/__mockctl/webhooks/receive/order.completed",
		strings.NewReader(`{"event":"order.completed"}`),
		map[string]string{
			"Content-Type":   "application/json",
			"Authorization":  "",
			"Accept-Version": "",
		})
	assertStatus(t, resp, http.StatusOK)

	// Simulated external sender (forwarded IP): still mock surface, not
	// admin-gated, so no 401/403.
	resp, _ = doRequest(t, "POST", base+"/__mockctl/webhooks/receive/order.completed",
		strings.NewReader(`{"event":"order.completed"}`),
		map[string]string{
			"Content-Type":    "application/json",
			"Authorization":   "",
			"Accept-Version":  "",
			"X-Forwarded-For": "203.0.113.9",
		})
	assertStatus(t, resp, http.StatusOK)
}

func TestServe_AdminCORS_PreflightEvenWithNoCORS(t *testing.T) {
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) { o.NoCORS = true })

	resp, _ := doRequest(t, "OPTIONS", base+"/__mockctl/reset", nil, map[string]string{
		"Origin":                        "https://dashboard.example.com",
		"Access-Control-Request-Method": "POST",
	})
	assertStatus(t, resp, http.StatusNoContent)
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("expected admin CORS Allow-Origin *, got %q", got)
	}
	if got := resp.Header.Get("Access-Control-Allow-Methods"); !strings.Contains(got, "DELETE") || !strings.Contains(got, "OPTIONS") {
		t.Errorf("expected fixed admin Allow-Methods, got %q", got)
	}
	if got := resp.Header.Get("Access-Control-Allow-Headers"); !strings.Contains(got, "Authorization") {
		t.Errorf("expected Authorization in Allow-Headers, got %q", got)
	}
}
