//go:build integration

package app

import (
	"net/http"
	"strings"
	"testing"
)

func TestServe_HealthCheck_GracefulShutdown_ReadinessDrain_503(t *testing.T) {
	base, hs := startServer(t, simpleOrdersSpec)

	resp, _ := doRequest(t, "GET", base+"/__mockctl/health", nil, nil)
	assertStatus(t, resp, http.StatusOK)

	hs.SetDraining(true)

	resp, body := doRequest(t, "GET", base+"/__mockctl/health", nil, nil)
	assertStatus(t, resp, http.StatusServiceUnavailable)
	if !strings.Contains(string(body), "draining") {
		t.Errorf("expected draining status body, got %s", string(body))
	}
}

func TestServe_Kubernetes_Liveness_And_Readiness_Probes(t *testing.T) {
	base, hs := startServer(t, simpleOrdersSpec)

	resp, _ := doRequest(t, "GET", base+"/__mockctl/health/live", nil, nil)
	assertStatus(t, resp, http.StatusOK)
	resp, _ = doRequest(t, "GET", base+"/__mockctl/health/ready", nil, nil)
	assertStatus(t, resp, http.StatusOK)

	hs.SetDraining(true)

	resp, _ = doRequest(t, "GET", base+"/__mockctl/health/live", nil, nil)
	assertStatus(t, resp, http.StatusOK)
	resp, _ = doRequest(t, "GET", base+"/__mockctl/health/ready", nil, nil)
	assertStatus(t, resp, http.StatusServiceUnavailable)
}
