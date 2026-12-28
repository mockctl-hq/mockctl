package app

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"

	"golang.org/x/time/rate"
)

// writeAdminError writes the PKS-027 §2.2 error envelope.
func writeAdminError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"success": false,
		"error": map[string]any{
			"code":    code,
			"message": message,
			"status":  status,
		},
	})
}

// writeAdminMethodNotAllowed writes a 405 in the error envelope.
func writeAdminMethodNotAllowed(w http.ResponseWriter) {
	writeAdminError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed for this endpoint")
}

// writeAdminData writes a success response in the PKS-027 §2.1 envelope
// shape ({success:true,data:...}). When the payload is a JSON object its
// fields are also kept at the top level for backward compatibility with
// existing admin clients/tests (the `data` key carries the same object);
// payloads that already are complete envelopes pass through unchanged.
// Array/scalar payloads are carried under `data` only.
func writeAdminData(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// Normalize structs/slices/maps through JSON for uniform handling.
	raw, err := json.Marshal(payload)
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": payload})
		return
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": payload})
		return
	}
	if obj, ok := decoded.(map[string]any); ok {
		_, hasSuccess := obj["success"]
		_, hasData := obj["data"]
		if hasSuccess && hasData {
			_ = json.NewEncoder(w).Encode(obj)
			return
		}
		out := make(map[string]any, len(obj)+2)
		for k, v := range obj {
			out[k] = v
		}
		out["success"] = true
		out["data"] = obj
		_ = json.NewEncoder(w).Encode(out)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": decoded})
}

// adminContractMiddleware enforces the PKS-027 request contract on the
// serve admin path (§7 Accept-Version, §2 Content-Type/415) after admin
// authentication has passed. Exemptions: health carve-outs, CORS preflight
// (OPTIONS), inbound webhook receiver (arbitrary bodies), and the RFC
// OAuth endpoints under /__mockctl/oauth/* (form-encoded per RFC 6749;
// EDL-062). SSE GET accepts ?version=v1 fallback (EventSource cannot set
// custom headers), mirroring the legacy runtime.
func adminContractMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if unauthenticatedAdminPaths[path] || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		// SSE streams (browser EventSource cannot set custom headers),
		// redirect-simulation utilities (followed by the app under test as
		// ordinary traffic), and the inbound webhook receiver (mock surface
		// per EDL-062 extension — external senders send HMAC signatures, not
		// Mockctl admin headers) are exempt from the version/content contract.
		if (path == "/__mockctl/events" && r.Method == http.MethodGet) || strings.HasPrefix(path, "/__mockctl/redirect/") || strings.HasPrefix(path, "/__mockctl/webhooks/receive/") {
			next.ServeHTTP(w, r)
			return
		}

		// §7: every admin request must carry Accept-Version: v1.
		version := r.Header.Get("Accept-Version")
		if version != "v1" {
			writeAdminError(w, http.StatusBadRequest, "BAD_REQUEST", "Accept-Version header must be v1")
			return
		}

		// §2: body-bearing mutations must be application/json (415).
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch:
			if r.ContentLength != 0 && !contractContentTypeExempt(path) {
				ct := r.Header.Get("Content-Type")
				if !strings.HasPrefix(ct, "application/json") && !strings.HasPrefix(ct, "multipart/form-data") {
					writeAdminError(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Content-Type must be application/json")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func contractContentTypeExempt(path string) bool {
	return strings.HasPrefix(path, "/__mockctl/webhooks/receive/") ||
		strings.HasPrefix(path, "/__mockctl/oauth/")
}

// --- Admin CORS (PKS-027 §5.3, EDL-061) ---

// adminCorsMiddleware applies the fixed admin CORS contract to every
// /__mockctl/ response regardless of the mock-traffic --no-cors toggle,
// and answers preflight OPTIONS before admin authentication (browsers
// send no auth headers on preflight). Applied outermost on the
// management handler.
func adminCorsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/__mockctl" || strings.HasPrefix(r.URL.Path, "/__mockctl/") {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", "*")
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Accept-Version")
			if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// --- Admin rate limiting (PKS-027 §5.4) ---

// adminRateLimiter is a per-client token bucket (100 req/s sustained,
// burst 100) for the serve admin path.
type adminRateLimiter struct {
	mu       sync.Mutex
	limiters map[string]*rate.Limiter
}

func newAdminRateLimiter() *adminRateLimiter {
	return &adminRateLimiter{limiters: make(map[string]*rate.Limiter)}
}

func (l *adminRateLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	lim, ok := l.limiters[key]
	if !ok {
		if len(l.limiters) > 1024 {
			// Opportunistic prune of refilled (idle) buckets.
			for k, v := range l.limiters {
				if v.Tokens() >= 100 {
					delete(l.limiters, k)
				}
			}
		}
		lim = rate.NewLimiter(rate.Limit(100), 100)
		l.limiters[key] = lim
	}
	return lim.Allow()
}

func adminClientKey(remoteAddr string) string {
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		return host
	}
	return strings.Trim(remoteAddr, "[]")
}
