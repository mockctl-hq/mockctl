package app

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mockctl-hq/mockctl/internal/storage"
)

// Batch 4 regression: named snapshots are per-server state (was the
// process-global snapshotsMap — a snapshot from server A must not be
// visible/listable on server B).
func TestServe_SnapshotsArePerServer(t *testing.T) {
	t.Parallel()
	newHS := func() (*HeadlessServer, *http.ServeMux) {
		hs := &HeadlessServer{
			memoryStore: storage.NewMemoryStateStore(),
			snapshots:   make(map[string]NamedSnapshot),
		}
		mux := http.NewServeMux()
		registerNamedSnapshotsRoutes(mux, hs)
		return hs, mux
	}
	_, muxA := newHS()
	_, muxB := newHS()

	// Create a snapshot on A.
	req := httptest.NewRequest(http.MethodPost, "/__mockctl/snapshots?name=alpha", nil)
	rec := httptest.NewRecorder()
	muxA.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create snapshot on A: expected 201, got %d (%s)", rec.Code, rec.Body.String())
	}

	// B must not see it, and restoring it on B must 404.
	recB := httptest.NewRecorder()
	muxB.ServeHTTP(recB, httptest.NewRequest(http.MethodGet, "/__mockctl/snapshots", nil))
	if entries := decodeAdminArray(t, recB.Body.Bytes()); len(entries) != 0 {
		t.Errorf("server B should list no snapshots, got: %s", recB.Body.String())
	}
	recB2 := httptest.NewRecorder()
	muxB.ServeHTTP(recB2, httptest.NewRequest(http.MethodPost, "/__mockctl/snapshots/alpha/restore", nil))
	if recB2.Code != http.StatusNotFound {
		t.Errorf("restore on B: expected 404 (snapshot belongs to A), got %d", recB2.Code)
	}
}

// Batch 4 regression: each server owns its DLQ instance (was the
// process-global GlobalWebhookDLQ).
func TestServe_WebhookDLQIsPerServer(t *testing.T) {
	t.Parallel()
	a := &HeadlessServer{}
	b := &HeadlessServer{}
	if a.dlq() == b.dlq() {
		t.Fatal("servers must not share a DLQ instance")
	}
	a.dlq().Enqueue("http://target.example/hook", "orderCreated", map[string]any{"x": 1}, 500, 3, "boom")
	if got := len(a.dlq().List("", "", 0)); got != 1 {
		t.Fatalf("expected 1 entry on A, got %d", got)
	}
	if got := len(b.dlq().List("", "", 0)); got != 0 {
		t.Errorf("expected DLQ empty on B, got %d entries (cross-server leak)", got)
	}
}
