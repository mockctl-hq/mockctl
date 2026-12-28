//go:build integration

package app

import (
	"net/http"
	"strings"
	"testing"
)

func TestServe_RFC9110_URILength_Bounding_414URITooLong(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec)

	longQuery := strings.Repeat("a", 8500)
	resp, _ := doRequest(t, "GET", base+"/orders?q="+longQuery, nil, nil)
	assertStatus(t, resp, http.StatusRequestURITooLong)
}

func TestServe_RFC9110_Global_Unsupported_Verb_501NotImplemented(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec)

	req, err := http.NewRequest("PROPFIND", base+"/orders", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := harnessHTTPClient.Do(req)
	if err != nil {
		t.Fatalf("PROPFIND request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNotImplemented {
		t.Errorf("expected 501 for unsupported verb, got %d", resp.StatusCode)
	}
}
