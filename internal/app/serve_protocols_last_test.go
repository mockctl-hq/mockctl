//go:build integration

package app

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// streamLines issues a streaming GET and returns scanned lines plus a cancel func.
func streamLines(t *testing.T, url string, headers map[string]string) (<-chan string, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("stream request %s: %v", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		cancel()
		t.Fatalf("stream request %s: status %d", url, resp.StatusCode)
	}
	ch := make(chan string, 128)
	go func() {
		defer func() { _ = resp.Body.Close() }()
		defer close(ch)
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			select {
			case ch <- sc.Text():
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch, cancel
}

func waitLine(t *testing.T, ch <-chan string, timeout time.Duration, match func(string) bool) string {
	t.Helper()
	deadline := time.After(timeout)
	var seen []string
	for {
		select {
		case line, ok := <-ch:
			if !ok {
				t.Fatalf("stream closed before matching line; seen=%q", seen)
			}
			if match(line) {
				return line
			}
			seen = append(seen, line)
		case <-deadline:
			t.Fatalf("timed out waiting for matching stream line; seen=%q", seen)
		}
	}
}

func TestServe_OpenAPI_Links_To_RFC8288_Header(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Links API
  version: 1.0.0
paths:
  /users:
    post:
      operationId: createUser
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                type: object
                properties:
                  id:
                    type: string
          links:
            getUserById:
              operationId: getUserById
              parameters:
                userId: $response.body#/id
  /users/{userId}:
    get:
      operationId: getUserById
      parameters:
        - name: userId
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: OK
`
	base, _ := startServer(t, spec)
	resp, _ := doJSON(t, "POST", base+"/users", `{}`, nil)
	assertStatus(t, resp, 201)

	link := resp.Header.Get("Link")
	if !strings.Contains(link, `rel="getUserById"`) {
		t.Errorf("expected RFC 8288 link rel, got %q", link)
	}
	if !strings.Contains(link, "/users/") {
		t.Errorf("expected resolved user link, got %q", link)
	}
}

func TestServe_RealTime_SSE_Events_Stream_Integration(t *testing.T) {
	base, _ := startServer(t, smokeSpec)
	lines, _ := streamLines(t, base+"/__mockctl/events", map[string]string{"Accept": "text/event-stream"})
	time.Sleep(150 * time.Millisecond) // allow subscription

	resp, _ := doJSON(t, "POST", base+"/orders", `{"name":"Event Order"}`, nil)
	assertStatus(t, resp, 201)

	line := waitLine(t, lines, 3*time.Second, func(l string) bool { return strings.Contains(l, "event: request_log") })
	if !strings.Contains(line, "request_log") {
		t.Errorf("unexpected event line %q", line)
	}
	data := waitLine(t, lines, 3*time.Second, func(l string) bool {
		return strings.HasPrefix(l, "data: ") && strings.Contains(l, `"status_code":201`)
	})
	if !strings.Contains(data, `"http_method":"POST"`) {
		t.Errorf("expected completed POST event payload, got %q", data)
	}
}

func TestServe_HTTP_AcceptLanguage_MultiLocale_MockSynthesis(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Locale API
  version: 1.0.0
paths:
  /users:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/User"
components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
`
	base, _ := startServer(t, spec)
	resp, body := doRequest(t, "GET", base+"/users", nil, map[string]string{"Accept-Language": "de-DE, de;q=0.9"})
	assertStatus(t, resp, 200)

	germanNames := map[string]bool{"Hans Schmidt": true, "Greta Müller": true, "Lukas Weber": true, "Anna Becker": true}
	all := decodeArray(t, body)
	if len(all) == 0 {
		t.Fatal("expected pre-seeded users")
	}
	name, _ := all[0]["name"].(string)
	if !germanNames[name] {
		t.Errorf("expected German localized name for Accept-Language de, got %q", name)
	}
}

func TestServe_Protocols_RFC9110_Chunked_Trailer_Headers(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec)
	resp, body := doRequest(t, "GET", base+"/orders", nil, map[string]string{"TE": "trailers", "Accept-Encoding": "identity"})
	assertStatus(t, resp, 200)

	// net/http moves the announced Trailer header into resp.Trailer and removes
	// it from resp.Header, so inspect the parsed trailer values after reading.
	sum := sha256.Sum256(body)
	if got, want := resp.Trailer.Get("X-Checksum-Sha256"), hex.EncodeToString(sum[:]); got != want {
		t.Errorf("expected trailer checksum %q, got %q", want, got)
	}
	if resp.Trailer.Get("Server-Timing") == "" {
		t.Error("expected Server-Timing trailer")
	}
}

func TestServe_Protocols_RFC8297_103_Early_Hints_Simulation(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec, func(o *ServeOptions) { o.DelayMs = 200 })
	port := base[strings.LastIndex(base, ":")+1:]

	conn, err := net.Dial("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = conn.Close() }()
	_, _ = fmt.Fprintf(conn, "GET /orders HTTP/1.1\r\nHost: x\r\nPrefer: early-hints\r\nConnection: close\r\n\r\n")

	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		t.Fatalf("read interim status: %v", err)
	}
	if !strings.Contains(statusLine, "103") {
		t.Fatalf("expected 103 Early Hints, got %q", statusLine)
	}
	link := ""
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("read interim headers: %v", err)
		}
		if line == "\r\n" {
			break
		}
		if strings.HasPrefix(strings.ToLower(line), "link:") {
			link = line
		}
	}
	if !strings.Contains(link, "preload") {
		t.Errorf("expected preload Link in 103, got %q", link)
	}
	final, err := br.ReadString('\n')
	if err != nil {
		t.Fatalf("read final status: %v", err)
	}
	if !strings.Contains(final, "200") {
		t.Errorf("expected final 200 after early hints, got %q", final)
	}
}

func TestServe_Protocols_SSE_Route_Broadcast_To_Active_Clients(t *testing.T) {
	base, _ := startServer(t, sseSpec)
	lines, _ := streamLines(t, base+"/events?__sse_live=true", map[string]string{"Accept": "text/event-stream"})
	time.Sleep(150 * time.Millisecond) // allow subscription

	resp, _ := doRequest(t, "POST", base+"/__mockctl/events/broadcast?route=/events&event=test-event", strings.NewReader(`{"data":{"hello":"world"}}`), map[string]string{"Content-Type": "application/json"})
	assertStatus(t, resp, 200)

	waitLine(t, lines, 3*time.Second, func(l string) bool { return strings.Contains(l, "hello") })
}

func TestServe_Protocols_OpenAPI_MediaType_Parameter_Negotiation(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Media Params
  version: 1.0.0
paths:
  /versioned:
    get:
      responses:
        "200":
          description: OK
          content:
            "application/json; version=1.0":
              schema:
                type: object
                properties:
                  v:
                    type: string
                    example: v1
            "application/json; version=2.0":
              schema:
                type: object
                properties:
                  v:
                    type: string
                    example: v2
`
	base, _ := startServer(t, spec)
	resp, body := doRequest(t, "GET", base+"/versioned", nil, map[string]string{"Accept": "application/json; version=2.0"})
	assertStatus(t, resp, 200)
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "version=2.0") {
		t.Errorf("expected negotiated version=2.0 content type, got %q", ct)
	}
	if v, _ := decodeObject(t, body)["v"].(string); v != "v2" {
		t.Errorf("expected v2 schema payload, got %s", string(body))
	}
}
