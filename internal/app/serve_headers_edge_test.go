//go:build integration

package app

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestServe_RFC9110_ResponseHeader_CaseInsensitive_Deduplication(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Header Dedup
  version: 1.0.0
paths:
  /hdr:
    get:
      responses:
        "200":
          description: OK
          headers:
            X-Request-Id:
              schema:
                type: string
              example: spec-value
`
	base, _ := startServer(t, spec, func(o *ServeOptions) {
		o.CustomHeaders = []string{"x-request-id: cli-value"}
	})
	resp, _ := doRequest(t, "GET", base+"/hdr", nil, nil)
	assertStatus(t, resp, 200)

	values := resp.Header.Values("X-Request-Id")
	if len(values) != 1 {
		t.Fatalf("expected a single canonical X-Request-Id header, got %v", values)
	}
	if values[0] != "cli-value" {
		t.Errorf("expected CLI header to take precedence, got %q", values[0])
	}
}

func TestServe_RFC9110_304_Representation_Header_Cleansing(t *testing.T) {
	base, _ := startServer(t, mustReadFile(t, "testdata/manual_specs/02-stateful-crud.yaml"))
	id := firstProductID(t, base)

	first, _ := doRequest(t, "GET", base+"/api/v1/products/"+id, nil, nil)
	etag := first.Header.Get("ETag")
	if etag == "" {
		t.Fatal("expected ETag")
	}

	resp, body := doRequest(t, "GET", base+"/api/v1/products/"+id, nil, map[string]string{"If-None-Match": etag})
	assertStatus(t, resp, http.StatusNotModified)
	if len(body) != 0 {
		t.Errorf("expected zero 304 body, got %d bytes", len(body))
	}
	for _, header := range []string{"Content-Type", "Content-Length", "Content-Encoding", "Transfer-Encoding"} {
		if got := resp.Header.Get(header); got != "" {
			t.Errorf("expected %s stripped on 304, got %q", header, got)
		}
	}
}

func TestServe_RFC7240_Prefer_Return_Minimal_And_Representation(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, body := doJSON(t, "POST", base+"/orders", `{"name":"Minimal"}`, map[string]string{"Prefer": "return=minimal"})
	assertStatus(t, resp, http.StatusNoContent)
	if len(body) != 0 {
		t.Errorf("expected empty minimal body, got %d bytes", len(body))
	}
	if got := resp.Header.Get("Preference-Applied"); !strings.Contains(got, "return=minimal") {
		t.Errorf("expected Preference-Applied return=minimal, got %q", got)
	}

	resp, body = doJSON(t, "POST", base+"/orders", `{"name":"Representation"}`, map[string]string{"Prefer": "return=representation"})
	assertStatus(t, resp, http.StatusCreated)
	if len(body) == 0 {
		t.Error("expected full representation body")
	}
	if got := resp.Header.Get("Preference-Applied"); !strings.Contains(got, "return=representation") {
		t.Errorf("expected Preference-Applied return=representation, got %q", got)
	}
}

func TestServe_RFC9110_IfModifiedSince_FutureDate_ClockSkew_200OK(t *testing.T) {
	base, _ := startServer(t, mustReadFile(t, "testdata/manual_specs/02-stateful-crud.yaml"))
	id := firstProductID(t, base)

	future := time.Now().Add(24 * time.Hour).UTC().Format(http.TimeFormat)
	resp, body := doRequest(t, "GET", base+"/api/v1/products/"+id, nil, map[string]string{"If-Modified-Since": future})
	assertStatus(t, resp, 200)
	if len(body) == 0 {
		t.Error("expected full body for ignored future If-Modified-Since")
	}
}
