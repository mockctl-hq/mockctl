//go:build integration

package app

import (
	"encoding/base64"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServe_NegativeFieldProjection_Omission(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	_, body := doRequest(t, "GET", base+"/orders", nil, nil)
	all := decodeArray(t, body)
	if len(all) == 0 {
		t.Fatal("expected pre-seeded orders")
	}
	id, _ := all[0]["id"].(string)

	for _, query := range []string{"?_omit=price", "?fields=-price"} {
		resp, projected := doRequest(t, "GET", base+"/orders/"+id+query, nil, nil)
		assertStatus(t, resp, 200)
		obj := decodeObject(t, projected)
		if _, ok := obj["price"]; ok {
			t.Errorf("%s: expected price omitted, got %v", query, obj)
		}
		if _, ok := obj["id"]; !ok {
			t.Errorf("%s: expected id preserved, got %v", query, obj)
		}
	}
}

func TestServe_OpenAPI_DeprecatedProperty_WarningHeader(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Deprecated Property
  version: 1.0.0
paths:
  /orders:
    post:
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                name:
                  type: string
                legacyField:
                  type: string
                  deprecated: true
      responses:
        "201":
          description: Created
`
	base, _ := startServer(t, spec)

	resp, _ := doJSON(t, "POST", base+"/orders", `{"name":"X","legacyField":"old"}`, nil)
	assertStatus(t, resp, 201)
	if hdr := resp.Header.Get("X-Mockctl-Deprecated-Properties"); !strings.Contains(hdr, "legacyField") {
		t.Errorf("expected X-Mockctl-Deprecated-Properties to include legacyField, got %q", hdr)
	}
}

func TestServe_DynamicBodyOverride_HeaderAndQuery(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec)

	resp, body := doRequest(t, "GET", base+"/orders", nil, map[string]string{"Prefer": `body={"custom":"data"}`})
	assertStatus(t, resp, 200)
	if obj := decodeObject(t, body); obj["custom"] != "data" {
		t.Errorf("expected Prefer body override, got %v", obj)
	}

	q := url.QueryEscape(`{"custom":"from-query"}`)
	resp, body = doRequest(t, "GET", base+"/orders?__body="+q, nil, nil)
	assertStatus(t, resp, 200)
	if obj := decodeObject(t, body); obj["custom"] != "from-query" {
		t.Errorf("expected query body override, got %v", obj)
	}
}

func TestServe_ExternalValue_URI_Resolution(t *testing.T) {
	dir := t.TempDir()
	fixture := `{"role":"admin","active":true}`
	if err := os.WriteFile(filepath.Join(dir, "fixture.json"), []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	spec := `
openapi: 3.0.3
info:
  title: External Value
  version: 1.0.0
paths:
  /profile:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
              examples:
                main:
                  externalValue: './fixture.json'
`
	base, _ := startServer(t, spec)

	resp, body := doRequest(t, "GET", base+"/profile", nil, nil)
	assertStatus(t, resp, 200)
	if obj := decodeObject(t, body); obj["role"] != "admin" {
		t.Errorf("expected externalValue fixture content, got %s", string(body))
	}
}

func TestServe_BinaryResponse_Base64_AutoDecoding(t *testing.T) {
	pngMagic := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	spec := `
openapi: 3.0.3
info:
  title: Base64 Binary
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
              example: "` + base64.StdEncoding.EncodeToString(pngMagic) + `"
`
	base, _ := startServer(t, spec)

	resp, body := doRequest(t, "GET", base+"/avatar", nil, map[string]string{"Accept": "image/png"})
	assertStatus(t, resp, 200)
	if string(body) != string(pngMagic) {
		t.Errorf("expected decoded PNG magic %x, got %x", pngMagic, body)
	}
}
