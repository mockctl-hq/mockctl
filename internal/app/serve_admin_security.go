package app

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

// unauthenticatedAdminPaths are the health carve-outs (EDL-058): probes must
// work without any token, from any origin. Bare aliases (/healthz etc.)
// were removed by EDL-061 — probes live only inside /__mockctl/.
var unauthenticatedAdminPaths = map[string]bool{
	"/__mockctl/health":       true,
	"/__mockctl/health/live":  true,
	"/__mockctl/health/ready": true,
}

// adminSecurityMiddleware guards /__mockctl/* administrative endpoints per
// EDL-058 (PKS-027 v1.1 §§5–6):
//   - Health probes: unauthenticated carve-out.
//   - Loopback: read-only GET/HEAD token-free; mutating methods require a
//     valid Bearer token (401 on missing/invalid).
//   - Non-loopback: denied by default (403, even with a valid token);
//     allowed only under the --admin-allow-remote opt-in with a valid
//     token (401 on missing/invalid; fail-closed 403 when unconfigured).
func adminSecurityMiddleware(s *HeadlessServer) func(http.Handler) http.Handler {
	limiter := newAdminRateLimiter()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if unauthenticatedAdminPaths[r.URL.Path] {
				next.ServeHTTP(w, r)
				return
			}

			// EDL-062 extension (Batch 6 follow-up): the inbound webhook
			// receiver is mock surface, not admin surface — external senders
			// (the whole point of the endpoint) cannot hold a Mockctl admin
			// token. Its own HMAC verification still applies when a secret
			// is configured (enforced in the receiver handler itself).
			if strings.HasPrefix(r.URL.Path, "/__mockctl/webhooks/receive/") {
				next.ServeHTTP(w, r)
				return
			}

			// PKS-027 §5.4: hard 100 req/s per client on the admin path
			// (health carve-out above is exempt — probes poll legitimately).
			if !limiter.allow(adminClientKey(r.RemoteAddr)) {
				w.Header().Set("Retry-After", "1")
				writeAdminError(w, http.StatusTooManyRequests, "RATE_LIMIT_EXCEEDED", "Admin API rate limit exceeded")
				return
			}

			// Locality: the socket decides; forwarded headers can only
			// demote locality, never grant it (trustedProxyMiddleware
			// strips them from untrusted sockets before we ever run).
			isLocal := isLoopbackAddress(r.RemoteAddr)
			if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
				for _, ip := range strings.Split(fwd, ",") {
					cleanIP := strings.TrimSpace(ip)
					if cleanIP != "127.0.0.1" && cleanIP != "::1" && cleanIP != "localhost" {
						isLocal = false
						break
					}
				}
			}
			if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
				if realIP != "127.0.0.1" && realIP != "::1" && realIP != "localhost" {
					isLocal = false
				}
			}

			adminToken := ""
			allowRemote := false
			if s != nil {
				adminToken = s.opts.AdminToken
				allowRemote = s.opts.AdminAllowRemote
			}

			if isLocal {
				if r.Method == http.MethodGet || r.Method == http.MethodHead {
					next.ServeHTTP(w, r)
					return
				}
				// Mutating loopback calls always require the token.
				if !validAdminBearer(r, adminToken) {
					rejectAdminUnauthorized(w)
					return
				}
				next.ServeHTTP(w, r)
				return
			}

			// Non-loopback: secure-by-default deny (EDL-058).
			if !allowRemote || adminToken == "" {
				rejectAdminForbidden(w)
				return
			}
			if !validAdminBearer(r, adminToken) {
				rejectAdminUnauthorized(w)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// validAdminBearer reports whether the request carries a syntactically
// valid `Authorization: Bearer <token>` matching the configured token,
// compared in constant time. An empty configured token never matches.
func validAdminBearer(r *http.Request, expected string) bool {
	if expected == "" {
		return false
	}
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") {
		return false
	}
	token := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	if token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(expected)) == 1
}

func isLoopbackAddress(addr string) bool {
	clean := strings.TrimSpace(addr)
	if idx := strings.LastIndex(clean, ":"); idx != -1 {
		clean = clean[:idx]
	}
	clean = strings.Trim(clean, "[]")
	return clean == "127.0.0.1" || clean == "::1" || clean == "localhost" || clean == "@"
}

func rejectAdminForbidden(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte(`{"success":false,"error":{"code":"FORBIDDEN","message":"Admin API is restricted to localhost","status":403}}`))
}

func rejectAdminUnauthorized(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("WWW-Authenticate", "Bearer")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"success":false,"error":{"code":"UNAUTHORIZED","message":"A valid admin token is required","status":401}}`))
}
