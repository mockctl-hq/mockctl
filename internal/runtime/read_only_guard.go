package runtime

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// CheckReadOnlyProperties rejects client-supplied readOnly properties recursively in --strict mode (RFC 6.19).
func CheckReadOnlyProperties(w http.ResponseWriter, payload map[string]any, readOnlyProps map[string]bool) bool {
	if len(readOnlyProps) == 0 || payload == nil {
		return true
	}
	if badKey := findReadOnlyKeyRecursive(payload, readOnlyProps, 0); badKey != "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": false,
			"error": map[string]any{
				"code":    "READ_ONLY_PROPERTY_FORBIDDEN",
				"message": fmt.Sprintf("Property '%s' is readOnly and cannot be supplied by client", badKey),
				"field":   badKey,
			},
		})
		return false
	}
	return true
}

func findReadOnlyKeyRecursive(node any, readOnlyProps map[string]bool, depth int) string {
	if node == nil || depth > 16 {
		return ""
	}
	switch v := node.(type) {
	case map[string]any:
		for k, val := range v {
			if readOnlyProps[k] {
				return k
			}
			if bad := findReadOnlyKeyRecursive(val, readOnlyProps, depth+1); bad != "" {
				return bad
			}
		}
	case []any:
		for _, item := range v {
			if bad := findReadOnlyKeyRecursive(item, readOnlyProps, depth+1); bad != "" {
				return bad
			}
		}
	}
	return ""
}
