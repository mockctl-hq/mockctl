//go:build integration

package app

import (
	"strings"
	"testing"
)

func TestServe_W3C_ClearSiteData_Dynamic_Header_Injection(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec)

	resp, _ := doRequest(t, "GET", base+"/orders", nil, map[string]string{
		"Prefer": `clear-site-data="cache, cookies, storage"`,
	})
	assertStatus(t, resp, 200)
	want := `"cache", "cookies", "storage"`
	if got := resp.Header.Get("Clear-Site-Data"); got != want {
		t.Errorf("expected Clear-Site-Data %q, got %q", want, got)
	}

	resp, _ = doRequest(t, "GET", base+"/orders?__clear_site_data=cache,cookies", nil, nil)
	assertStatus(t, resp, 200)
	if got := resp.Header.Get("Clear-Site-Data"); !strings.Contains(got, `"cache"`) || !strings.Contains(got, `"cookies"`) {
		t.Errorf("expected query-driven Clear-Site-Data, got %q", got)
	}
}

func TestServe_Outbound_Response_Header_Suppression(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec, func(o *ServeOptions) {
		o.SuppressHeaders = "Server,X-Mockctl-Version"
	})

	resp, _ := doRequest(t, "GET", base+"/orders", nil, nil)
	assertStatus(t, resp, 200)
	if got := resp.Header.Get("Server"); got != "" {
		t.Errorf("expected Server header suppressed, got %q", got)
	}
	if got := resp.Header.Get("X-Mockctl-Version"); got != "" {
		t.Errorf("expected X-Mockctl-Version suppressed, got %q", got)
	}
	if resp.Header.Get("Content-Type") == "" {
		t.Error("expected unrelated headers to remain intact")
	}
}
