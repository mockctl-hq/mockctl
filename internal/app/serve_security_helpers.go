package app

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/project"
	"github.com/mockctl-hq/mockctl/internal/runtime"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

func sleepWithContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return true
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func maskHeaderValues(headers http.Header, sanitizeANSI bool) map[string][]string {
	masked := make(map[string][]string, len(headers))
	for k, vals := range headers {
		lower := strings.ToLower(k)
		if lower == "authorization" || lower == "cookie" || lower == "set-cookie" ||
			lower == "x-api-key" || lower == "x-auth-token" || lower == "proxy-authorization" ||
			lower == "x-webhook-secret" || lower == "x-mockctl-token" {
			masked[k] = []string{"[REDACTED]"}
			continue
		}
		cleanVals := make([]string, len(vals))
		for i, v := range vals {
			cv := shared.StripCRLF(v)
			if sanitizeANSI {
				cv = shared.SanitizeANSI(cv)
			}
			cleanVals[i] = cv
		}
		masked[k] = cleanVals
	}
	return masked
}

func maskQueryValues(q url.Values) url.Values {
	out := make(url.Values, len(q))
	for k, vals := range q {
		lower := strings.ToLower(k)
		if lower == "api_key" || lower == "apikey" || lower == "token" ||
			lower == "access_token" || lower == "secret" || lower == "password" ||
			lower == "client_secret" || lower == "key" {
			out[k] = []string{"[REDACTED]"}
		} else {
			clean := make([]string, len(vals))
			for i, v := range vals {
				clean[i] = shared.StripCRLF(v)
			}
			out[k] = clean
		}
	}
	return out
}

func findEndpointMeta(endpoints []project.EndpointHandler, method, reqPath string) (string, string) {
	for _, ep := range endpoints {
		if !strings.EqualFold(ep.Method, method) {
			continue
		}
		if matchEndpointPath(ep.Path, reqPath) {
			return ep.OperationID, ep.Summary
		}
	}
	return "", ""
}

func matchEndpointPath(pattern, reqPath string) bool {
	if pattern == reqPath {
		return true
	}
	pParts := strings.Split(strings.Trim(pattern, "/"), "/")
	rParts := strings.Split(strings.Trim(reqPath, "/"), "/")
	if len(pParts) != len(rParts) {
		return false
	}
	for i := range pParts {
		if strings.HasPrefix(pParts[i], "{") && strings.HasSuffix(pParts[i], "}") {
			continue
		}
		if pParts[i] != rParts[i] {
			return false
		}
	}
	return true
}

func resolveForwardedOrigin(r *http.Request) string {
	return strings.TrimSuffix(runtime.ResolveClientBaseURL(r), "/")
}

func parseSuppressedHeaderSet(raw string) map[string]bool {
	if raw == "" {
		return nil
	}
	res := make(map[string]bool)
	for _, tok := range strings.Split(raw, ",") {
		if t := strings.ToLower(strings.TrimSpace(tok)); t != "" {
			res[t] = true
		}
	}
	return res
}

type corsExposeWriter struct {
	http.ResponseWriter
	wroteHeader bool
	suppressed  map[string]bool
}

var excludedExposeHeaders = map[string]bool{
	"set-cookie":         true,
	"authorization":      true,
	"www-authenticate":   true,
	"proxy-authenticate": true,
	"cookie":             true,
	"x-api-key":          true,
	"x-auth-token":       true,
	"x-webhook-secret":   true,
	"x-mockctl-token":    true,
}

func (c *corsExposeWriter) applyExposeHeaders() {
	if c.wroteHeader {
		return
	}
	c.wroteHeader = true
	h := c.ResponseWriter.Header()
	var expose []string
	for k := range h {
		lk := strings.ToLower(k)
		if excludedExposeHeaders[lk] || c.suppressed[lk] || strings.HasPrefix(lk, "access-control-") {
			continue
		}
		expose = append(expose, k)
	}
	if len(expose) > 0 {
		h.Set("Access-Control-Expose-Headers", strings.Join(expose, ", "))
	} else {
		h.Del("Access-Control-Expose-Headers")
	}
}

func (c *corsExposeWriter) WriteHeader(code int) {
	c.applyExposeHeaders()
	c.ResponseWriter.WriteHeader(code)
}

func (c *corsExposeWriter) Write(b []byte) (int, error) {
	c.applyExposeHeaders()
	return c.ResponseWriter.Write(b)
}

func forwardFlush(w http.ResponseWriter) {
	if fl, ok := w.(http.Flusher); ok {
		fl.Flush()
	}
}

func forwardHijack(w http.ResponseWriter) (net.Conn, *bufio.ReadWriter, error) {
	if hj, ok := w.(http.Hijacker); ok {
		return hj.Hijack()
	}
	return nil, nil, http.ErrNotSupported
}

func (c *corsExposeWriter) Flush() { forwardFlush(c.ResponseWriter) }

func (c *corsExposeWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return forwardHijack(c.ResponseWriter)
}

func (c *corsExposeWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

type customHeaderPostWriter struct {
	http.ResponseWriter
	headers  []string
	skipKeys map[string]bool
	applied  bool
	hijacked bool
}

func perRequestOverrideHeaderKeys(r *http.Request) map[string]bool {
	if r == nil {
		return nil
	}
	keys := make(map[string]bool)
	recordPair := func(raw string) {
		if parts := strings.SplitN(raw, ":", 2); len(parts) == 2 {
			if k := http.CanonicalHeaderKey(shared.StripCRLF(strings.TrimSpace(parts[0]))); k != "" {
				keys[k] = true
			}
		}
	}
	for _, qHdr := range r.URL.Query()["__header"] {
		recordPair(qHdr)
	}
	for _, part := range splitPreferDirectives(r.Header.Get("Prefer")) {
		if strings.HasPrefix(part, "header=") {
			recordPair(strings.Trim(strings.TrimPrefix(part, "header="), "\""))
		}
	}
	return keys
}

func (c *customHeaderPostWriter) apply() {
	if c.applied || c.hijacked {
		return
	}
	c.applied = true
	for _, h := range c.headers {
		parts := strings.SplitN(h, ":", 2)
		if len(parts) == 2 {
			k := http.CanonicalHeaderKey(shared.StripCRLF(strings.TrimSpace(parts[0])))
			v := shared.StripCRLF(strings.TrimSpace(parts[1]))
			if k != "" && !c.skipKeys[k] {
				c.ResponseWriter.Header().Set(k, v)
			}
		}
	}
}

func (c *customHeaderPostWriter) WriteHeader(code int) {
	c.apply()
	c.ResponseWriter.WriteHeader(code)
}

func (c *customHeaderPostWriter) Write(b []byte) (int, error) {
	c.apply()
	return c.ResponseWriter.Write(b)
}

func (c *customHeaderPostWriter) Flush() { forwardFlush(c.ResponseWriter) }

func (c *customHeaderPostWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	c.hijacked = true
	return forwardHijack(c.ResponseWriter)
}

func (c *customHeaderPostWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }
