//go:build integration && !windows

package app

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestServe_UnixDomainSocket_Listener_Lifecycle(t *testing.T) {
	// Unix socket paths are limited to ~108 bytes, so avoid the long test-name path.
	dir, err := os.MkdirTemp("", "uds")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sockPath := filepath.Join(dir, "m.sock")
	_, hs := startServer(t, simpleOrdersSpec, func(o *ServeOptions) { o.SocketPath = sockPath })

	info, err := os.Stat(sockPath)
	if err != nil {
		t.Fatalf("expected socket file to exist: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0660 {
		t.Errorf("expected socket permissions 0660, got %o", perm)
	}

	client := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return net.Dial("unix", sockPath)
			},
		},
		Timeout: 2 * time.Second,
	}
	resp, err := client.Get("http://unix/orders")
	if err != nil {
		t.Fatalf("request over unix socket: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200 over UDS, got %d", resp.StatusCode)
	}
	client.CloseIdleConnections()

	if err := hs.Shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if _, err := os.Stat(sockPath); !os.IsNotExist(err) {
		t.Errorf("expected socket file unlinked on shutdown, stat err=%v", err)
	}
}
