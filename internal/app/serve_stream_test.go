//go:build integration

package app

import (
	"strconv"
	"testing"
)

func TestServe_Protocols_Synthetic_File_Streaming_And_Throttling(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec)

	const size = 16 * 1024
	resp, body := doRequest(t, "GET", base+"/orders", nil, map[string]string{
		"Prefer": `download-size=16KB, download-speed=1mbps`,
	})
	assertStatus(t, resp, 200)

	if got := resp.Header.Get("X-Mockctl-Streaming"); got != "synthetic" {
		t.Errorf("expected synthetic streaming marker, got %q", got)
	}
	if got := resp.Header.Get("X-Mockctl-Download-Size"); got != strconv.Itoa(size) {
		t.Errorf("expected download size %d, got %q", size, got)
	}
	if got := resp.Header.Get("Content-Length"); got != strconv.Itoa(size) {
		t.Errorf("expected Content-Length %d, got %q", size, got)
	}
	if len(body) != size {
		t.Errorf("expected %d streamed bytes, got %d", size, len(body))
	}
}
