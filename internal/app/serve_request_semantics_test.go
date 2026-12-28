//go:build integration

package app

import (
	"bufio"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fullCrudSpec = `
openapi: 3.0.3
info:
  title: Full CRUD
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
    get:
      parameters:
        - name: orderId
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: OK
    post:
      parameters:
        - name: orderId
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: OK
    put:
      parameters:
        - name: orderId
          in: path
          required: true
          schema:
            type: string
      requestBody:
        content:
          application/json:
            schema:
              type: object
      responses:
        "200":
          description: OK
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

func TestServe_HTTP_Method_Tunneling_Override(t *testing.T) {
	base, _ := startServer(t, fullCrudSpec)
	_, body := doRequest(t, "GET", base+"/orders", nil, nil)
	all := decodeArray(t, body)
	if len(all) < 2 {
		t.Fatalf("expected at least 2 pre-seeded orders, got %d", len(all))
	}
	id1, _ := all[0]["id"].(string)
	id2, _ := all[1]["id"].(string)

	resp, _ := doJSON(t, "POST", base+"/orders/"+id1, ``, map[string]string{"X-HTTP-Method-Override": "DELETE"})
	assertStatus(t, resp, http.StatusNoContent)

	resp, _ = doJSON(t, "POST", base+"/orders/"+id2+"?_method=PUT", `{"name":"Tunneled Update"}`, nil)
	assertStatus(t, resp, 200)
}

func TestServe_QueryParam_CaseInsensitive_Matching(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Case Query
  version: 1.0.0
paths:
  /users:
    get:
      parameters:
        - name: userId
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
                  $ref: "#/components/schemas/User"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/User"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
        userId:
          type: string
`
	base, _ := startServer(t, spec, func(o *ServeOptions) { o.CaseInsensitiveQuery = true })

	resp, body := doJSON(t, "POST", base+"/users", `{"userId":"10"}`, nil)
	assertStatus(t, resp, 201)
	createdID, _ := decodeObject(t, body)["id"].(string)

	resp, body = doRequest(t, "GET", base+"/users?UserId=10", nil, nil)
	assertStatus(t, resp, 200)
	found := false
	for _, rec := range decodeArray(t, body) {
		if rec["id"] == createdID {
			found = true
		}
	}
	if !found {
		t.Errorf("expected UserId to match userId parameter, got %s", string(body))
	}
}

func TestServe_RFC9112_RequestSmuggling_DualLengthEncoding_Rejection(t *testing.T) {
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) { o.Strict = true })
	port := base[strings.LastIndex(base, ":")+1:]

	conn, err := net.Dial("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = conn.Close() }()
	_, _ = conn.Write([]byte("POST /orders HTTP/1.1\r\nHost: x\r\nContent-Length: 10\r\nTransfer-Encoding: chunked\r\n\r\n0\r\n\r\n"))

	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("expected 400 for conflicting Content-Length/Transfer-Encoding, got %d", resp.StatusCode)
	}
}

func TestServe_StaticDir_CWE548_DirectoryListing_Forbidden(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "secret.txt"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}

	base, _ := startServer(t, simpleOrdersSpec, func(o *ServeOptions) { o.StaticDir = dir })

	resp, _ := doRequest(t, "GET", base+"/assets/", nil, nil)
	assertStatus(t, resp, http.StatusNotFound)

	resp, _ = doRequest(t, "GET", base+"/assets/secret.txt", nil, nil)
	assertStatus(t, resp, 200)
}

func TestServe_Wildcard_MIME_MediaType_ContentNegotiation(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Wildcard MIME
  version: 1.0.0
paths:
  /anything:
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
`
	base, _ := startServer(t, spec)
	for _, accept := range []string{"application/*", "*/*"} {
		resp, _ := doRequest(t, "GET", base+"/anything", nil, map[string]string{"Accept": accept})
		assertStatus(t, resp, 200)
	}
}

func TestServe_Expect100Continue_FastFail_MaxBodyBytes(t *testing.T) {
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) { o.MaxBodyBytes = 64 })

	body := strings.Repeat("x", 500)
	resp, _ := doRequest(t, "POST", base+"/orders", strings.NewReader(body), map[string]string{
		"Content-Type": "application/json",
		"Expect":       "100-continue",
	})
	assertStatus(t, resp, http.StatusExpectationFailed)
}
