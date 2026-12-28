package runtime

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/spec"
)

func CheckPatternProperties(payload map[string]any, patternProps map[string]*spec.NormalizedSchema) (string, string, bool) {
	if payload == nil || len(patternProps) == 0 {
		return "", "", true
	}
	for propName, val := range payload {
		for pat, patSchema := range patternProps {
			matched, err := regexp.MatchString(pat, propName)
			if err == nil && matched && patSchema != nil {
				switch strings.ToLower(patSchema.Type) {
				case "string":
					if _, ok := val.(string); !ok {
						return propName, pat, false
					}
				case "integer":
					switch n := val.(type) {
					case int, int64:
					case json.Number:
						if strings.ContainsAny(n.String(), ".eE") {
							return propName, pat, false
						}
					case float64:
						if n != float64(int64(n)) {
							return propName, pat, false
						}
					default:
						return propName, pat, false
					}
				case "number":
					switch val.(type) {
					case float64, int, int64, json.Number:
					default:
						return propName, pat, false
					}
				case "boolean":
					if _, ok := val.(bool); !ok {
						return propName, pat, false
					}
				case "array":
					if _, ok := val.([]any); !ok {
						return propName, pat, false
					}
				case "object":
					if _, ok := val.(map[string]any); !ok {
						return propName, pat, false
					}
				}
				if patSchema.SelfValidator != nil {
					if rawVal, mErr := json.Marshal(val); mErr == nil {
						if patSchema.SelfValidator.ValidateJSON(rawVal) != nil {
							return propName, pat, false
						}
					}
				}
			}
		}
	}
	return "", "", true
}

func FormatPatternPropertyError(w http.ResponseWriter, prop, pat string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnprocessableEntity)
	payload := fmt.Sprintf(`{"success":false,"error":{"code":"PATTERN_PROPERTY_FAILED","message":"Property '%s' matching pattern '%s' failed schema type validation"}}`, prop, pat)
	_, _ = w.Write([]byte(payload))
}

// hasBareQueryFlag reports whether the raw query contains the key without an
// equals sign (e.g. "?active" vs "?active="), preserving strict allowEmptyValue
// semantics while still supporting flag-style booleans.
func hasBareQueryFlag(rawQuery, key string) bool {
	for _, part := range strings.Split(rawQuery, "&") {
		if part == key {
			return true
		}
	}
	return false
}
