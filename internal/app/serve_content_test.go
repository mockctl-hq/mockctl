//go:build integration

package app

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const collectionItemsSpec = `
openapi: 3.0.3
info:
  title: Items API
  version: 1.0.0
paths:
  /items:
    get:
      parameters:
        - name: tags
          in: query
          explode: true
          schema:
            type: array
            items:
              type: string
        - name: status
          in: query
          schema:
            type: string
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Item"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Item"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Item"
components:
  schemas:
    Item:
      type: object
      properties:
        id:
          type: string
        status:
          type: string
        tags:
          type: array
          items:
            type: string
`

func TestServe_QueryParam_BracketAndArrayStyles(t *testing.T) {
	base, _ := startServer(t, collectionItemsSpec)

	resp, body := doJSON(t, "POST", base+"/items", `{"status":"active","tags":["admin","dev"]}`, nil)
	assertStatus(t, resp, 201)
	id, _ := decodeObject(t, body)["id"].(string)

	for _, query := range []string{"tags[]=admin", "filter[status]=active"} {
		resp, body := doRequest(t, "GET", base+"/items?"+query, nil, nil)
		assertStatus(t, resp, 200)
		found := false
		for _, rec := range decodeArray(t, body) {
			if rec["id"] == id {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: expected record %q in filtered collection, got %s", query, id, string(body))
		}
	}
}

func TestServe_RFC3339_UTC_TimestampSerialization(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Timestamps API
  version: 1.0.0
paths:
  /times:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  ts:
                    type: string
                    format: date-time
                  d:
                    type: string
                    format: date
`
	base, _ := startServer(t, spec)
	resp, body := doRequest(t, "GET", base+"/times", nil, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)
	if ts, _ := obj["ts"].(string); !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$`).MatchString(ts) {
		t.Errorf("expected RFC 3339 UTC date-time, got %q", ts)
	}
	if d, _ := obj["d"].(string); !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`).MatchString(d) {
		t.Errorf("expected YYYY-MM-DD date, got %q", d)
	}
}

func TestServe_CustomGlobalHeaders_Flag(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec, func(o *ServeOptions) {
		o.CustomHeaders = []string{"X-Tenant: Corp", "X-Env: Test"}
	})
	resp, _ := doRequest(t, "GET", base+"/orders", nil, nil)
	assertStatus(t, resp, 200)
	assertHeader(t, resp, "X-Tenant", "Corp")
	assertHeader(t, resp, "X-Env", "Test")
}

func TestServe_Caching_Vary_Origin_AcceptEncoding_Header(t *testing.T) {
	base, _ := startServer(t, smokeSpec)
	resp, _ := doRequest(t, "GET", base+"/orders", nil, map[string]string{
		"Origin":          "http://localhost:3000",
		"Accept-Encoding": "gzip",
	})
	assertStatus(t, resp, 200)
	vary := strings.ToLower(resp.Header.Get("Vary"))
	for _, token := range []string{"origin", "accept-encoding"} {
		if !strings.Contains(vary, token) {
			t.Errorf("expected Vary to include %q, got %q", token, vary)
		}
	}
}

func TestServe_RFC7807_ProblemDetails_Formatting(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Problem API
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
          content:
            application/problem+json:
              schema:
                type: object
                properties:
                  type:
                    type: string
                  title:
                    type: string
                  status:
                    type: integer
                  detail:
                    type: string
`
	base, _ := startServer(t, spec, func(o *ServeOptions) { o.Strict = true })
	resp, body := doJSON(t, "POST", base+"/orders", `{}`, map[string]string{"Accept": "application/problem+json"})
	assertStatus(t, resp, 400)
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "application/problem+json") {
		t.Errorf("expected problem+json content type, got %q", ct)
	}
	obj := decodeObject(t, body)
	for _, field := range []string{"type", "title", "status", "detail"} {
		if _, ok := obj[field]; !ok {
			t.Errorf("expected RFC 7807 field %q, got %v", field, obj)
		}
	}
}

func TestServe_RFC9110_Range_PartialContent_206(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Range API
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
	resp, body := doRequest(t, "GET", base+"/invoice", nil, map[string]string{
		"Range":  "bytes=0-15",
		"Accept": "application/pdf",
	})

	assertStatus(t, resp, http.StatusPartialContent)
	contentRange := resp.Header.Get("Content-Range")
	if !strings.HasPrefix(contentRange, "bytes 0-15/") {
		t.Errorf("expected Content-Range bytes 0-15/TOTAL, got %q", contentRange)
	}
	if len(body) != 16 {
		t.Errorf("expected 16 range bytes, got %d", len(body))
	}
	if total, err := strconv.Atoi(strings.TrimPrefix(contentRange, "bytes 0-15/")); err == nil && total <= 16 {
		t.Errorf("expected total larger than range, got %d", total)
	}
}
