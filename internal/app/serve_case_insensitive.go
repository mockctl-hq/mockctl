package app

import (
	"net/http"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/project"
)

// caseInsensitiveRoutingMiddleware enables case-insensitive route path matching when configured.
func caseInsensitiveRoutingMiddleware(opts ServeOptions, endpoints map[string]generator.EndpointHandler) func(http.Handler) http.Handler {
	if !opts.CaseInsensitiveRoutes || len(endpoints) == 0 {
		return func(next http.Handler) http.Handler {
			return next
		}
	}

	// Index canonical routes by lowercased template
	canonicalRoutes := make(map[string]string, len(endpoints))
	for _, ep := range endpoints {
		lower := strings.ToLower(ep.Path)
		canonicalRoutes[lower] = ep.Path
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.Path
			if path == "" || path == "/" {
				next.ServeHTTP(w, r)
				return
			}

			// If path contains uppercase characters, attempt case-insensitive resolution
			lowerPath := strings.ToLower(path)
			if lowerPath != path {
				// 1. Direct lower match
				if canonical, ok := canonicalRoutes[lowerPath]; ok {
					r.URL.Path = canonical
					next.ServeHTTP(w, r)
					return
				}

				// 2. Pattern match for parameterized routes (e.g. /users/{id})
				for lowerPattern, canonicalPattern := range canonicalRoutes {
					if matchPattern(lowerPath, lowerPattern) {
						// Preserve original path parameter values by mapping segments
						rewritten := reconcileParameterizedPath(path, canonicalPattern)
						r.URL.Path = rewritten
						break
					}
				}
			}

			next.ServeHTTP(w, r)
		})
	}
}

func matchPattern(path, pattern string) bool {
	pathParts := strings.Split(strings.Trim(path, "/"), "/")
	patternParts := strings.Split(strings.Trim(pattern, "/"), "/")
	if len(pathParts) != len(patternParts) {
		return false
	}
	for i := range pathParts {
		if strings.HasPrefix(patternParts[i], "{") && strings.HasSuffix(patternParts[i], "}") {
			continue
		}
		if pathParts[i] != patternParts[i] {
			return false
		}
	}
	return true
}

func reconcileParameterizedPath(originalPath, canonicalPattern string) string {
	origParts := strings.Split(strings.Trim(originalPath, "/"), "/")
	canonParts := strings.Split(strings.Trim(canonicalPattern, "/"), "/")
	if len(origParts) != len(canonParts) {
		return originalPath
	}

	res := make([]string, len(canonParts))
	for i := range canonParts {
		if strings.HasPrefix(canonParts[i], "{") && strings.HasSuffix(canonParts[i], "}") {
			res[i] = origParts[i] // Preserve original casing of parameter value
		} else {
			res[i] = canonParts[i] // Use canonical casing of route segment
		}
	}
	return "/" + strings.Join(res, "/")
}

// dynamicAllowMethods computes route-specific Access-Control-Allow-Methods for CORS preflight (RFC 6.127).
func dynamicAllowMethods(reqPath string, endpoints []project.EndpointHandler) string {
	methodMap := make(map[string]bool)
	for _, ep := range endpoints {
		if ep.Path == reqPath || matchPattern(reqPath, ep.Path) {
			methodMap[strings.ToUpper(ep.Method)] = true
		}
	}
	if len(methodMap) == 0 {
		return "GET, POST, PUT, DELETE, PATCH, OPTIONS, HEAD"
	}
	methodMap["OPTIONS"] = true
	if methodMap["GET"] {
		methodMap["HEAD"] = true
	}
	var res []string
	for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"} {
		if methodMap[m] {
			res = append(res, m)
		}
	}
	return strings.Join(res, ", ")
}
