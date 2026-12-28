//go:build integration

package app

import (
	"net/http"
	"strings"
	"testing"
)

func TestServe_UnmatchedRoute_FuzzyDiagnostic_Suggestion_404(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec)

	resp, body := doRequest(t, "GET", base+"/order", nil, nil)
	assertStatus(t, resp, http.StatusNotFound)
	text := string(body)
	if !strings.Contains(text, "Did you mean") || !strings.Contains(text, "/orders") {
		t.Errorf("expected fuzzy route suggestion for /orders, got %s", text)
	}
}

func TestServe_VerificationGate_Status_And_MaxTimes_Assertions(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	for i := 0; i < 2; i++ {
		resp, _ := doJSON(t, "POST", base+"/orders", `{"name":"Verify Order"}`, nil)
		assertStatus(t, resp, 201)
	}

	resp, _ := doRequest(t, "GET", base+"/__mockctl/verify?method=POST&path=/orders&status=201&times=2", nil, nil)
	assertStatus(t, resp, 200)

	resp, _ = doRequest(t, "GET", base+"/__mockctl/verify?method=POST&path=/orders&status=201&max_times=0", nil, nil)
	assertStatus(t, resp, http.StatusPreconditionFailed)
}
