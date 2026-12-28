package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/mockctl-hq/mockctl/internal/project"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	done := make(chan string)
	go func() {
		var sb strings.Builder
		_, _ = io.Copy(&sb, r)
		done <- sb.String()
	}()
	fn()
	_ = w.Close()
	os.Stdout = old
	return <-done
}

func TestServe_VerboseBody_Truncation(t *testing.T) {
	req := httptest.NewRequest("POST", "/orders", nil)
	long := strings.Repeat("x", 3000)

	out := captureStdout(t, func() {
		emitStructuredAccessLogWithHeaders(shared.NewRealClock(), "pretty", true, nil, req, 201, http.Header{}, 5, long, long)
	})

	if got := strings.Count(out, "[truncated 2KB]"); got != 2 {
		t.Errorf("expected request and response bodies truncated (2 markers), got %d:\n%s", got, out)
	}
	if strings.Count(out, strings.Repeat("x", 2049)) > 0 {
		t.Error("expected no un-truncated body beyond 2KB")
	}
}

func TestServe_JSONLogFormat(t *testing.T) {
	req := httptest.NewRequest("GET", "/orders", nil)

	out := captureStdout(t, func() {
		emitStructuredAccessLogWithHeaders(shared.NewRealClock(), "json", true, nil, req, http.StatusOK, http.Header{}, 7, "", "")
	})

	var rec map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &rec); err != nil {
		t.Fatalf("expected valid JSON log line, got %q: %v", out, err)
	}
	if rec["method"] != "GET" || rec["path"] != "/orders" {
		t.Errorf("unexpected JSON log fields: %v", rec)
	}
	if status, _ := rec["status"].(float64); status != 200 {
		t.Errorf("expected status 200, got %v", rec["status"])
	}
}

func TestServe_Observability_OperationId_Summary_Logging(t *testing.T) {
	endpoints := []project.EndpointHandler{
		{Method: "GET", Path: "/orders", OperationID: "listOrders", Summary: "Get all orders"},
	}
	if opID, summary := findEndpointMeta(endpoints, "GET", "/orders"); opID != "listOrders" || summary != "Get all orders" {
		t.Fatalf("expected endpoint metadata, got op=%q summary=%q", opID, summary)
	}

	req := httptest.NewRequest("GET", "/orders", nil)
	out := captureStdout(t, func() {
		emitStructuredAccessLogWithHeaders(shared.NewRealClock(), "json", true, endpoints, req, http.StatusOK, http.Header{}, 3, "", "")
	})
	for _, want := range []string{"listOrders", "Get all orders"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in log output, got %s", want, out)
		}
	}
}
