//go:build integration

package app

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// firstProductID returns the primary key of the first pre-seeded product.
func firstProductID(t *testing.T, base string) string {
	t.Helper()
	resp, body := doRequest(t, "GET", base+"/api/v1/products", nil, nil)
	assertStatus(t, resp, 200)
	all := decodeArray(t, body)
	if len(all) == 0 {
		t.Fatal("expected pre-seeded products")
	}
	// Use the unique map key: business fields like productId may repeat across pre-seeded records.
	if id, ok := all[0]["id"].(string); ok && id != "" {
		return id
	}
	return fmt.Sprint(all[0]["productId"])
}

func TestServe_HTTPDate_LastModified_IfModifiedSince_304(t *testing.T) {
	base, _ := startServer(t, mustReadFile(t, "testdata/manual_specs/02-stateful-crud.yaml"))
	id := firstProductID(t, base)

	first, _ := doRequest(t, "GET", base+"/api/v1/products/"+id, nil, nil)
	assertStatus(t, first, 200)
	lastModified := first.Header.Get("Last-Modified")
	if lastModified == "" {
		t.Fatal("expected Last-Modified header")
	}

	second, body := doRequest(t, "GET", base+"/api/v1/products/"+id, nil, map[string]string{"If-Modified-Since": lastModified})
	assertStatus(t, second, http.StatusNotModified)
	if len(body) != 0 {
		t.Errorf("expected zero-length 304 body, got %d bytes", len(body))
	}
}

func TestServe_HTTPDate_IfUnmodifiedSince_412Precondition(t *testing.T) {
	base, _ := startServer(t, mustReadFile(t, "testdata/manual_specs/02-stateful-crud.yaml"))
	id := firstProductID(t, base)

	resp, _ := doJSON(t, "PUT", base+"/api/v1/products/"+id, `{"name":"Stale Update"}`, map[string]string{
		"If-Unmodified-Since": "Mon, 01 Jan 2001 00:00:00 GMT",
	})
	assertStatus(t, resp, http.StatusPreconditionFailed)
}

func TestServe_PathParams_RFC6570_Matrix_And_Label_Styles(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Matrix Label
  version: 1.0.0
paths:
  /users/{id}:
    get:
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: OK
`
	base, _ := startServer(t, spec)
	for _, path := range []string{"/users;id=123", "/users.123"} {
		resp, _ := doRequest(t, "GET", base+path, nil, nil)
		assertStatus(t, resp, 200)
	}
}

func TestServe_QueryParam_PipeAndSpace_DelimitedStyles(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Delimited Styles
  version: 1.0.0
paths:
  /search:
    get:
      parameters:
        - name: roles
          in: query
          style: pipeDelimited
          schema:
            type: array
            items:
              type: string
        - name: tags
          in: query
          style: spaceDelimited
          schema:
            type: array
            items:
              type: string
      responses:
        "200":
          description: OK
`
	base, _ := startServer(t, spec, func(o *ServeOptions) { o.Strict = true })
	resp, _ := doRequest(t, "GET", base+"/search?roles=a|b&tags=x%20y", nil, nil)
	assertStatus(t, resp, 200)
}

func TestServe_StaticDir_FileServing(t *testing.T) {
	dir := t.TempDir()
	payload := []byte("fake-png-bytes")
	if err := os.WriteFile(filepath.Join(dir, "avatar.png"), payload, 0600); err != nil {
		t.Fatal(err)
	}

	base, _ := startServer(t, simpleOrdersSpec, func(o *ServeOptions) { o.StaticDir = dir })

	resp, body := doRequest(t, "GET", base+"/avatar.png", nil, nil)
	assertStatus(t, resp, 200)
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "image/png") {
		t.Errorf("expected image/png content type, got %q", ct)
	}
	if string(body) != string(payload) {
		t.Errorf("expected exact file bytes, got %q", string(body))
	}

	resp, _ = doRequest(t, "GET", base+"/missing.txt", nil, nil)
	assertStatus(t, resp, http.StatusNotFound)
}

