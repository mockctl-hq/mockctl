package app

import (
	"net/http"
	"strings"
)

// methodOverrideMiddleware implements HTTP Method Tunneling (Edge Case 6.112).
// Inspects X-HTTP-Method-Override, X-Method-Override, and ?_method= on POST requests.
func methodOverrideMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			override := r.Header.Get("X-HTTP-Method-Override")
			if override == "" {
				override = r.Header.Get("X-Method-Override")
			}
			if override == "" {
				override = r.URL.Query().Get("_method")
			}
			if override != "" {
				upper := strings.ToUpper(strings.TrimSpace(override))
				switch upper {
				case http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodGet, http.MethodHead, http.MethodOptions:
					r.Method = upper
				case "TRACE", "CONNECT":
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusMethodNotAllowed)
					_, _ = w.Write([]byte(`{"success":false,"error":{"code":"METHOD_NOT_ALLOWED","message":"HTTP method tunneling into TRACE or CONNECT is prohibited"}}`))
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}
