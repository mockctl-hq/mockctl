//go:build integration

package app

import (
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func newTLSSpecServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write([]byte(simpleOrdersSpec))
	}))
}

func TestServe_Enterprise_CustomCACert_And_Insecure_Flag(t *testing.T) {
	t.Run("insecure", func(t *testing.T) {
		ts := newTLSSpecServer(t)
		defer ts.Close()
		base, _ := startServerFromPath(t, ts.URL+"/openapi.yaml", func(o *ServeOptions) { o.InsecureTLS = true })
		resp, _ := doRequest(t, "GET", base+"/orders", nil, nil)
		assertStatus(t, resp, 200)
	})

	t.Run("custom cacert", func(t *testing.T) {
		ts := newTLSSpecServer(t)
		defer ts.Close()
		cert := ts.Certificate()
		if cert == nil {
			t.Fatal("expected TLS certificate from test server")
		}
		caPath := filepath.Join(t.TempDir(), "ca.pem")
		pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
		if err := os.WriteFile(caPath, pemBytes, 0600); err != nil {
			t.Fatal(err)
		}

		base, _ := startServerFromPath(t, ts.URL+"/openapi.yaml", func(o *ServeOptions) { o.CACertPath = caPath })
		resp, _ := doRequest(t, "GET", base+"/orders", nil, nil)
		assertStatus(t, resp, 200)
	})
}
