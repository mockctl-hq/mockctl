//go:build integration

package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestServe_Protocols_RFC9110_Multipart_Byte_Range_Requests(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Multi Range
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
		"Accept": "application/pdf",
		"Range":  "bytes=0-10, 20-30",
	})

	assertStatus(t, resp, http.StatusPartialContent)
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "multipart/byteranges; boundary=") {
		t.Fatalf("expected multipart/byteranges content type, got %q", ct)
	}
	text := string(body)
	if got := strings.Count(text, "Content-Range: bytes"); got < 2 {
		t.Errorf("expected 2 Content-Range parts, got %d: %s", got, text)
	}
	if !strings.Contains(text, ct[len("multipart/byteranges; boundary="):]) {
		t.Errorf("expected body boundary to match header %q", ct)
	}
}

func TestServe_Protocols_SSE_Comment_Heartbeat_Keeps_Alive(t *testing.T) {
	base, _ := startServer(t, sseSpec)

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", base+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Prefer", "sse-live, sse-heartbeat=100ms")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("sse request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body) // ends when the context deadline cancels the stream
	if !strings.Contains(string(raw), ": ping") {
		t.Errorf("expected heartbeat comment frames, got %q", string(raw))
	}
}

func TestServe_Protocols_RFC9111_Cache_Age_And_SWR_Simulation(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec)
	resp, _ := doRequest(t, "GET", base+"/orders", nil, map[string]string{
		"Prefer": `age=120, cache-control="max-age=60, stale-while-revalidate=120"`,
	})
	assertStatus(t, resp, 200)
	assertHeader(t, resp, "Age", "120")
	cc := resp.Header.Get("Cache-Control")
	if !strings.Contains(cc, "max-age=60") || !strings.Contains(cc, "stale-while-revalidate=120") {
		t.Errorf("expected full cache-control override, got %q", cc)
	}
}

func TestServe_Protocols_MultiHop_Redirect_Chains_And_Loops(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec)

	resp, err := harnessHTTPClient.Get(base + "/orders?__redirect_hops=3")
	if err != nil {
		t.Fatalf("follow hop chain: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("expected chain to terminate at 200, got %d", resp.StatusCode)
	}

	loopClient := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	resp, err = loopClient.Get(base + "/orders?__redirect_loop=true")
	if err != nil {
		t.Fatalf("loop request: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Errorf("expected loop to keep redirecting (302), got %d", resp.StatusCode)
	}
}

func TestServe_Protocols_CaseInsensitive_Route_Path_Matching(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec, func(o *ServeOptions) { o.CaseInsensitiveRoutes = true })
	resp, _ := doRequest(t, "GET", base+"/ORDERS", nil, nil)
	assertStatus(t, resp, 200)
}

func TestServe_Protocols_RFC9530_Digest_Header_Validation(t *testing.T) {
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) { o.Strict = true })
	const body = `{"name":"Digest Body"}`

	sum := sha256.Sum256([]byte(body))
	good := "sha-256=" + base64.StdEncoding.EncodeToString(sum[:])

	resp, _ := doJSON(t, "POST", base+"/orders", body, map[string]string{"Digest": good})
	assertStatus(t, resp, 201)

	resp, _ = doJSON(t, "POST", base+"/orders", body, map[string]string{"Digest": "sha-256=AAAA"})
	assertStatus(t, resp, http.StatusBadRequest)
}

func TestServe_QueryParam_Aliases_XAliases_Mapping(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Aliases
  version: 1.0.0
paths:
  /items:
    get:
      parameters:
        - name: q
          in: query
          x-aliases: ["searchTerm"]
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
        name:
          type: string
`
	base, _ := startServer(t, spec, func(o *ServeOptions) { o.Strict = true })

	_, created := doJSON(t, "POST", base+"/items", `{"name":"phone"}`, nil)
	id, _ := decodeObject(t, created)["id"].(string)

	resp, body := doRequest(t, "GET", base+"/items?searchTerm=phone", nil, nil)
	assertStatus(t, resp, 200)
	found := false
	for _, rec := range decodeArray(t, body) {
		if rec["id"] == id {
			found = true
		}
	}
	if !found {
		t.Errorf("expected searchTerm alias to filter via q, got %s", string(body))
	}
}
