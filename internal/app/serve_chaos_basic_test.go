//go:build integration

package app

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestServe_ContextCancellation_ChaosDelay(t *testing.T) {
	base, hs := startServer(t, simpleOrdersSpec, func(o *ServeOptions) { o.DelayMs = 5000 })

	client := &http.Client{Timeout: 50 * time.Millisecond}
	start := time.Now()
	_, err := client.Get(base + "/orders")
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected request to be cancelled by client timeout")
	}
	if elapsed > time.Second {
		t.Errorf("expected immediate abort on cancellation, took %v", elapsed)
	}

	start = time.Now()
	if err := hs.Shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("handler did not abort after cancellation; shutdown took %v", elapsed)
	}
}

func TestServe_WebSocket_Upgrade_426_Rejection(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec)

	resp, _ := doRequest(t, "GET", base+"/orders", nil, map[string]string{
		"Connection": "Upgrade",
		"Upgrade":    "websocket",
	})
	assertStatus(t, resp, http.StatusUpgradeRequired)
	if got := resp.Header.Get("Upgrade"); got != "" {
		t.Errorf("expected empty Upgrade header, got %q", got)
	}
}
