package app

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

// applyCacheSimulation handles per-request RFC 9111 cache overrides via Prefer / query parameters (Section 6.272).
func applyCacheSimulation(w http.ResponseWriter, r *http.Request) {
	if r == nil {
		return
	}
	if ageStr := r.URL.Query().Get("__age"); ageStr != "" {
		if age, err := strconv.Atoi(ageStr); err == nil && age >= 0 {
			w.Header().Set("Age", strconv.Itoa(age))
		}
	}
	if cc := r.URL.Query().Get("__cache_control"); cc != "" {
		w.Header().Set("Cache-Control", shared.StripCRLF(cc))
		w.Header().Del("Pragma")
		w.Header().Del("Expires")
	}
	if pref := r.Header.Get("Prefer"); pref != "" {
		// splitPreferDirectives is quote-aware, so comma-separated values inside
		// cache-control="max-age=60, stale-while-revalidate=120" stay intact.
		for _, sub := range splitPreferDirectives(pref) {
			sub = strings.TrimSpace(sub)
			lower := strings.ToLower(sub)
			if strings.HasPrefix(lower, "age=") {
				if age, err := strconv.Atoi(strings.Trim(sub[4:], "\"")); err == nil && age >= 0 {
					w.Header().Set("Age", strconv.Itoa(age))
				}
			} else if strings.HasPrefix(lower, "cache-control=") {
				ccVal := strings.Trim(sub[len("cache-control="):], "\"")
				if ccVal != "" {
					w.Header().Set("Cache-Control", shared.StripCRLF(ccVal))
					w.Header().Del("Pragma")
					w.Header().Del("Expires")
				}
			}
		}
	}
}

// cacheSimulationMiddleware computes HTTP Age and Cache-Control headers from entity updatedAt timestamps (--cache-simulation).
func cacheSimulationMiddleware(enabled bool) func(http.Handler) http.Handler {
	if !enabled {
		return func(next http.Handler) http.Handler { return next }
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if (r.Method != http.MethodGet && r.Method != http.MethodHead) || isStreamingRequest(r) {
				next.ServeHTTP(w, r)
				return
			}
			crw := &cacheSimResponseWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(crw, r)
			if crw.hijacked {
				return
			}
			if crw.status == http.StatusOK && w.Header().Get("Age") == "" {
				if age := extractCacheAgeFromJSON(crw.buf.Bytes()); age >= 0 {
					w.Header().Set("Age", strconv.Itoa(age))
					w.Header().Set("Cache-Control", "public, max-age=3600")
					w.Header().Del("Pragma")
					w.Header().Del("Expires")
					w.Header().Set("X-Cache", "HIT")
				}
			}
			w.WriteHeader(crw.status)
			if crw.buf.Len() > 0 && r.Method != http.MethodHead {
				_, _ = w.Write(crw.buf.Bytes())
			}
		})
	}
}

type cacheSimResponseWriter struct {
	http.ResponseWriter
	status   int
	buf      bytes.Buffer
	hijacked bool
}

func (c *cacheSimResponseWriter) WriteHeader(code int) { c.status = code }
func (c *cacheSimResponseWriter) Write(b []byte) (int, error) {
	return c.buf.Write(b)
}
func (c *cacheSimResponseWriter) Flush() { forwardFlush(c.ResponseWriter) }
func (c *cacheSimResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	c.hijacked = true
	return forwardHijack(c.ResponseWriter)
}
func (c *cacheSimResponseWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func extractCacheAgeFromJSON(raw []byte) int {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return -1
	}
	var doc map[string]any
	if err := json.Unmarshal(trimmed, &doc); err != nil {
		return -1
	}
	for _, key := range []string{"updatedAt", "updated_at"} {
		if s, ok := doc[key].(string); ok && strings.TrimSpace(s) != "" {
			if t, err := time.Parse(time.RFC3339, s); err == nil {
				age := int(time.Since(t).Seconds())
				if age < 0 {
					age = 0
				}
				return age
			}
		}
	}
	return -1
}
