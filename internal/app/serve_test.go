package app

import (
	"net/url"
	"strings"
	"testing"
)

const smokeSpec = `
openapi: 3.0.3
info:
  title: Smoke API
  version: 1.0.0
paths:
  /orders:
    get:
      operationId: listOrders
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Order"
    post:
      operationId: createOrder
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/OrderInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Order"
  /orders/{orderId}:
    get:
      operationId: getOrder
      parameters:
        - name: orderId
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Order"
components:
  schemas:
    Order:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        price:
          type: number
    OrderInput:
      type: object
      required: [name]
      properties:
        name:
          type: string
        price:
          type: number
`

const strictHeaderSpec = `
openapi: 3.0.3
info:
  title: Strict Smoke
  version: 1.0.0
paths:
  /secure:
    get:
      operationId: getSecure
      parameters:
        - name: X-Api-Key
          in: header
          required: true
          schema:
            type: string
      responses:
        "200":
          description: OK
`

// TestServe_Smoke exercises the harness across the main capability areas with
// one representative scenario each (Section 16 rows in comments).
func TestServe_Smoke(t *testing.T) {
	tests := []struct {
		name   string
		spec   string
		mutate func(*ServeOptions)
		check  func(t *testing.T, base string, hs *HeadlessServer)
	}{
		{
			name: "TestServe_AntiCaching_Headers", // #12
			check: func(t *testing.T, base string, _ *HeadlessServer) {
				resp, _ := doRequest(t, "GET", base+"/orders", nil, nil)
				assertStatus(t, resp, 200)
				if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-cache") || !strings.Contains(cc, "no-store") {
					t.Errorf("expected anti-caching Cache-Control, got %q", cc)
				}
			},
		},
		{
			name: "TestServe_TrailingSlash_Normalized", // #17
			check: func(t *testing.T, base string, _ *HeadlessServer) {
				resp, _ := doRequest(t, "GET", base+"/orders/", nil, nil)
				assertStatus(t, resp, 200)
			},
		},
		{
			name: "TestServe_HEAD_Method_Support", // #20
			check: func(t *testing.T, base string, _ *HeadlessServer) {
				resp, body := doRequest(t, "HEAD", base+"/orders", nil, nil)
				assertStatus(t, resp, 200)
				if len(body) != 0 {
					t.Errorf("expected empty HEAD body, got %d bytes", len(body))
				}
			},
		},
		{
			name: "TestServe_201Created_LocationHeader", // #22
			check: func(t *testing.T, base string, _ *HeadlessServer) {
				resp, body := doJSON(t, "POST", base+"/orders", `{"name":"Smoke Order","price":9.99}`, nil)
				assertStatus(t, resp, 201)
				assertNonEmptyHeader(t, resp, "Location")
				if id, _ := decodeObject(t, body)["id"].(string); id == "" {
					t.Errorf("expected generated id, got %s", string(body))
				}
			},
		},
		{
			name: "TestServe_RFC7240_PreferHeader", // #35
			check: func(t *testing.T, base string, _ *HeadlessServer) {
				resp, _ := doRequest(t, "GET", base+"/orders", nil, map[string]string{"Prefer": "code=404"})
				assertStatus(t, resp, 404)
			},
		},
		{
			name: "TestServe_QueryPagination_Slicing", // #45
			check: func(t *testing.T, base string, _ *HeadlessServer) {
				resp, body := doRequest(t, "GET", base+"/orders?limit=2", nil, nil)
				assertStatus(t, resp, 200)
				if got := len(decodeArray(t, body)); got != 2 {
					t.Errorf("expected 2 sliced records, got %d", got)
				}
			},
		},
		{
			name: "TestServe_Stateful_GlobalSearch_Query", // #76
			check: func(t *testing.T, base string, _ *HeadlessServer) {
				_, body := doRequest(t, "GET", base+"/orders", nil, nil)
				all := decodeArray(t, body)
				if len(all) == 0 {
					t.Fatal("expected pre-seeded orders")
				}
				name, _ := all[0]["name"].(string)
				id, _ := all[0]["id"].(string)
				_, filtered := doRequest(t, "GET", base+"/orders?q="+url.QueryEscape(name), nil, nil)
				found := false
				for _, rec := range decodeArray(t, filtered) {
					if rec["id"] == id {
						found = true
					}
				}
				if !found {
					t.Errorf("search for %q did not return record %q", name, id)
				}
			},
		},
		{
			name:   "TestServe_StrictMode_RequiredHeaders", // #29
			spec:   strictHeaderSpec,
			mutate: func(o *ServeOptions) { o.Strict = true },
			check: func(t *testing.T, base string, _ *HeadlessServer) {
				resp, _ := doRequest(t, "GET", base+"/secure", nil, nil)
				assertStatus(t, resp, 400)
			},
		},
		{
			name: "TestServe_ManagementEndpoints", // #48
			check: func(t *testing.T, base string, _ *HeadlessServer) {
				for _, path := range []string{"/__mockctl/health", "/__mockctl/spec", "/__mockctl/routes"} {
					resp, _ := doRequest(t, "GET", base+path, nil, nil)
					assertStatus(t, resp, 200)
				}
				resp, _ := doRequest(t, "POST", base+"/__mockctl/reset", nil, nil)
				assertStatus(t, resp, 200)
			},
		},
		{
			name:   "TestServe_EmptyCollection_ArraySerialization", // #70
			mutate: func(o *ServeOptions) { o.EmptyStore = true },
			check: func(t *testing.T, base string, _ *HeadlessServer) {
				resp, body := doRequest(t, "GET", base+"/orders", nil, nil)
				assertStatus(t, resp, 200)
				if strings.TrimSpace(string(body)) != "[]" {
					t.Errorf("expected empty JSON array [], got %s", string(body))
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			spec := tc.spec
			if spec == "" {
				spec = smokeSpec
			}
			var mutate []func(*ServeOptions)
			if tc.mutate != nil {
				mutate = append(mutate, tc.mutate)
			}
			base, hs := startServer(t, spec, mutate...)
			tc.check(t, base, hs)
		})
	}
}
