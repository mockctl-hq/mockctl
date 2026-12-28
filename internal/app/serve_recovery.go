package app

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"net/http"
	"runtime/debug"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

// recoveryMiddleware is the top-level panic recovery for headless serve
// (PKS-028 §3.5, audit V2-028-07). It must be the outermost middleware so
// panics from any inner layer — including telemetry's recover-and-repanic —
// become a safe 500 instead of crashing the process.
func recoveryMiddleware(next http.Handler, logger shared.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rw := &recoveryResponseWriter{ResponseWriter: w}
		defer func() {
			if rec := recover(); rec != nil {
				err, ok := rec.(error)
				if !ok {
					err = fmt.Errorf("%v", rec)
				}
				if logger != nil {
					logger.Error("panic recovered by recovery middleware", err, "stack", string(debug.Stack()))
				}
				if !rw.wroteHeader && !rw.hijacked {
					rw.Header().Set("Content-Type", "application/json")
					rw.WriteHeader(http.StatusInternalServerError)
					_, _ = rw.Write([]byte(`{"success":false,"error":{"code":"INTERNAL_ERROR","message":"Internal Server Error","status":500}}`))
				}
			}
		}()
		next.ServeHTTP(rw, r)
	})
}

// recoveryResponseWriter tracks whether the status header was written and
// preserves Flusher/Hijacker passthrough so streaming handlers (SSE,
// websocket upgrade) keep working through the recovery layer.
type recoveryResponseWriter struct {
	http.ResponseWriter
	wroteHeader bool
	hijacked    bool
}

func (w *recoveryResponseWriter) WriteHeader(status int) {
	w.wroteHeader = true
	w.ResponseWriter.WriteHeader(status)
}

func (w *recoveryResponseWriter) Write(p []byte) (int, error) {
	w.wroteHeader = true
	return w.ResponseWriter.Write(p)
}

// Flush implements http.Flusher passthrough.
func (w *recoveryResponseWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Hijack implements http.Hijacker passthrough.
func (w *recoveryResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("connection hijacking not supported")
	}
	w.hijacked = true
	return h.Hijack()
}

// Unwrap returns the underlying ResponseWriter (http.ResponseController support).
func (w *recoveryResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
