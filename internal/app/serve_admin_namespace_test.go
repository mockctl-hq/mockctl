//go:build integration

package app

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// TestServe_ReservedAdminNamespaceSpecRejected is a regression test for
// V-027-01 (PKS-027 §1): a spec defining a route under /__mockctl/ must fail
// at startup instead of shadowing admin endpoints.
func TestServe_ReservedAdminNamespaceSpecRejected(t *testing.T) {
	spec := `
openapi: 3.0.0
info:
  title: Collision API
  version: 1.0.0
paths:
  /__mockctl/reset:
    post:
      responses:
        '200':
          description: OK
`
	opts := DefaultServeOptions()
	opts.SpecPath = writeSpec(t, spec)
	opts.Port = 0
	opts.Host = "127.0.0.1"
	opts.Quiet = true
	opts.Seed = 42

	if _, err := NewHeadlessServer(context.Background(), opts); err == nil {
		t.Fatal("expected startup to reject reserved-namespace spec, got nil error")
	} else if !strings.Contains(err.Error(), "/__mockctl/reset") {
		t.Errorf("expected error to mention reserved route, got %v", err)
	}
}

// TestServe_SimilarPrefixRouteSimulated is a regression test for V2-027-15:
// /__mockctl-custom is a legitimate user route (no trailing-slash namespace
// match) and must reach the mock engine, not the admin mux.
func TestServe_SimilarPrefixRouteSimulated(t *testing.T) {
	spec := `
openapi: 3.0.0
info:
  title: Similar Prefix API
  version: 1.0.0
paths:
  /__mockctl-custom:
    get:
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  message:
                    type: string
                    example: "custom-ok"
`
	base, _ := startServer(t, spec)
	resp, body := doRequest(t, http.MethodGet, base+"/__mockctl-custom", nil, nil)
	assertStatus(t, resp, http.StatusOK)
	if !strings.Contains(string(body), "custom-ok") {
		t.Errorf("expected simulated mock response, got: %s", string(body))
	}
}
