package app

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

// decompressBodyMiddleware transparently decompresses gzip/deflate request payloads with decompressed size bounding.
func decompressBodyMiddleware(strict bool, maxBytes ...int64) func(http.Handler) http.Handler {
	limit := int64(10 * 1024 * 1024)
	if len(maxBytes) > 0 && maxBytes[0] > 0 {
		limit = maxBytes[0]
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			encoding := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Encoding")))
			if encoding == "" || encoding == "identity" || r.Body == nil {
				next.ServeHTTP(w, r)
				return
			}

			switch encoding {
			case "gzip":
				gzReader, err := gzip.NewReader(r.Body)
				if err != nil {
					shared.WriteErrorOrProblem(w, r, http.StatusBadRequest, "INVALID_GZIP", "Bad Request", "Failed to decompress gzip request body", map[string]any{
						"error": "INVALID_GZIP", "message": "Failed to decompress gzip request body",
					})
					return
				}
				r.Body = http.MaxBytesReader(w, gzReader, limit)
				r.Header.Del("Content-Encoding")
			case "deflate":
				zReader, err := zlib.NewReader(r.Body)
				if err != nil {
					shared.WriteErrorOrProblem(w, r, http.StatusBadRequest, "INVALID_DEFLATE", "Bad Request", "Failed to decompress deflate request body", map[string]any{
						"error": "INVALID_DEFLATE", "message": "Failed to decompress deflate request body",
					})
					return
				}
				r.Body = http.MaxBytesReader(w, zReader, limit)
				r.Header.Del("Content-Encoding")
			default:
				if strict {
					w.Header().Set("Accept-Encoding", "gzip, deflate")
					msg := fmt.Sprintf("Unsupported Content-Encoding '%s'. Supported decompressors: gzip, deflate", encoding)
					resp := map[string]any{
						"error":   "Unsupported Media Type",
						"status":  http.StatusUnsupportedMediaType,
						"message": msg,
						"code":    "UNSUPPORTED_MEDIA_TYPE",
					}
					shared.WriteErrorOrProblem(w, r, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Unsupported Media Type", msg, resp)
					return
				}
			}

			next.ServeHTTP(w, r)
		})
	}
}

// sessionMiddleware extracts X-Mockctl-Session or ?__session query param for multi-tenant isolation.
// sessionMiddleware extracts X-Mockctl-Session, mockctl_session cookie, or ?__session query param (RFC 6.166).
// resolveSessionID extracts the tenant session identifier from the request
// header, browser cookie, or query parameter (in that precedence order).
func resolveSessionID(r *http.Request) string {
	sessionID := r.Header.Get("X-Mockctl-Session")
	if sessionID == "" {
		if cookie, err := r.Cookie("mockctl_session"); err == nil && cookie.Value != "" {
			sessionID = cookie.Value
		}
	}
	if sessionID == "" {
		sessionID = r.URL.Query().Get("__session")
	}
	if sessionID != "" {
		sessionID = shared.StripCRLF(sessionID)
	}
	return sessionID
}

func sessionMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if sessionID := resolveSessionID(r); sessionID != "" {
			w.Header().Set("X-Mockctl-Session", sessionID)
			r = r.WithContext(shared.ContextWithSession(r.Context(), sessionID))
		}
		next.ServeHTTP(w, r)
	})
}

// tracingMiddleware automatically propagates W3C Trace Context and microservice correlation headers.
func tracingMiddleware(next http.Handler) http.Handler {
	headersToPropagate := []string{
		"traceparent",
		"tracestate",
		"X-Correlation-ID",
		"X-Request-ID",
		"X-Trace-ID",
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Generate a correlation ID when the client did not supply one (RFC 9110 observability).
		if r.Header.Get("X-Request-ID") == "" {
			r.Header.Set("X-Request-ID", uuid.NewString())
		}
		for _, h := range headersToPropagate {
			if val := r.Header.Get(h); val != "" {
				w.Header().Set(h, shared.StripCRLF(val))
			}
		}
		next.ServeHTTP(w, r)
	})
}

