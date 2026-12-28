package runtime

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// CheckSafeMethodMutations validates that safe HTTP methods (GET, HEAD, OPTIONS, TRACE)
// do not attempt state-altering mutations via query parameters (RFC 9110 Section 9.2.1).
// In strict mode, returns 405 Method Not Allowed. In lenient mode, strips directives.
func CheckSafeMethodMutations(w http.ResponseWriter, r *http.Request, strict bool) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions && r.Method != "TRACE" {
		return true
	}

	q := r.URL.Query()
	mutationKeys := []string{"_inc", "_dec", "inc", "dec", "_push", "_unshift", "_pull", "push", "unshift", "pull"}
	hasMutation := false
	for _, mk := range mutationKeys {
		if q.Get(mk) != "" {
			hasMutation = true
			break
		}
	}
	hasUnsafeBody := strict && r.ContentLength > 0

	if !hasMutation && !hasUnsafeBody {
		return true
	}

	if strict {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error":   "SAFE_METHOD_MUTATION_PROHIBITED",
			"message": fmt.Sprintf("HTTP %s is a safe method (RFC 9110 Section 9.2.1) and cannot execute state-altering mutations. Use POST, PUT, or PATCH.", r.Method),
			"method":  r.Method,
		})
		return false
	}

	// Lenient mode: strip mutation directives from URL query
	for _, mk := range mutationKeys {
		q.Del(mk)
	}
	r.URL.RawQuery = q.Encode()
	return true
}
