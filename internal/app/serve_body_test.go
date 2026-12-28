//go:build integration

package app

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestServe_VerboseLog_SensitiveHeader_Redacted(t *testing.T) {
	masked := maskHeaderValues(http.Header{
		"Authorization": []string{"Bearer secret-token"},
		"Cookie":        []string{"session=abc"},
		"X-Api-Key":     []string{"key-123"},
		"X-Custom":      []string{"visible"},
	}, true)

	for _, key := range []string{"Authorization", "Cookie", "X-Api-Key"} {
		if got := masked[key]; len(got) != 1 || got[0] != "[REDACTED]" {
			t.Errorf("%s: expected [REDACTED], got %v", key, got)
		}
	}
	if got := masked["X-Custom"]; len(got) != 1 || got[0] != "visible" {
		t.Errorf("X-Custom: expected visible, got %v", got)
	}
}

func TestServe_RequestBody_MultiReader_RewindBuffer(t *testing.T) {
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) { o.Verbose = true })

	longName := strings.Repeat("x", 5000)
	resp, body := doJSON(t, "POST", base+"/orders", `{"name":"`+longName+`"}`, nil)
	assertStatus(t, resp, 201)
	if got, _ := decodeObject(t, body)["name"].(string); len(got) != len(longName) {
		t.Errorf("expected full %d-byte body after multi-reader rewind, got %d bytes", len(longName), len(got))
	}
}

// opaqueReader hides the payload length so net/http sends it chunked.
type opaqueReader struct{ r io.Reader }

func (o opaqueReader) Read(p []byte) (int, error) { return o.r.Read(p) }

func TestServe_ChunkedRequest_Streaming_MaxBytesReader_413(t *testing.T) {
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) { o.MaxBodyBytes = 64 })

	payload := `{"name":"` + strings.Repeat("x", 500) + `"}`
	resp, _ := doRequest(t, "POST", base+"/orders", opaqueReader{strings.NewReader(payload)}, map[string]string{"Content-Type": "application/json"})
	assertStatus(t, resp, http.StatusRequestEntityTooLarge)
}

func TestServe_DecompressionBomb_Protection_CWE409(t *testing.T) {
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	if _, err := gz.Write(bytes.Repeat([]byte("a"), 1<<20)); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) { o.MaxBodyBytes = 1024 })
	resp, _ := doRequest(t, "POST", base+"/orders", bytes.NewReader(compressed.Bytes()), map[string]string{
		"Content-Type":     "application/json",
		"Content-Encoding": "gzip",
	})
	assertStatus(t, resp, http.StatusRequestEntityTooLarge)
}
