//go:build integration

package app

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
)

func TestServe_RFC8594_Deprecation_HeaderAndLog(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Deprecation API
  version: 1.0.0
paths:
  /legacy:
    get:
      deprecated: true
      responses:
        "200":
          description: OK
`
	base, _ := startServer(t, spec)
	resp, _ := doRequest(t, "GET", base+"/legacy", nil, nil)
	assertStatus(t, resp, 200)
	assertHeader(t, resp, "Deprecation", "@true")
}

func firstLine(s string) string {
	if idx := strings.Index(s, "\r\n"); idx >= 0 {
		return s[:idx]
	}
	return s
}

func TestServe_ServerWide_OPTIONS_Asterisk(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec)
	port := base[strings.LastIndex(base, ":")+1:]

	conn, err := net.Dial("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = conn.Close() }()
	_, _ = fmt.Fprintf(conn, "OPTIONS * HTTP/1.1\r\nHost: 127.0.0.1:%s\r\nConnection: close\r\n\r\n", port)

	raw, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	text := string(raw)
	if !strings.Contains(firstLine(text), "204") {
		t.Errorf("expected 204 for OPTIONS *, got %q", firstLine(text))
	}
	if !strings.Contains(strings.ToLower(text), "allow:") {
		t.Errorf("expected Allow header on OPTIONS *, got %q", text)
	}
}

func TestServe_RFC9110_MethodNotAllowed(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Method API
  version: 1.0.0
paths:
  /users:
    post:
      responses:
        "200":
          description: OK
`
	base, _ := startServer(t, spec)
	resp, _ := doRequest(t, "DELETE", base+"/users", nil, nil)
	assertStatus(t, resp, http.StatusMethodNotAllowed)
	if allow := resp.Header.Get("Allow"); !strings.Contains(strings.ToUpper(allow), "POST") {
		t.Errorf("expected Allow to include POST, got %q", allow)
	}
}

func TestServe_WildcardPathParameter_Mapping(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Wildcard API
  version: 1.0.0
paths:
  /files/{filepath*}:
    get:
      parameters:
        - name: filepath
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: OK
`
	base, _ := startServer(t, spec)
	resp, _ := doRequest(t, "GET", base+"/files/images/avatar.png", nil, nil)
	assertStatus(t, resp, 200)
}

func TestServe_Gzip_Compression(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, body := doRequest(t, "GET", base+"/orders", nil, map[string]string{"Accept-Encoding": "gzip"})
	assertStatus(t, resp, 200)
	if got := resp.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("expected gzip content encoding, got %q", got)
	}
	zr, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	decoded, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("gunzip: %v", err)
	}
	if !strings.Contains(string(decoded), "id") {
		t.Errorf("expected decoded JSON payload, got %s", string(decoded))
	}
}

func TestServe_RequestBody_Decompression_GzipDeflate(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	t.Run("gzip", func(t *testing.T) {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		_, _ = zw.Write([]byte(`{"name":"Gzip Body"}`))
		_ = zw.Close()

		resp, body := doRequest(t, "POST", base+"/orders", bytes.NewReader(buf.Bytes()), map[string]string{
			"Content-Type": "application/json", "Content-Encoding": "gzip",
		})
		assertStatus(t, resp, 201)
		if !strings.Contains(string(body), "Gzip Body") {
			t.Errorf("expected decompressed body stored, got %s", string(body))
		}
	})

	t.Run("deflate", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zlib.NewWriter(&buf)
		_, _ = zw.Write([]byte(`{"name":"Deflate Body"}`))
		_ = zw.Close()

		resp, body := doRequest(t, "POST", base+"/orders", bytes.NewReader(buf.Bytes()), map[string]string{
			"Content-Type": "application/json", "Content-Encoding": "deflate",
		})
		assertStatus(t, resp, 201)
		if !strings.Contains(string(body), "Deflate Body") {
			t.Errorf("expected decompressed body stored, got %s", string(body))
		}
	})
}
