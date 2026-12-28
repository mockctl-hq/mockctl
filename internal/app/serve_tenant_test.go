//go:build integration

package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServe_Stdin_SpecLoading(t *testing.T) {
	loader := NewSpecLoader()
	loader.Stdin = strings.NewReader(simpleOrdersSpec)

	loaded, err := loader.Load(context.Background(), "-")
	if err != nil {
		t.Fatalf("load from stdin: %v", err)
	}
	if !loaded.IsStdin {
		t.Error("expected IsStdin to be true")
	}
	if loaded.Model == nil || len(loaded.Model.Routes) == 0 {
		t.Errorf("expected routes from stdin spec, got %+v", loaded.Model)
	}
}

const multiServerSpec = `
openapi: 3.0.3
info:
  title: Multi Server
  version: 1.0.0
servers:
  - url: https://prod.example.com/v1
  - url: http://localhost:8080/v2
paths:
  /orders:
    get:
      responses:
        "200":
          description: OK
`

func TestServe_MultiServer_LocalhostAutoPriority(t *testing.T) {
	t.Run("auto prefers localhost", func(t *testing.T) {
		base, _ := startServer(t, multiServerSpec)
		resp, _ := doRequest(t, "GET", base+"/v2/orders", nil, nil)
		assertStatus(t, resp, 200)
		resp, _ = doRequest(t, "GET", base+"/v1/orders", nil, nil)
		assertStatus(t, resp, http.StatusNotFound)
	})

	t.Run("explicit server index", func(t *testing.T) {
		base, _ := startServer(t, multiServerSpec, func(o *ServeOptions) {
			o.ServerIndex = 0
			o.ServerIndexSet = true
		})
		resp, _ := doRequest(t, "GET", base+"/v1/orders", nil, nil)
		assertStatus(t, resp, 200)
	})
}

func TestServe_StateFile_Preload_And_AutoSave(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "state.json")
	fixture := `{"orders":{"fixture-1":{"id":"fixture-1","name":"Fixture Order"}}}`
	if err := os.WriteFile(statePath, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}

	base, hs := startServer(t, smokeSpec, func(o *ServeOptions) { o.StateFile = statePath })

	resp, body := doRequest(t, "GET", base+"/orders", nil, nil)
	assertStatus(t, resp, 200)
	if !strings.Contains(string(body), "fixture-1") {
		t.Fatalf("expected preloaded fixture record, got %s", string(body))
	}

	resp, _ = doJSON(t, "POST", base+"/orders", `{"name":"New Order"}`, nil)
	assertStatus(t, resp, 201)

	if err := hs.Shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown: %v", err)
	}

	saved, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"fixture-1", "New Order"} {
		if !strings.Contains(string(saved), want) {
			t.Errorf("expected %q persisted in state file, got %s", want, string(saved))
		}
	}
}

func TestServe_RequestAware_DynamicField_Echoing(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, body := doJSON(t, "POST", base+"/orders", `{"name":"Akash","price":12.5}`, nil)
	assertStatus(t, resp, 201)
	obj := decodeObject(t, body)
	if obj["name"] != "Akash" {
		t.Errorf("expected echoed name Akash, got %v", obj["name"])
	}
}

func TestServe_ProxyFallback_UnmatchedRoute(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("upstream-ok"))
	}))
	defer upstream.Close()

	base, _ := startServer(t, simpleOrdersSpec, func(o *ServeOptions) { o.ProxyFallback = upstream.URL })

	resp, body := doRequest(t, "GET", base+"/not-in-spec", nil, nil)
	assertStatus(t, resp, 200)
	if string(body) != "upstream-ok" {
		t.Errorf("expected proxied upstream body, got %q", string(body))
	}
}

func TestServe_MultiTenant_SessionIsolation(t *testing.T) {
	base, _ := startServer(t, smokeSpec)
	s1 := map[string]string{"X-Mockctl-Session": "s1"}
	s2 := map[string]string{"X-Mockctl-Session": "s2"}

	doJSON(t, "POST", base+"/orders", `{"name":"S1 Order"}`, s1)
	doJSON(t, "POST", base+"/orders", `{"name":"S2 Order"}`, s2)

	resp, _ := doRequest(t, "POST", base+"/__mockctl/reset", nil, s1)
	assertStatus(t, resp, 200)

	_, body1 := doRequest(t, "GET", base+"/orders", nil, s1)
	_, body2 := doRequest(t, "GET", base+"/orders", nil, s2)

	if strings.Contains(string(body1), "S1 Order") {
		t.Errorf("session s1 should have been reset, got %s", string(body1))
	}
	if !strings.Contains(string(body2), "S2 Order") {
		t.Errorf("session s2 records should survive s1 reset, got %s", string(body2))
	}
}

func TestServe_DistributedTracing_HeaderPropagation(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec)

	traceparent := "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	resp, _ := doRequest(t, "GET", base+"/orders", nil, map[string]string{
		"traceparent":      traceparent,
		"X-Correlation-ID": "c-123",
	})
	assertStatus(t, resp, 200)
	assertHeader(t, resp, "traceparent", traceparent)
	assertHeader(t, resp, "X-Correlation-ID", "c-123")
}
