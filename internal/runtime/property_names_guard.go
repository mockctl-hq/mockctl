package runtime

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"

	"github.com/mockctl-hq/mockctl/internal/spec"
)

// CheckPropertyNames validates dictionary property names against pattern, minLength, maxLength.
func CheckPropertyNames(w http.ResponseWriter, obj map[string]any, pn *spec.PropertyNamesConstraint) bool {
	if pn == nil || len(obj) == 0 {
		return true
	}

	var rx *regexp.Regexp
	if pn.Pattern != "" {
		compiled, err := regexp.Compile(pn.Pattern)
		if err == nil {
			rx = compiled
		}
	}

	for key := range obj {
		if rx != nil && !rx.MatchString(key) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":    "PROPERTY_NAMES_VALIDATION_FAILED",
				"property": key,
				"message":  fmt.Sprintf("Property name %q does not match pattern %q", key, pn.Pattern),
			})
			return false
		}
		if pn.MinLength > 0 && len(key) < pn.MinLength {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":    "PROPERTY_NAMES_VALIDATION_FAILED",
				"property": key,
				"message":  fmt.Sprintf("Property name %q is shorter than minLength %d", key, pn.MinLength),
			})
			return false
		}
		if pn.MaxLength > 0 && len(key) > pn.MaxLength {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":    "PROPERTY_NAMES_VALIDATION_FAILED",
				"property": key,
				"message":  fmt.Sprintf("Property name %q exceeds maxLength %d", key, pn.MaxLength),
			})
			return false
		}
	}
	return true
}
