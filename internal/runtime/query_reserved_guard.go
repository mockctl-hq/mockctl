package runtime

import (
	"fmt"
	"net/http"
	"strings"
)

// CheckStrictAllowReservedQueryParams verifies that query parameters lacking allowReserved: true
// do not contain unencoded RFC 3986 reserved characters in --strict mode.
func CheckStrictAllowReservedQueryParams(w http.ResponseWriter, r *http.Request, allowReservedParams, formTupleParams, arrayParams map[string]bool) bool {
	if r.URL.RawQuery == "" {
		return true
	}

	defaultReserved := ":/?#[]@!$'()*+,;"
	tupleReserved := ":/?#[]@!$'()*+;"
	pairs := strings.Split(r.URL.RawQuery, "&")
	for _, pair := range pairs {
		if pair == "" {
			continue
		}
		parts := strings.SplitN(pair, "=", 2)
		key := parts[0]
		if len(parts) < 2 {
			continue
		}
		val := parts[1]

		// Skip internal mockctl query parameters
		if strings.HasPrefix(key, "_") {
			continue
		}

		// If parameter explicitly allows reserved characters, skip check
		if allowReservedParams != nil && allowReservedParams[key] {
			continue
		}

		reservedChars := defaultReserved
		if formTupleParams != nil && formTupleParams[key] {
			reservedChars = tupleReserved
		}
		// Comma is the standard delimiter for array query serialization,
		// so it must not be treated as an unencoded reserved character there.
		if arrayParams != nil && arrayParams[key] {
			reservedChars = strings.ReplaceAll(reservedChars, ",", "")
		}

		// Reject unencoded reserved characters
		if strings.ContainsAny(val, reservedChars) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			payload := fmt.Sprintf(`{"success":false,"error":{"code":"RESERVED_QUERY_CHARACTERS_NOT_ALLOWED","message":"Query parameter %q contains unencoded reserved characters, but allowReserved is false"}}`, key)
			_, _ = w.Write([]byte(payload)) // #nosec G705 -- JSON error with quoted parameter name
			return false
		}
	}
	return true
}

// CheckStrictParameterPollution enforces RFC 9110 / CWE-235 parameter pollution defense in strict mode.
// Rejects requests with 400 Bad Request if a non-array query parameter receives duplicate values.
func CheckStrictParameterPollution(w http.ResponseWriter, r *http.Request, arrayParams map[string]bool) bool {
	for param, vals := range r.URL.Query() {
		if strings.HasPrefix(param, "_") || strings.HasSuffix(param, "[]") {
			continue
		}
		if len(vals) > 1 {
			if arrayParams != nil && arrayParams[param] {
				continue
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			payload := fmt.Sprintf(`{"error":"PARAMETER_POLLUTION","message":"Parameter Pollution: Non-array parameter '%s' received multiple values","status":400}`, param)
			_, _ = w.Write([]byte(payload))
			return false
		}
	}
	return true
}
