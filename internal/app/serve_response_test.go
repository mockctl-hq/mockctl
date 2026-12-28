//go:build integration

package app

import (
	"bytes"
	"net/http"
	"testing"
)

const ordersCollectionSpec = `
openapi: 3.0.3
info:
  title: Response API
  version: 1.0.0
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
                  $ref: "#/components/schemas/Order"
  /orders/{orderId}:
    delete:
      parameters:
        - name: orderId
          in: path
          required: true
          schema:
            type: string
      responses:
        "204":
          description: Deleted
components:
  schemas:
    Order:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
`

func TestServe_Strict204_NoContent_ZeroBody(t *testing.T) {
	base, _ := startServer(t, ordersCollectionSpec)

	_, body := doRequest(t, "GET", base+"/orders", nil, nil)
	all := decodeArray(t, body)
	if len(all) == 0 {
		t.Fatal("expected pre-seeded orders")
	}
	id, _ := all[0]["id"].(string)

	resp, delBody := doRequest(t, "DELETE", base+"/orders/"+id, nil, nil)
	assertStatus(t, resp, http.StatusNoContent)
	if len(delBody) != 0 {
		t.Errorf("expected zero-length 204 body, got %d bytes", len(delBody))
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		t.Errorf("expected no Content-Type on 204, got %q", ct)
	}
}

func TestServe_SpecDefined_ResponseHeaders(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Header API
  version: 1.0.0
paths:
  /stats:
    get:
      responses:
        "200":
          description: OK
          headers:
            X-Total-Count:
              schema:
                type: integer
              example: 42
          content:
            application/json:
              schema:
                type: object
                properties:
                  ok:
                    type: boolean
`
	base, _ := startServer(t, spec)

	resp, _ := doRequest(t, "GET", base+"/stats", nil, nil)
	assertStatus(t, resp, 200)
	assertHeader(t, resp, "X-Total-Count", "42")
}

func TestServe_ConditionalRequest_304NotModified(t *testing.T) {
	base, _ := startServer(t, ordersCollectionSpec)

	first, _ := doRequest(t, "GET", base+"/orders", nil, nil)
	assertStatus(t, first, 200)
	etag := first.Header.Get("ETag")
	if etag == "" {
		t.Fatal("expected ETag on 200 response")
	}

	second, body := doRequest(t, "GET", base+"/orders", nil, map[string]string{"If-None-Match": etag})
	assertStatus(t, second, http.StatusNotModified)
	if len(body) != 0 {
		t.Errorf("expected zero-length 304 body, got %d bytes", len(body))
	}
}

func TestServe_OpenAPI_DefaultResponse_Fallback(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Default Response API
  version: 1.0.0
paths:
  /fallback:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  ok:
                    type: boolean
        default:
          description: Error fallback
          content:
            application/json:
              schema:
                type: object
                properties:
                  error:
                    type: string
`
	base, _ := startServer(t, spec)

	resp, body := doRequest(t, "GET", base+"/fallback", nil, map[string]string{"Prefer": "code=418"})
	assertStatus(t, resp, 418)
	if _, ok := decodeObject(t, body)["error"]; !ok {
		t.Errorf("expected default response schema with 'error', got %s", string(body))
	}
}

func TestServe_BinaryResponse(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Binary API
  version: 1.0.0
paths:
  /avatar:
    get:
      responses:
        "200":
          description: OK
          content:
            image/png:
              schema:
                type: string
                format: binary
`
	base, _ := startServer(t, spec)

	resp, body := doRequest(t, "GET", base+"/avatar", nil, map[string]string{"Accept": "image/png"})
	assertStatus(t, resp, 200)
	if ct := resp.Header.Get("Content-Type"); !bytes.HasPrefix([]byte(ct), []byte("image/png")) {
		t.Errorf("expected image/png content type, got %q", ct)
	}
	pngMagic := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	if !bytes.HasPrefix(body, pngMagic) {
		head := body
		if len(head) > 8 {
			head = head[:8]
		}
		t.Errorf("expected valid PNG header, got %x", head)
	}
}
