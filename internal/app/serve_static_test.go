//go:build integration

package app

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServe_StaticDir_ETag_ConditionalCaching_304(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "data.json"), []byte(`{"hello":"world"}`), 0600); err != nil {
		t.Fatal(err)
	}
	base, _ := startServer(t, simpleOrdersSpec, func(o *ServeOptions) { o.StaticDir = dir })

	first, _ := doRequest(t, "GET", base+"/data.json", nil, nil)
	assertStatus(t, first, 200)
	etag := first.Header.Get("ETag")
	if etag == "" {
		t.Fatal("expected ETag on static asset")
	}

	second, body := doRequest(t, "GET", base+"/data.json", nil, map[string]string{"If-None-Match": etag})
	assertStatus(t, second, http.StatusNotModified)
	if len(body) != 0 {
		t.Errorf("expected empty 304 body, got %d bytes", len(body))
	}
}

func TestServe_StaticDir_FallbackMIME_Wasm_Mjs(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"app.wasm": "wasm-bytes",
		"mod.mjs":  "export default 1;",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	base, _ := startServer(t, simpleOrdersSpec, func(o *ServeOptions) { o.StaticDir = dir })

	resp, _ := doRequest(t, "GET", base+"/app.wasm", nil, nil)
	assertStatus(t, resp, 200)
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "application/wasm") {
		t.Errorf("expected application/wasm, got %q", ct)
	}

	resp, _ = doRequest(t, "GET", base+"/mod.mjs", nil, nil)
	assertStatus(t, resp, 200)
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Errorf("expected javascript MIME for .mjs, got %q", ct)
	}
}
