package runtime

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/spec"
)

// HasArrayDirectives checks if payload or query contains array directives.
func HasArrayDirectives(payload map[string]any, query url.Values) bool {
	if payload != nil {
		if _, ok := payload["$push"]; ok {
			return true
		}
		if _, ok := payload["$unshift"]; ok {
			return true
		}
		if _, ok := payload["$pull"]; ok {
			return true
		}
	}
	if query != nil {
		if query.Get("_push") != "" || query.Get("_unshift") != "" || query.Get("_pull") != "" {
			return true
		}
	}
	return false
}

// ApplyArrayDirectives modifies array fields atomically according to directives.
func ApplyArrayDirectives(doc map[string]any, payload map[string]any, query url.Values) map[string]any {
	result := make(map[string]any, len(doc))
	for k, v := range doc {
		result[k] = v
	}

	// 1. Process Body Directives
	if payload != nil {
		if pushMap, ok := payload["$push"].(map[string]any); ok {
			for field, val := range pushMap {
				result[field] = executeArrayPush(result[field], val)
			}
		}
		if unshiftMap, ok := payload["$unshift"].(map[string]any); ok {
			for field, val := range unshiftMap {
				result[field] = executeArrayUnshift(result[field], val)
			}
		}
		if pullMap, ok := payload["$pull"].(map[string]any); ok {
			for field, val := range pullMap {
				result[field] = executeArrayPull(result[field], val)
			}
		}
	}

	// 2. Process Query Directives
	if query != nil {
		if pushQ := query.Get("_push"); pushQ != "" {
			parts := strings.SplitN(pushQ, ":", 2)
			if len(parts) == 2 {
				result[parts[0]] = executeArrayPush(result[parts[0]], parts[1])
			}
		}
		if unshiftQ := query.Get("_unshift"); unshiftQ != "" {
			parts := strings.SplitN(unshiftQ, ":", 2)
			if len(parts) == 2 {
				result[parts[0]] = executeArrayUnshift(result[parts[0]], parts[1])
			}
		}
		if pullQ := query.Get("_pull"); pullQ != "" {
			parts := strings.SplitN(pullQ, ":", 2)
			if len(parts) == 2 {
				result[parts[0]] = executeArrayPull(result[parts[0]], parts[1])
			}
		}
	}

	return result
}

func executeArrayPush(current any, val any) []any {
	s := ToSlice(current)
	if s == nil {
		s = []any{}
	}
	if sliceVal, ok := val.([]any); ok {
		return append(s, sliceVal...)
	}
	return append(s, val)
}

func executeArrayUnshift(current any, val any) []any {
	s := ToSlice(current)
	if s == nil {
		s = []any{}
	}
	if sliceVal, ok := val.([]any); ok {
		return append(sliceVal, s...)
	}
	return append([]any{val}, s...)
}

func executeArrayPull(current any, val any) []any {
	s := ToSlice(current)
	if s == nil {
		return []any{}
	}
	target := fmt.Sprint(val)
	var filtered []any
	for _, item := range s {
		if fmt.Sprint(item) != target {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

// ValidateDirectiveSchemaBounds enforces schema minimum/maximum and maxItems/uniqueItems after atomic mutations.
func ValidateDirectiveSchemaBounds(schema *spec.NormalizedSchema, doc map[string]any) error {
	if schema == nil || doc == nil {
		return nil
	}
	for k, prop := range schema.Properties {
		if prop == nil {
			continue
		}
		val, exists := doc[k]
		if !exists || val == nil {
			continue
		}
		if prop.Min != nil || prop.Max != nil {
			if f, ok := parseDirectiveFloat(val); ok {
				if prop.Min != nil && f < *prop.Min {
					return fmt.Errorf("numeric field '%s' value %v is below minimum %v", k, f, *prop.Min)
				}
				if prop.Max != nil && f > *prop.Max {
					return fmt.Errorf("numeric field '%s' value %v exceeds maximum %v", k, f, *prop.Max)
				}
			}
		}
		if arr, ok := val.([]any); ok {
			if prop.MaxItems != nil && uint64(len(arr)) > *prop.MaxItems {
				return fmt.Errorf("array field '%s' length %d exceeds maxItems %d", k, len(arr), *prop.MaxItems)
			}
			if prop.UniqueItems {
				seen := make(map[string]bool, len(arr))
				for _, el := range arr {
					key := fmt.Sprint(el)
					if seen[key] {
						return fmt.Errorf("array field '%s' violates uniqueItems constraint on '%s'", k, key)
					}
					seen[key] = true
				}
			}
		}
	}
	return nil
}

func parseDirectiveFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(n, 64)
		return f, err == nil
	}
	return 0, false
}
