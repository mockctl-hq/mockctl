//go:build integration

package app

import (
	"path/filepath"
	"testing"
)

func TestServe_Directory_MultiSpec_Unified_Mounting(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "manual_specs", "multi_service")
	base, _ := startServerFromPath(t, dir)

	resp, _ := doRequest(t, "GET", base+"/billing/v1/invoices", nil, nil)
	assertStatus(t, resp, 200)

	resp, _ = doJSON(t, "POST", base+"/auth/v1/login", `{}`, nil)
	assertStatus(t, resp, 200)
}

func TestServe_LenientBasePath_DualRoute_Mounting(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Lenient Base
  version: 1.0.0
servers:
  - url: http://localhost:8080/api/v1
paths:
  /orders:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  type: object
                  properties:
                    id:
                      type: string
`
	base, _ := startServer(t, spec, func(o *ServeOptions) { o.LenientBasePath = true })

	respPrefixed, prefixedBody := doRequest(t, "GET", base+"/api/v1/orders", nil, nil)
	assertStatus(t, respPrefixed, 200)

	respRoot, rootBody := doRequest(t, "GET", base+"/orders", nil, nil)
	assertStatus(t, respRoot, 200)

	if string(prefixedBody) != string(rootBody) {
		t.Errorf("expected identical payloads on dual routes:\n%s\n%s", string(prefixedBody), string(rootBody))
	}
}
