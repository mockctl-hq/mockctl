package app

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/project"
	"github.com/mockctl-hq/mockctl/internal/runtime"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

func corsMiddleware(opts ServeOptions, endpoints []project.EndpointHandler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if opts.NoCORS {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// W3C cross-origin isolation for Wasm/SharedArrayBuffer clients (Section 6.153).
			w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
			reqOrigin := shared.StripCRLF(r.Header.Get("Origin"))

			// Validate origin whitelist when configured (Section 6.195)
			if opts.CORSOrigins != "" && reqOrigin != "" && !IsOriginAllowed(opts.CORSOrigins, reqOrigin) {
				if r.Method == http.MethodOptions {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusForbidden)
					_, _ = w.Write([]byte(`{"error":"Origin not allowed by CORS policy"}`))
					return
				}
				next.ServeHTTP(w, r)
				return
			}
			if reqOrigin == "" && r.Method == http.MethodOptions && opts.CORSOrigins != "" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":"Origin not allowed by CORS policy"}`))
				return
			}
			// Section 6.5: Omit CORS headers gracefully when no Origin header is sent (except preflight OPTIONS)
			if reqOrigin == "" && r.Method != http.MethodOptions {
				next.ServeHTTP(w, r)
				return
			}

			allowCreds := opts.CORSCredentials && reqOrigin != "" && reqOrigin != "*"
			if allowCreds {
				w.Header().Set("Access-Control-Allow-Origin", reqOrigin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
			} else if reqOrigin != "" {
				w.Header().Set("Access-Control-Allow-Origin", reqOrigin)
			} else {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			}

			w.Header().Set("Access-Control-Allow-Methods", dynamicAllowMethods(r.URL.Path, endpoints))
			if allowCreds {
				if reqHdrs := shared.StripCRLF(r.Header.Get("Access-Control-Request-Headers")); reqHdrs != "" {
					w.Header().Set("Access-Control-Allow-Headers", reqHdrs)
				} else {
					w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With")
				}
			} else {
				w.Header().Set("Access-Control-Allow-Headers", "*")
				w.Header().Set("Access-Control-Expose-Headers", "*")
			}
			runtime.MergeVaryHeader(w, "Origin, Accept-Encoding")
			if r.Header.Get("Access-Control-Request-Private-Network") == "true" {
				w.Header().Set("Access-Control-Allow-Private-Network", "true")
			}
			if opts.CORSMaxAge >= 0 {
				w.Header().Set("Access-Control-Max-Age", strconv.Itoa(opts.CORSMaxAge))
			}

			if r.Method == http.MethodOptions && r.RequestURI != "*" {
				w.WriteHeader(http.StatusNoContent)
				return
			}

			if reqOrigin != "" {
				cw := &corsExposeWriter{
					ResponseWriter: w,
					suppressed:     parseSuppressedHeaderSet(opts.SuppressHeaders),
				}
				next.ServeHTTP(cw, r)
				cw.applyExposeHeaders()
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// MatchCORSOrigin checks if the incoming request origin matches a configured CORS origin rule (RFC 6.280).
func MatchCORSOrigin(pattern, origin string) bool {
	pattern = strings.TrimSpace(pattern)
	origin = strings.TrimSpace(origin)
	if pattern == "" || origin == "" {
		return false
	}
	if pattern == "*" || pattern == origin {
		return true
	}

	// 1. If pattern contains wildcard glob with protocol (e.g. "https://*-preview.vercel.app", "http://localhost:*")
	if strings.Contains(pattern, "://") {
		regexPat := "^" + strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, `.*`) + "$"
		if matched, err := regexp.MatchString(regexPat, origin); err == nil && matched {
			return true
		}
		return false
	}

	// 2. Pattern is domain/subdomain wildcard (e.g. "*.staging.example.com", "localhost:*")
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	host := u.Hostname()
	port := u.Port()
	fullHost := u.Host // host:port if port exists

	// Check host with port if pattern has port (e.g. "localhost:*")
	if strings.Contains(pattern, ":") {
		regexPat := "^" + strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, `.*`) + "$"
		if matched, err := regexp.MatchString(regexPat, fullHost); err == nil && matched {
			return true
		}
	}

	// Subdomain wildcard (e.g. "*.staging.example.com")
	if strings.HasPrefix(pattern, "*.") {
		domain := strings.TrimPrefix(pattern, "*.")
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}

	// Hostname glob (e.g. "*-preview.domain.com")
	regexPat := "^" + strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, `.*`) + "$"
	if matched, err := regexp.MatchString(regexPat, host); err == nil && matched {
		return true
	}

	_ = port
	return false
}

// IsOriginAllowed evaluates an incoming Origin against a comma-separated whitelist of rules.
func IsOriginAllowed(originsList, origin string) bool {
	if originsList == "" {
		return true
	}
	if origin == "" {
		return false
	}
	for _, p := range strings.Split(originsList, ",") {
		if MatchCORSOrigin(p, origin) {
			return true
		}
	}
	return false
}
