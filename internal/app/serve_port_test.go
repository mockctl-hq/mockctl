//go:build integration

package app

import (
	"context"
	"net"
	"strings"
	"testing"
)

func occupyPort(t *testing.T) (net.Listener, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("occupy port: %v", err)
	}
	return ln, ln.Addr().(*net.TCPAddr).Port
}

func TestServe_AutoPortDiscovery(t *testing.T) {
	ln, occupied := occupyPort(t)
	defer func() { _ = ln.Close() }()

	base, hs := startServer(t, simpleOrdersSpec, func(o *ServeOptions) { o.Port = occupied })
	if hs.AssignedPort() == occupied || hs.AssignedPort() == 0 {
		t.Fatalf("expected auto-switched port different from %d, got %d", occupied, hs.AssignedPort())
	}

	resp, _ := doRequest(t, "GET", base+"/orders", nil, nil)
	assertStatus(t, resp, 200)
}

func TestServe_StrictPort_Failure(t *testing.T) {
	ln, occupied := occupyPort(t)
	defer func() { _ = ln.Close() }()

	opts := DefaultServeOptions()
	opts.SpecPath = writeSpec(t, simpleOrdersSpec)
	opts.Host = "127.0.0.1"
	opts.Quiet = true
	opts.Port = occupied
	opts.StrictPort = true

	hs, err := NewHeadlessServer(context.Background(), opts)
	if err == nil {
		_ = hs.Shutdown(t.Context())
		t.Fatal("expected strict port conflict error, got nil")
	}
	if !strings.Contains(err.Error(), "is not available") {
		t.Errorf("expected 'is not available' error, got %v", err)
	}
}
