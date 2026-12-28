package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.uber.org/goleak"
)

// harnessHTTPClient is the timeout-bounded client for harness requests
// (PKS-028 §14, V2-028-15): the default client can hang forever. Long-lived
// SSE streams intentionally keep using a context-cancelled request instead.
var harnessHTTPClient = &http.Client{Timeout: 15 * time.Second}

// testAdminToken is the default admin token wired into harness servers
// (EDL-058: loopback mutating admin calls require a valid token).
const testAdminToken = "test-admin-token"

// writeSpec persists an inline OpenAPI document and returns its path.
func writeSpec(t *testing.T, specYAML string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "openapi.yaml")
	if err := os.WriteFile(path, []byte(specYAML), 0600); err != nil {
		t.Fatalf("write spec: %v", err)
	}
	return path
}

// mustReadFile reads a repo-relative fixture file (tests run in internal/app).
func mustReadFile(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", rel))
	if err != nil {
		t.Fatalf("read fixture %s: %v", rel, err)
	}
	return string(data)
}

// startServer boots a HeadlessServer from an inline spec.
func startServer(t *testing.T, specYAML string, mutate ...func(*ServeOptions)) (string, *HeadlessServer) {
	t.Helper()
	return startServerFromPath(t, writeSpec(t, specYAML), mutate...)
}

// startServerFromPath boots a HeadlessServer for an existing spec path or URL.
func startServerFromPath(t *testing.T, specPath string, mutate ...func(*ServeOptions)) (string, *HeadlessServer) {
	t.Helper()

	// Registered first so it runs last (LIFO), after the server is shut down.
	t.Cleanup(func() { goleak.VerifyNone(t) })

	opts := DefaultServeOptions()
	opts.SpecPath = specPath
	opts.Port = 0
	opts.Host = "127.0.0.1"
	opts.Quiet = true
	opts.Seed = 42
	opts.AdminToken = testAdminToken
	for _, fn := range mutate {
		fn(&opts)
	}

	hs, err := NewHeadlessServer(context.Background(), opts)
	if err != nil {
		t.Fatalf("NewHeadlessServer: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = hs.Start(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		_ = hs.Shutdown(context.Background())
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Errorf("server did not stop within 5s")
		}
		harnessHTTPClient.CloseIdleConnections()
	})

	return fmt.Sprintf("http://127.0.0.1:%d", hs.AssignedPort()), hs
}

// doRequest issues an HTTP request and returns the response with a fully read body.
func doRequest(t *testing.T, method, url string, body io.Reader, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, url, err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	// Harness convenience (EDL-058): authenticated client for /__mockctl/*
	// calls unless the test explicitly sets Authorization (even to "").
	if strings.Contains(url, "/__mockctl/") {
		if _, present := headers["Authorization"]; !present {
			req.Header.Set("Authorization", "Bearer "+testAdminToken)
		}
		if _, present := headers["Accept-Version"]; !present {
			req.Header.Set("Accept-Version", "v1")
		}
	}
	resp, err := harnessHTTPClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	data, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("read body %s %s: %v", method, url, err)
	}
	return resp, data
}

func doJSON(t *testing.T, method, url, body string, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	if headers == nil {
		headers = map[string]string{}
	}
	if body != "" {
		headers["Content-Type"] = "application/json"
	}
	return doRequest(t, method, url, bytes.NewBufferString(body), headers)
}

func decodeArray(t *testing.T, data []byte) []map[string]any {
	t.Helper()
	var out []map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("decode array %q: %v", string(data), err)
	}
	return out
}

// decodeAdminArray decodes a list carried in the admin envelope's data key
// (PKS-027 §2.1, Batch 3): {"success":true,"data":[...]}.
func decodeAdminArray(t *testing.T, data []byte) []map[string]any {
	t.Helper()
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(data, &env); err != nil {
		t.Fatalf("decode admin envelope: %v", err)
	}
	if len(env.Data) == 0 {
		t.Fatalf("admin envelope missing data key: %s", string(data))
	}
	return decodeArray(t, env.Data)
}

func decodeObject(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("decode object %q: %v", string(data), err)
	}
	return out
}

func assertStatus(t *testing.T, resp *http.Response, want int) {
	t.Helper()
	if resp.StatusCode != want {
		t.Fatalf("%s %s: expected status %d, got %d", resp.Request.Method, resp.Request.URL, want, resp.StatusCode)
	}
}

func assertHeader(t *testing.T, resp *http.Response, key, want string) {
	t.Helper()
	if got := resp.Header.Get(key); got != want {
		t.Errorf("header %s: expected %q, got %q", key, want, got)
	}
}

func assertNonEmptyHeader(t *testing.T, resp *http.Response, key string) {
	t.Helper()
	if got := resp.Header.Get(key); got == "" {
		t.Errorf("header %s: expected non-empty value", key)
	}
}
