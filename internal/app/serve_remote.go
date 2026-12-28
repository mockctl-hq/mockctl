package app

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// BuildClientTLSConfig constructs a tls.Config honoring InsecureSkipVerify and RootCAs.
func BuildClientTLSConfig(insecureTLS bool, caCertFile string) *tls.Config {
	var cfg *tls.Config
	if insecureTLS {
		cfg = &tls.Config{InsecureSkipVerify: true} // #nosec G402 -- enabled only by explicit --insecure flag
	}
	if caCertFile != "" {
		cleanCA := filepath.Clean(caCertFile)
		if resolvedCA, err := filepath.EvalSymlinks(cleanCA); err == nil {
			cleanCA = resolvedCA
		}
		if ca, err := os.ReadFile(cleanCA); err == nil {
			pool := x509.NewCertPool()
			pool.AppendCertsFromPEM(ca)
			if cfg == nil {
				cfg = &tls.Config{}
			}
			cfg.RootCAs = pool
		}
	}
	return cfg
}

// newRemoteTransport builds the HTTP transport used for remote spec loading,
// honoring standard proxy environment variables (HTTP_PROXY/HTTPS_PROXY/NO_PROXY).
func newRemoteTransport(insecureTLS bool, caCertFile string) *http.Transport {
	return &http.Transport{
		Proxy:           http.ProxyFromEnvironment,
		TLSClientConfig: BuildClientTLSConfig(insecureTLS, caCertFile),
	}
}

// fetchRemoteSpec downloads an OpenAPI specification over HTTP/HTTPS with security limits.
func fetchRemoteSpec(ctx context.Context, u string, customClient *http.Client, insecureTLS bool, caCertFile string) ([]byte, error) {
	client := customClient
	if client == nil {
		client = &http.Client{Transport: newRemoteTransport(insecureTLS, caCertFile), Timeout: 10 * time.Second}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("invalid remote spec url: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch remote spec: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("remote server returned HTTP %d for spec", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxSpecFileSize))
}
