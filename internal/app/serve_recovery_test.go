package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type recoveryTestLogger struct{ errors int }

func (l *recoveryTestLogger) Info(msg string, args ...any)             {}
func (l *recoveryTestLogger) Warn(msg string, args ...any)             {}
func (l *recoveryTestLogger) Debug(msg string, args ...any)            {}
func (l *recoveryTestLogger) Error(msg string, err error, args ...any) { l.errors++ }

// TestRecoveryMiddleware_PanicBecomes500 is a regression test for V2-028-07
// (PKS-028 §3.5): a panicking handler must yield a safe 500 envelope, be
// logged as ERROR, and never propagate the panic.
func TestRecoveryMiddleware_PanicBecomes500(t *testing.T) {
	t.Parallel()
	logger := &recoveryTestLogger{}
	h := recoveryMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("simulated handler panic")
	}), logger)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/__mockctl/state", nil)
	h.ServeHTTP(rec, req) // must not panic

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d (body: %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"code":"INTERNAL_ERROR"`) {
		t.Errorf("expected INTERNAL_ERROR envelope, got: %s", rec.Body.String())
	}
	if logger.errors != 1 {
		t.Errorf("expected panic logged once as ERROR, got %d", logger.errors)
	}
}

// TestRecoveryMiddleware_PreservesFlusher guards SSE/streaming handlers:
// traversal through the recovery writer must still expose http.Flusher.
func TestRecoveryMiddleware_PreservesFlusher(t *testing.T) {
	t.Parallel()
	logger := &recoveryTestLogger{}
	h := recoveryMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, ok := w.(http.Flusher)
		if !ok {
			t.Error("wrapped writer does not implement http.Flusher")
			return
		}
		f.Flush()
		w.WriteHeader(http.StatusOK)
	}), logger)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/__mockctl/events", nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rec.Code)
	}
	if !rec.Flushed {
		t.Error("expected underlying recorder to be flushed through wrapper")
	}
}