// dynamicCookieMiddleware injects custom Set-Cookie headers per request via Prefer: cookie= or ?__cookie=.
func dynamicCookieMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookieVal := ""

		// 1. Prefer: cookie="foo=bar; Path=/; HttpOnly"
		prefer := r.Header.Get("Prefer")
		if prefer != "" {
			for _, part := range strings.Split(prefer, ",") {
				part = strings.TrimSpace(part)
				if strings.HasPrefix(strings.ToLower(part), "cookie=") {
					raw := strings.TrimPrefix(part, "cookie=")
					cookieVal = strings.Trim(raw, "\"")
					break
				}
			}
		}

		// 2. Query parameter ?__cookie=foo=bar (or ?__cookie=foo:bar)
		if cookieVal == "" {
			if qCookie := r.URL.Query().Get("__cookie"); qCookie != "" {
				if name, value, ok := strings.Cut(qCookie, ":"); ok {
					cookieVal = name + "=" + value
				} else {
					cookieVal = qCookie
				}
			}
		}

		if cookieVal != "" && !shared.HasCRLF(cookieVal) {
			w.Header().Add("Set-Cookie", cookieVal)
		}

		next.ServeHTTP(w, r)
	})
}

// slowDripMiddleware progressively streams response bodies in 64-byte chunks with simulated delays.
func slowDripMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dripDelayMs := 0

		// Check Prefer: drip=N
		prefer := r.Header.Get("Prefer")
		if prefer != "" {
			for _, part := range strings.Split(prefer, ",") {
				part = strings.TrimSpace(part)
				if strings.HasPrefix(strings.ToLower(part), "drip=") {
					raw := strings.TrimPrefix(part, "drip=")
					if n, err := strconv.Atoi(raw); err == nil && n > 0 {
						dripDelayMs = n
						break
					}
				}
			}
		}

		// Check ?__drip=N
		if dripDelayMs == 0 {
			if qDrip := r.URL.Query().Get("__drip"); qDrip != "" {
				if n, err := strconv.Atoi(qDrip); err == nil && n > 0 {
					dripDelayMs = n
				}
			}
		}

		if dripDelayMs <= 0 {
			next.ServeHTTP(w, r)
			return
		}

		// Buffering writer to capture the response before slow-dripping
		bw := &bufferedResponseWriter{
			header:     make(http.Header),
			body:       &bytes.Buffer{},
			statusCode: http.StatusOK,
		}

		next.ServeHTTP(bw, r)

		// Copy headers to real ResponseWriter
		for k, vv := range bw.header {
			for _, v := range vv {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(bw.statusCode)

		flusher, isFlusher := w.(http.Flusher)
		bodyBytes := bw.body.Bytes()
		chunkSize := 64

		for i := 0; i < len(bodyBytes); i += chunkSize {
			select {
			case <-r.Context().Done():
				return // Client disconnected
			default:
			}

			end := i + chunkSize
			if end > len(bodyBytes) {
				end = len(bodyBytes)
			}

			_, _ = w.Write(bodyBytes[i:end])
			if isFlusher {
				flusher.Flush()
			}

			if !sleepWithContext(r.Context(), time.Duration(dripDelayMs)*time.Millisecond) {
				return
			}
		}
	})
}

type bufferedResponseWriter struct {
	header     http.Header
	body       *bytes.Buffer
	statusCode int
}

func (b *bufferedResponseWriter) Header() http.Header {
	return b.header
}

func (b *bufferedResponseWriter) Write(p []byte) (int, error) {
	return b.body.Write(p)
}

func (b *bufferedResponseWriter) WriteHeader(statusCode int) {
	b.statusCode = statusCode
}

// uriLengthGuardMiddleware enforces RFC 9110 414 URI Too Long bounding guard.
func uriLengthGuardMiddleware(maxBytes int) func(http.Handler) http.Handler {
	if maxBytes <= 0 {
		maxBytes = 8192
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			uriLen := len(r.RequestURI)
			if uriLen == 0 && r.URL != nil {
				uriLen = len(r.URL.RequestURI())
			}
			if uriLen > maxBytes {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusRequestURITooLong)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error":  "Request URI exceeds maximum allowed length of 8192 bytes",
					"status": http.StatusRequestURITooLong,
					"code":   "URI_TOO_LONG",
					"length": uriLen,
					"max":    maxBytes,
				})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
