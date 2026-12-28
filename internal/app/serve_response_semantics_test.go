//go:build integration

package app

import (
	"regexp"
	"strings"
	"testing"
)

func TestServe_Gzip_MinThreshold_And_BinaryBypass(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Gzip Threshold
  version: 1.0.0
paths:
  /small:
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
  /img:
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

	resp, _ := doRequest(t, "GET", base+"/small", nil, map[string]string{"Accept-Encoding": "gzip"})
	assertStatus(t, resp, 200)
	if ce := resp.Header.Get("Content-Encoding"); ce != "" {
		t.Errorf("expected small payload uncompressed, got %q", ce)
	}

	resp, _ = doRequest(t, "GET", base+"/img", nil, map[string]string{"Accept-Encoding": "gzip", "Accept": "image/png"})
	assertStatus(t, resp, 200)
	if ce := resp.Header.Get("Content-Encoding"); ce != "" {
		t.Errorf("expected binary media bypass, got %q", ce)
	}
}

func TestServe_RFC9110_ResetContent_205_ZeroBody_Omission(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Reset Content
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
                  type: object
                  properties:
                    id:
                      type: string
  /orders/{orderId}:
    delete:
      parameters:
        - name: orderId
          in: path
          required: true
          schema:
            type: string
      responses:
        "205":
          description: Reset Content
`
	base, _ := startServer(t, spec)
	_, body := doRequest(t, "GET", base+"/orders", nil, nil)
	all := decodeArray(t, body)
	if len(all) == 0 {
		t.Fatal("expected pre-seeded orders")
	}
	id, _ := all[0]["id"].(string)

	resp, delBody := doRequest(t, "DELETE", base+"/orders/"+id, nil, nil)
	assertStatus(t, resp, 205)
	if len(delBody) != 0 {
		t.Errorf("expected zero-length 205 body, got %d bytes", len(delBody))
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		t.Errorf("expected no Content-Type on 205, got %q", ct)
	}
}

func TestServe_ResponseHeaders_DynamicSynthesis_FromSchema(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Header Synthesis
  version: 1.0.0
paths:
  /dynamic:
    get:
      responses:
        "200":
          description: OK
          headers:
            X-Request-Id:
              schema:
                type: string
                format: uuid
`
	base, _ := startServer(t, spec)
	resp, _ := doRequest(t, "GET", base+"/dynamic", nil, nil)
	assertStatus(t, resp, 200)

	got := resp.Header.Get("X-Request-Id")
	if !regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`).MatchString(got) {
		t.Errorf("expected synthesized UUID header, got %q", got)
	}
}

func TestServe_RFC7807_ProblemDetails_XML_Negotiation(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Problem XML
  version: 1.0.0
paths:
  /orders:
    post:
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              required: [name]
              properties:
                name:
                  type: string
      responses:
        "400":
          description: Bad Request
`
	base, _ := startServer(t, spec, func(o *ServeOptions) { o.Strict = true })
	resp, body := doJSON(t, "POST", base+"/orders", `{}`, map[string]string{"Accept": "application/problem+xml"})
	assertStatus(t, resp, 400)
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "application/problem+xml") {
		t.Errorf("expected problem+xml content type, got %q", ct)
	}
	if text := string(body); !strings.Contains(text, `xmlns="urn:ietf:rfc:7807"`) {
		t.Errorf("expected RFC 7807 XML namespace, got %s", text)
	}
}

func TestServe_QueryParam_Style_Explode_Deserialization_Matrix(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Style Matrix
  version: 1.0.0
paths:
  /matrix:
    get:
      parameters:
        - name: color
          in: query
          style: pipeDelimited
          schema:
            type: array
            items:
              type: string
        - name: user
          in: query
          style: deepObject
          explode: true
          schema:
            type: object
            properties:
              name:
                type: string
      responses:
        "200":
          description: OK
`
	base, _ := startServer(t, spec, func(o *ServeOptions) { o.Strict = true })
	resp, _ := doRequest(t, "GET", base+"/matrix?color=blue|black&user[name]=John", nil, nil)
	assertStatus(t, resp, 200)
}
