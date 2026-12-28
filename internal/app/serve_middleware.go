package app

import (
	"bufio"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/runtime"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

func cleanPathMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && strings.HasSuffix(r.URL.Path, "/") {
			r.URL.Path = strings.TrimSuffix(r.URL.Path, "/")
		}
		next.ServeHTTP(w, r)
	})
}

func antiCacheMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		w.Header().Set("Pragma", "no-cache")
		w.Header().Set("Expires", "0")
		applyCacheSimulation(w, r)
		next.ServeHTTP(w, r)
	})
}

func keepAliveMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(r.Header.Get("Connection"), "close") {
			w.Header().Set("Connection", "close")
		} else {
			w.Header().Set("Connection", "keep-alive")
			w.Header().Set("Keep-Alive", "timeout=60, max=1000")
		}
		next.ServeHTTP(w, r)
	})
}

func customHeadersMiddleware(headers []string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if len(headers) == 0 {
				next.ServeHTTP(w, r)
				return
			}
			skipKeys := perRequestOverrideHeaderKeys(r)
			cw := &customHeaderPostWriter{ResponseWriter: w, headers: headers, skipKeys: skipKeys}
			for _, h := range headers {
				parts := strings.SplitN(h, ":", 2)
				if len(parts) == 2 {
					k := http.CanonicalHeaderKey(shared.StripCRLF(strings.TrimSpace(parts[0])))
					v := shared.StripCRLF(strings.TrimSpace(parts[1]))
					if k != "" && !skipKeys[k] {
						w.Header().Set(k, v)
					}
				}
			}
			next.ServeHTTP(cw, r)
		})
	}
}

func securityHeadersMiddleware(opts ServeOptions) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Server", "Mockctl")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			if opts.SecurityHeaders {
				w.Header().Set("X-Frame-Options", "DENY")
				w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
				w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
				w.Header().Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains; preload")
			}
			if opts.HSTS {
				w.Header().Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains; preload")
			}
			next.ServeHTTP(w, r)
		})
	}
}

func isStreamingRequest(r *http.Request) bool {
	// The management events endpoint is always an SSE stream.
	if r.URL.Path == "/__mockctl/events" {
		return true
	}
	pref := r.Header.Get("Prefer")
	q := r.URL.Query()
	if _, _, ok := runtime.ExtractSyntheticSizeAndSpeed(r); ok {
		return true
	}
	return strings.Contains(r.Header.Get("Accept"), "text/event-stream") ||
		strings.Contains(pref, "sse-") || strings.Contains(pref, "drip=") ||
		q.Get("__sse_count") != "" || q.Get("__drip") != ""
}

func splitPreferDirectives(prefer string) []string {
	if prefer == "" {
		return nil
	}
	var out []string
	inQuote := false
	start := 0
	for i := 0; i <= len(prefer); i++ {
		if i < len(prefer) && prefer[i] == '"' {
			inQuote = !inQuote
			continue
		}
		if i == len(prefer) || (!inQuote && (prefer[i] == ',' || prefer[i] == ';')) {
			if part := strings.TrimSpace(prefer[start:i]); part != "" {
				out = append(out, part)
			}
			start = i + 1
		}
	}
	return out
}

func preferAndQueryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var overrideCode int
		var delayMs int
		var seedStr string

		// 1. RFC 7240 Prefer header overrides (lowest of the 3 per-request overrides)
		for _, part := range splitPreferDirectives(r.Header.Get("Prefer")) {
			if strings.HasPrefix(part, "code=") {
				if c, err := strconv.Atoi(strings.TrimPrefix(part, "code=")); err == nil && c >= 100 && c <= 599 {
					overrideCode = c
				}
			} else if strings.HasPrefix(part, "wait=") {
				if w, err := strconv.Atoi(strings.TrimPrefix(part, "wait=")); err == nil && w > 0 {
					delayMs = w
				}
			} else if strings.HasPrefix(part, "seed=") {
				seedStr = strings.TrimPrefix(part, "seed=")
			}
		}

		// 2. Vendor headers (overrides Prefer headers)
		if sCode := r.Header.Get("X-Mockctl-Status"); sCode != "" {
			if c, err := strconv.Atoi(sCode); err == nil && c >= 100 && c <= 599 {
				overrideCode = c
			}
		} else if sCode := r.Header.Get("X-Mockctl-Code"); sCode != "" {
			if c, err := strconv.Atoi(sCode); err == nil && c >= 100 && c <= 599 {
				overrideCode = c
			}
		}
		if sDelay := r.Header.Get("X-Mockctl-Delay"); sDelay != "" {
			if d, err := strconv.Atoi(sDelay); err == nil && d > 0 {
				delayMs = d
			}
		}
		if sSeed := r.Header.Get("X-Mockctl-Seed"); sSeed != "" {
			seedStr = sSeed
		}

		// 3. Query parameter overrides (highest precedence)
		if qCode := r.URL.Query().Get("__code"); qCode != "" {
			if code, err := strconv.Atoi(qCode); err == nil && code >= 100 && code <= 599 {
				overrideCode = code
			}
		}
		if qDelay := r.URL.Query().Get("__delay"); qDelay != "" {
			if d, err := strconv.Atoi(qDelay); err == nil && d > 0 {
				delayMs = d
			}
		}
		if qSeed := r.URL.Query().Get("__seed"); qSeed != "" {
			seedStr = qSeed
		}

		if seedStr != "" {
			w.Header().Set("X-Mockctl-Seed", shared.StripCRLF(seedStr))
		}

		if delayMs > 0 {
			if delayMs > 60000 {
				delayMs = 60000
			}
			if !sleepWithContext(r.Context(), time.Duration(delayMs)*time.Millisecond) {
				return
			}
		}

		if overrideCode > 0 {
			if overrideCode == http.StatusTooManyRequests || overrideCode == http.StatusServiceUnavailable {
				w.Header().Set("Retry-After", "1")
			}
			writer := &statusOverrideWriter{
				ResponseWriter: w,
				overrideStatus: overrideCode,
			}
			next.ServeHTTP(writer, r)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func coverageMiddleware(tracker *CoverageTracker) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if tracker != nil {
				tracker.RecordHit(r.Method + " " + r.URL.Path)
			}
			next.ServeHTTP(w, r)
		})
	}
}

func maxBodyBytesMiddleware(maxBytes int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if maxBytes > 0 && r.ContentLength > maxBytes {
				shared.WriteErrorOrProblem(w, r, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Payload Too Large", "Request payload exceeds maximum allowed size", map[string]any{
					"success": false,
					"error":   map[string]any{"code": "PAYLOAD_TOO_LARGE", "message": "Request payload exceeds maximum allowed size"},
				})
				return
			}
			if maxBytes > 0 && r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			}
			next.ServeHTTP(w, r)
		})
	}
}

type headResponseWriter struct {
	http.ResponseWriter
	wroteHeader bool
}

func (w *headResponseWriter) Write(b []byte) (int, error) {
	return len(b), nil
}

func (w *headResponseWriter) WriteHeader(statusCode int) {
	if !w.wroteHeader {
		w.wroteHeader = true
		w.ResponseWriter.WriteHeader(statusCode)
	}
}

func (w *headResponseWriter) Flush() { forwardFlush(w.ResponseWriter) }

func (w *headResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return forwardHijack(w.ResponseWriter)
}

func (w *headResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func headMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			r2 := r.Clone(r.Context())
			r2.Method = http.MethodGet
			hw := &headResponseWriter{ResponseWriter: w}
			next.ServeHTTP(hw, r2)
			return
		}
		next.ServeHTTP(w, r)
	})
}
