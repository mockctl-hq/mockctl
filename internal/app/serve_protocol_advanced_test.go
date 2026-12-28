//go:build integration

package app

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
)

func rawKeepAliveRequest(t *testing.T, conn net.Conn, br *bufio.Reader, host, path string) *http.Response {
	t.Helper()
	req := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nConnection: keep-alive\r\n\r\n", path, host)
	if _, err := conn.Write([]byte(req)); err != nil {
		t.Fatalf("write request: %v", err)
	}
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatalf("read response on persistent connection: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp
}

func TestServe_Watcher_ZeroDowntime_KeepAlive(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec)
	host := strings.TrimPrefix(base, "http://")

	conn, err := net.Dial("tcp", host)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = conn.Close() }()
	br := bufio.NewReader(conn)

	if resp := rawKeepAliveRequest(t, conn, br, host, "/orders"); resp.StatusCode != 200 {
		t.Fatalf("first request: expected 200, got %d", resp.StatusCode)
	}

	resp, _ := doRequest(t, "POST", base+"/__mockctl/reload", nil, nil)
	assertStatus(t, resp, 200)

	// Same TCP connection must still serve after the router swap.
	if resp := rawKeepAliveRequest(t, conn, br, host, "/orders"); resp.StatusCode != 200 {
		t.Errorf("keep-alive connection dropped across reload: %d", resp.StatusCode)
	}
}

func TestServe_HTTP2_Cleartext_H2C_Multiplexing(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec)

	tr := &http.Transport{}
	tr.Protocols = new(http.Protocols)
	tr.Protocols.SetUnencryptedHTTP2(true)
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr}

	resp, err := client.Get(base + "/orders")
	if err != nil {
		t.Fatalf("h2c request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.ProtoMajor != 2 {
		t.Errorf("expected HTTP/2 response, got %s", resp.Proto)
	}
	if resp.StatusCode != 200 {
		t.Errorf("expected 200 over h2c, got %d", resp.StatusCode)
	}
}

func TestServe_RFC8288_LinkHeader_QueryFilter_Preservation(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, _ := doRequest(t, "GET", base+"/orders?price_gte=0&sort=price:desc&limit=2", nil, nil)
	assertStatus(t, resp, 200)

	link := resp.Header.Get("Link")
	if link == "" {
		t.Fatal("expected RFC 8288 Link header for paginated response")
	}
	if !strings.Contains(link, "rel=\"next\"") {
		t.Errorf("expected next link, got %q", link)
	}
	if !strings.Contains(link, "price_gte=0") {
		t.Errorf("expected filter preserved in Link, got %q", link)
	}
	if !strings.Contains(link, "sort=price") {
		t.Errorf("expected sort preserved in Link, got %q", link)
	}
}

func TestServe_RFC9111_VaryHeader_DynamicToken_Merging(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Vary Merge
  version: 1.0.0
paths:
  /orders:
    get:
      responses:
        "200":
          description: OK
          headers:
            Vary:
              schema:
                type: string
                example: Accept-Language
          content:
            application/json:
              schema:
                type: array
                items:
                  type: object
                  properties:
                    id:
                      type: string
`
	base, _ := startServer(t, spec)
	resp, _ := doRequest(t, "GET", base+"/orders", nil, map[string]string{
		"Origin":          "http://localhost:3000",
		"Accept-Encoding": "gzip",
	})
	assertStatus(t, resp, 200)

	vary := strings.ToLower(resp.Header.Get("Vary"))
	for _, token := range []string{"accept-language", "origin", "accept-encoding"} {
		if !strings.Contains(vary, token) {
			t.Errorf("expected Vary to include %q, got %q", token, vary)
		}
		if strings.Count(vary, token) != 1 {
			t.Errorf("expected %q exactly once in Vary, got %q", token, vary)
		}
	}
}

func TestServe_RFC9110_Accept_QualityFactor_QWeight_Resolution(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Q Weight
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
		"Accept": "application/xml;q=0.9, application/json;q=0.8",
	})
	assertStatus(t, resp, 200)
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "xml") {
		t.Errorf("expected XML to win on q=0.9, got %q", ct)
	}
}