func TestServe_RFC8594_Sunset_Header_Simulation(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Sunset API
  version: 1.0.0
paths:
  /legacy:
    get:
      deprecated: true
      x-sunset: "2026-12-31T23:59:59Z"
      responses:
        "200":
          description: OK
`
	base, _ := startServer(t, spec)
	resp, _ := doRequest(t, "GET", base+"/legacy", nil, nil)
	assertStatus(t, resp, 200)
	assertHeader(t, resp, "Deprecation", "@true")

	sunset, err := time.Parse(time.RFC3339, "2026-12-31T23:59:59Z")
	if err != nil {
		t.Fatal(err)
	}
	assertHeader(t, resp, "Sunset", sunset.UTC().Format(http.TimeFormat))
}

func TestServe_OpenAPI_AllowReserved_QueryParamDecoding(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Allow Reserved
  version: 1.0.0
paths:
  /proxy:
    get:
      parameters:
        - name: target
          in: query
          allowReserved: true
          schema:
            type: string
      responses:
        "200":
          description: OK
`
	base, _ := startServer(t, spec, func(o *ServeOptions) { o.Strict = true })
	resp, _ := doRequest(t, "GET", base+"/proxy?target=https://api.com/v1:auth", nil, nil)
	assertStatus(t, resp, 200)
}

func TestServe_ContentDisposition_BinaryFileDownload(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Download API
  version: 1.0.0
paths:
  /invoices/{id}/pdf:
    get:
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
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

	resp, _ := doRequest(t, "GET", base+"/invoices/123/pdf", nil, map[string]string{"Accept": "application/pdf"})
	assertStatus(t, resp, 200)
	cd := resp.Header.Get("Content-Disposition")
	if !strings.HasPrefix(cd, "attachment;") || !strings.Contains(cd, "filename=") {
		t.Errorf("expected attachment Content-Disposition, got %q", cd)
	}

	resp, _ = doRequest(t, "GET", base+"/invoices/123/pdf", nil, map[string]string{
		"Accept": "application/pdf", "Prefer": "disposition=inline",
	})
	if cd := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "inline") {
		t.Errorf("expected inline override, got %q", cd)
	}
}

func TestServe_OpenAPI_XML_Serialization(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: XML API
  version: 1.0.0
paths:
  /orders:
    get:
      responses:
        "200":
          description: OK
          content:
            application/xml:
              schema:
                $ref: "#/components/schemas/Order"
components:
  schemas:
    Order:
      type: object
      xml:
        name: order
      properties:
        id:
          type: string
          xml:
            attribute: true
        items:
          type: array
          xml:
            wrapped: true
          items:
            type: string
            xml:
              name: item
`
	base, _ := startServer(t, spec)
	resp, body := doRequest(t, "GET", base+"/orders", nil, map[string]string{"Accept": "application/xml"})
	assertStatus(t, resp, 200)
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "application/xml") {
		t.Errorf("expected application/xml, got %q", ct)
	}
	text := string(body)
	if !strings.Contains(text, "<order") {
		t.Errorf("expected <order> root element, got %s", text)
	}
	if !strings.Contains(text, "id=") {
		t.Errorf("expected xml.attribute id, got %s", text)
	}
}

func TestServe_HTTP_Redirect_LocationHeader(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Redirect API
  version: 1.0.0
paths:
  /go:
    get:
      responses:
        "302":
          description: Redirect
`
	base, _ := startServer(t, spec)
	req, err := http.NewRequest("GET", base+"/go?__code=302", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Prefer", `location=https://example.com/dest`)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("redirect request: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	assertStatus(t, resp, http.StatusFound)
	assertHeader(t, resp, "Location", "https://example.com/dest")
	if len(body) == 0 {
		t.Error("expected minimal redirect body")
	}
}

func TestServe_RFC9110_ETag_WeakComparison_And_List(t *testing.T) {
	base, _ := startServer(t, mustReadFile(t, "testdata/manual_specs/02-stateful-crud.yaml"))
	id := firstProductID(t, base)

	first, _ := doRequest(t, "GET", base+"/api/v1/products/"+id, nil, nil)
	etag := first.Header.Get("ETag")
	if etag == "" {
		t.Fatal("expected ETag")
	}

	resp, _ := doRequest(t, "GET", base+"/api/v1/products/"+id, nil, map[string]string{
		"If-None-Match": `"other", W/` + etag,
	})
	if resp.StatusCode != http.StatusNotModified {
		t.Fatalf("expected 304 for weak ETag match: first=%q second=%q client=%q got %d",
			etag, resp.Header.Get("ETag"), `"other", W/`+etag, resp.StatusCode)
	}
}

func TestServe_RFC9110_IfMatch_StrongComparisonRejection(t *testing.T) {
	base, _ := startServer(t, mustReadFile(t, "testdata/manual_specs/02-stateful-crud.yaml"))
	id := firstProductID(t, base)

	resp, _ := doJSON(t, "PUT", base+"/api/v1/products/"+id, `{"name":"Weak ETag Update"}`, map[string]string{
		"If-Match": `W/"weak-value"`,
	})
	assertStatus(t, resp, http.StatusPreconditionFailed)
}
