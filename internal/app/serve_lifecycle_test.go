//go:build integration

package app

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitFor(t *testing.T, timeout time.Duration, fn func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

func TestServe_Watcher_MultiFile_HotReload(t *testing.T) {
	dir := t.TempDir()
	mainPath := filepath.Join(dir, "main.yaml")
	childPath := filepath.Join(dir, "user.yaml")

	mainSpec := `
openapi: 3.0.3
info:
  title: Watch API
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
                $ref: './user.yaml'
`
	child := func(name string) string {
		return "type: object\nproperties:\n  name:\n    type: string\n    example: " + name + "\n"
	}
	if err := os.WriteFile(mainPath, []byte(mainSpec), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(childPath, []byte(child("before")), 0600); err != nil {
		t.Fatal(err)
	}

	base, _ := startServerFromPath(t, mainPath, func(o *ServeOptions) { o.Watch = true })

	resp, body := doRequest(t, "GET", base+"/users", nil, nil)
	assertStatus(t, resp, 200)
	if !strings.Contains(string(body), "before") {
		t.Fatalf("expected initial example 'before', got %s", string(body))
	}

	if err := os.WriteFile(childPath, []byte(child("after")), 0600); err != nil {
		t.Fatal(err)
	}

	reloaded := waitFor(t, 8*time.Second, func() bool {
		resp, body := doRequest(t, "GET", base+"/users", nil, nil)
		return resp.StatusCode == 200 && strings.Contains(string(body), "after")
	})
	if !reloaded {
		t.Error("watcher did not reload after referenced child file changed")
	}
}

func TestServe_Watcher_SyntaxErrorTolerance(t *testing.T) {
	specPath := writeSpec(t, simpleOrdersSpec)
	base, _ := startServerFromPath(t, specPath, func(o *ServeOptions) { o.Watch = true })

	if err := os.WriteFile(specPath, []byte("openapi: 3.0.3\ninvalid: [syntax:\n"), 0600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(800 * time.Millisecond) // allow a reload attempt past the debounce window

	resp, _ := doRequest(t, "GET", base+"/orders", nil, nil)
	assertStatus(t, resp, http.StatusOK)
}

func TestServe_GracefulShutdown_NoLeaks(t *testing.T) {
	_, hs := startServer(t, simpleOrdersSpec)

	start := time.Now()
	if err := hs.Shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("expected shutdown within 1s, took %v", elapsed)
	}
}

func TestServe_MaxDuration_AutoShutdown(t *testing.T) {
	base, hs := startServer(t, simpleOrdersSpec, func(o *ServeOptions) { o.MaxDuration = 300 * time.Millisecond })

	time.Sleep(700 * time.Millisecond)

	client := &http.Client{Timeout: 500 * time.Millisecond}
	if _, err := client.Get(base + "/orders"); err == nil {
		t.Error("expected server to be shut down after --max-duration")
	}
	_ = hs.Shutdown(context.Background())
}

func TestServe_GracefulShutdown_DrainTimeout(t *testing.T) {
	base, hs := startServer(t, simpleOrdersSpec)

	result := make(chan int, 1)
	go func() {
		req, err := http.NewRequest("GET", base+"/orders", nil)
		if err != nil {
			result <- -1
			return
		}
		req.Header.Set("Prefer", "wait=1")
		resp, err := harnessHTTPClient.Do(req)
		if err != nil {
			result <- -1
			return
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		result <- resp.StatusCode
	}()

	time.Sleep(150 * time.Millisecond) // let the request enter its latency window

	start := time.Now()
	if err := hs.Shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	elapsed := time.Since(start)

	if code := <-result; code != http.StatusOK {
		t.Errorf("expected in-flight request to complete with 200, got %d", code)
	}
	if elapsed > 5*time.Second {
		t.Errorf("drain exceeded 5s timeout: %v", elapsed)
	}
}
