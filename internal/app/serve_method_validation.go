package app

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/runtime"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

var recognizedHTTPMethods = map[string]bool{
	http.MethodGet:     true,
	http.MethodHead:    true,
	http.MethodPost:    true,
	http.MethodPut:     true,
	http.MethodPatch:   true,
	http.MethodDelete:  true,
	http.MethodOptions: true,
	http.MethodTrace:   true,
	http.MethodConnect: true,
}

var supportedHTTPMethodsList = []string{
	"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "TRACE", "CONNECT",
}

// methodValidationMiddleware enforces RFC 9110 501 Not Implemented and 405 Method Not Allowed (RFC 6.228).
func methodValidationMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m := strings.ToUpper(r.Method)
		if !recognizedHTTPMethods[m] {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusNotImplemented)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"type":              "https://mockctl.dev/errors/not-implemented",
				"title":             "Not Implemented",
				"status":            http.StatusNotImplemented,
				"detail":            fmt.Sprintf("HTTP method '%s' is not implemented or supported by this server", r.Method),
				"supported_methods": supportedHTTPMethodsList,
			})
			return
		}
		if m == http.MethodTrace || m == http.MethodConnect {
			msg := fmt.Sprintf("HTTP method %s is disabled for security reasons", m)
			shared.WriteErrorOrProblem(w, r, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method Not Allowed", msg, map[string]any{
				"error":   "METHOD_NOT_ALLOWED",
				"message": msg,
				"status":  http.StatusMethodNotAllowed,
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// serverTimingMiddleware records high-resolution timing and injects W3C Server-Timing header (RFC 6.229).
func serverTimingMiddleware(enabled bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if !enabled {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r, timing := runtime.WithRequestTiming(r)
			stw := &serverTimingResponseWriter{
				ResponseWriter: w,
				startTime:      time.Now(),
				timing:         timing,
			}
			next.ServeHTTP(stw, r)
			if !stw.wrote && !stw.hijacked {
				stw.WriteHeader(http.StatusOK)
			}
		})
	}
}

type serverTimingResponseWriter struct {
	http.ResponseWriter
	startTime time.Time
	timing    *runtime.RequestTiming
	wrote     bool
	hijacked  bool
}

func serverTimingDurationMs(d time.Duration) float64 {
	return float64(d.Microseconds()) / 1000.0
}

func (stw *serverTimingResponseWriter) WriteHeader(statusCode int) {
	if !stw.wrote {
		stw.wrote = true
		route, validate, db, synth, total := stw.timing.Durations(time.Now())
		val := fmt.Sprintf(
			"route;desc=\"Route Resolution\";dur=%.2f, validate;desc=\"Request Validation\";dur=%.2f, db;desc=\"State Store\";dur=%.2f, synth;desc=\"Mock Synthesis\";dur=%.2f, total;desc=\"Total Server\";dur=%.2f",
			serverTimingDurationMs(route), serverTimingDurationMs(validate), serverTimingDurationMs(db), serverTimingDurationMs(synth), serverTimingDurationMs(total),
		)
		stw.ResponseWriter.Header().Set("Server-Timing", val)
	}
	stw.ResponseWriter.WriteHeader(statusCode)
}

func (stw *serverTimingResponseWriter) Write(b []byte) (int, error) {
	if !stw.wrote {
		stw.WriteHeader(http.StatusOK)
	}
	return stw.ResponseWriter.Write(b)
}

func (stw *serverTimingResponseWriter) Flush() { forwardFlush(stw.ResponseWriter) }

func (stw *serverTimingResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	stw.hijacked = true
	return forwardHijack(stw.ResponseWriter)
}

func (stw *serverTimingResponseWriter) Unwrap() http.ResponseWriter { return stw.ResponseWriter }
