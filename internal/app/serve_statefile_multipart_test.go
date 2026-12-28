//go:build integration

package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServe_Multipart_Nested_JSON_Part_Deserialization(t *testing.T) {
	base, _ := startServer(t, mustReadFile(t, "testdata/multipart_nested_json_test.yaml"))

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	filePart, err := mw.CreateFormFile("document", "doc.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = filePart.Write([]byte("hello document"))
	if err := mw.WriteField("metadata", `{"title":"Nested Title","classification":"public"}`); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	resp, body := doRequest(t, "POST", base+"/documents", &buf, map[string]string{
		"Content-Type": mw.FormDataContentType(),
	})
	assertStatus(t, resp, 201)

	meta, ok := decodeObject(t, body)["metadata"].(map[string]any)
	if !ok {
		t.Fatalf("expected deserialized metadata object, got %s", string(body))
	}
	if meta["title"] != "Nested Title" {
		t.Errorf("expected metadata.title preserved, got %v", meta)
	}
}

func TestServe_Transparent_Gzip_StateFile_Ingestion_And_Export(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "state.json.gz")
	fixture := `{"orders":{"gz-1":{"id":"gz-1","name":"GZ Seed"}}}`
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	if _, err := gz.Write([]byte(fixture)); err != nil {
		t.Fatal(err)
	}
	_ = gz.Close()
	if err := os.WriteFile(statePath, compressed.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}

	base, hs := startServer(t, smokeSpec, func(o *ServeOptions) { o.StateFile = statePath })

	_, body := doRequest(t, "GET", base+"/orders", nil, nil)
	if !strings.Contains(string(body), "gz-1") {
		t.Fatalf("expected gzip fixture preloaded, got %s", string(body))
	}

	resp, _ := doJSON(t, "POST", base+"/orders", `{"name":"GZ New"}`, nil)
	assertStatus(t, resp, 201)

	if err := hs.Shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown: %v", err)
	}

	raw, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("expected gzip-compressed state file, got %v", err)
	}
	saved, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"gz-1", "GZ New"} {
		if !strings.Contains(string(saved), want) {
			t.Errorf("expected %q persisted in gzip state file, got %s", want, string(saved))
		}
	}
}
