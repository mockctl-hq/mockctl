//go:build integration

package app

import (
	"testing"
	"time"
)

// Batch 5 regression (V3-028-01, PKS-028 §14): the serve http.Server must
// define ReadTimeout alongside ReadHeader/Write/Idle timeouts.
func TestServe_ServerReadTimeoutConfigured(t *testing.T) {
	_, hs := startServer(t, smokeSpec)
	if hs.server == nil {
		t.Fatal("expected http.Server to be configured")
	}
	if hs.server.ReadTimeout != 30*time.Second {
		t.Errorf("expected ReadTimeout 30s, got %v", hs.server.ReadTimeout)
	}
	if hs.server.ReadHeaderTimeout == 0 || hs.server.WriteTimeout == 0 || hs.server.IdleTimeout == 0 {
		t.Errorf("expected all server timeouts set, got readHeader=%v write=%v idle=%v",
			hs.server.ReadHeaderTimeout, hs.server.WriteTimeout, hs.server.IdleTimeout)
	}
}
