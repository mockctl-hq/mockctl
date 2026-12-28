//go:build integration

package app

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func TestServe_RFC9112_Header_ControlChar_Sanitization(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec)
	port := base[strings.LastIndex(base, ":")+1:]

	conn, err := net.Dial("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = conn.Close() }()
	_, _ = fmt.Fprintf(conn, "GET /orders HTTP/1.1\r\nHost: x\r\nX-Injected: val\x00evil\r\nConnection: close\r\n\r\n")

	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("expected 400 for control characters in header, got %d", resp.StatusCode)
	}
}

func TestServe_ReverseProxy_Forwarded_AbsoluteURL_Synthesis(t *testing.T) {
	base, _ := startServer(t, smokeSpec)
	fwd := map[string]string{
		"X-Forwarded-Proto": "https",
		"X-Forwarded-Host":  "api.company.com",
	}

	resp, _ := doJSON(t, "POST", base+"/orders", `{"name":"Forwarded"}`, fwd)
	assertStatus(t, resp, 201)
	if loc := resp.Header.Get("Location"); !strings.HasPrefix(loc, "https://api.company.com/") {
		t.Errorf("expected absolute forwarded Location, got %q", loc)
	}

	resp, _ = doRequest(t, "GET", base+"/orders?limit=2", nil, fwd)
	assertStatus(t, resp, 200)
	if link := resp.Header.Get("Link"); !strings.Contains(link, "https://api.company.com/") {
		t.Errorf("expected absolute forwarded Link, got %q", link)
	}
}

func TestServe_RFC9110_ContentNegotiation_Specificity_TieBreaking(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Specificity
  version: 1.0.0
paths:
  /data:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  kind:
                    type: string
            application/xml:
              schema:
                type: object
                properties:
                  kind:
                    type: string
`
	base, _ := startServer(t, spec)
	resp, _ := doRequest(t, "GET", base+"/data", nil, map[string]string{
		"Accept": "application/*;q=0.9, application/json;q=0.9",
	})
	assertStatus(t, resp, 200)
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("expected specific application/json to win tie, got %q", ct)
	}
}

func TestServe_OpenAPI_ResponseHeaders_SchemaSynthesis(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Header Synthesis Wide
  version: 1.0.0
paths:
  /meta:
    get:
      responses:
        "200":
          description: OK
          headers:
            X-Count:
              schema:
                type: integer
            X-Kind:
              schema:
                type: string
                enum: [alpha, beta]
            X-Id:
              schema:
                type: string
                format: uuid
`
	base, _ := startServer(t, spec)
	resp, _ := doRequest(t, "GET", base+"/meta", nil, map[string]string{"Origin": "http://localhost:3000"})
	assertStatus(t, resp, 200)

	if _, err := strconv.Atoi(resp.Header.Get("X-Count")); err != nil {
		t.Errorf("expected integer X-Count, got %q", resp.Header.Get("X-Count"))
	}
	if kind := resp.Header.Get("X-Kind"); kind != "alpha" && kind != "beta" {
		t.Errorf("expected enum X-Kind, got %q", kind)
	}
	if id := resp.Header.Get("X-Id"); !strings.Contains(id, "-") {
		t.Errorf("expected UUID X-Id, got %q", id)
	}
	expose := strings.ToLower(resp.Header.Get("Access-Control-Expose-Headers"))
	for _, h := range []string{"x-count", "x-kind", "x-id"} {
		if !strings.Contains(expose, h) {
			t.Errorf("expected %s exposed in CORS, got %q", h, expose)
		}
	}
}

func TestServe_Protocols_RFC9110_IfRange_Validation_And_Fallback(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: If Range
  version: 1.0.0
paths:
  /invoice:
    get:
      responses:
        "200":
          description: OK
          content:
            application/pdf:
              schema:
                type: string
                format: binary
`
	base, _ := startServer(t, spec)

	first, _ := doRequest(t, "GET", base+"/invoice", nil, map[string]string{"Accept": "application/pdf"})
	etag := first.Header.Get("ETag")
	if etag == "" {
		t.Fatal("expected ETag")
	}

	matched, body := doRequest(t, "GET", base+"/invoice", nil, map[string]string{
		"Accept": "application/pdf", "Range": "bytes=0-9", "If-Range": etag,
	})
	assertStatus(t, matched, http.StatusPartialContent)
	if len(body) != 10 {
		t.Errorf("expected 10 range bytes, got %d", len(body))
	}

	fallback, fullBody := doRequest(t, "GET", base+"/invoice", nil, map[string]string{
		"Accept": "application/pdf", "Range": "bytes=0-9", "If-Range": `"stale-etag"`,
	})
	assertStatus(t, fallback, 200)
	if len(fullBody) <= 10 {
		t.Errorf("expected full representation on If-Range mismatch, got %d bytes", len(fullBody))
	}
}

func TestServe_Protocols_RFC9111_Client_NoCache_Conditional_Bypass(t *testing.T) {
	base, _ := startServer(t, mustReadFile(t, "testdata/manual_specs/02-stateful-crud.yaml"))
	id := firstProductID(t, base)

	first, _ := doRequest(t, "GET", base+"/api/v1/products/"+id, nil, nil)
	etag := first.Header.Get("ETag")

	resp, body := doRequest(t, "GET", base+"/api/v1/products/"+id, nil, map[string]string{
		"If-None-Match": etag,
		"Cache-Control": "no-cache",
	})
	assertStatus(t, resp, 200)
	if len(body) == 0 {
		t.Error("expected full body on hard refresh")
	}
}

func TestServe_Protocols_RFC9110_AcceptCharset_ISO88591_Transcoding(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Charset API
  version: 1.0.0
paths:
  /text:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  message:
                    type: string
              example:
                message: "café"
`
	base, _ := startServer(t, spec)
	resp, body := doRequest(t, "GET", base+"/text", nil, map[string]string{"Accept-Charset": "iso-8859-1"})
	assertStatus(t, resp, 200)
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(strings.ToLower(ct), "iso-8859-1") {
		t.Errorf("expected iso-8859-1 charset, got %q", ct)
	}
	found := false
	for _, b := range body {
		if b == 0xE9 { // é in ISO-8859-1
			found = true
		}
	}
	if !found {
		t.Errorf("expected ISO-8859-1 encoded é (0xE9), got %x", body)
	}
}

func TestServe_Protocols_RFC9110_AcceptEncoding_Quality_And_Forbidden_Rejection(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec)
	resp, _ := doRequest(t, "GET", base+"/orders", nil, map[string]string{
		"Accept-Encoding": "identity;q=0, *;q=0",
	})
	assertStatus(t, resp, http.StatusNotAcceptable)
}
