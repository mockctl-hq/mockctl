package runtime

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// HasNumericDirectives checks if payload or query contains numeric increment/decrement directives.
func HasNumericDirectives(payload map[string]any, query url.Values) bool {
	if payload != nil {
		if _, ok := payload["$inc"]; ok {
			return true
		}
		if _, ok := payload["$dec"]; ok {
			return true
		}
		for _, v := range payload {
			if sub, ok := v.(map[string]any); ok {
				if _, ok := sub["$inc"]; ok {
					return true
				}
				if _, ok := sub["$dec"]; ok {
					return true
				}
			}
		}
	}
	if query != nil {
		if query.Get("_inc") != "" || query.Get("_dec") != "" || query.Get("inc") != "" || query.Get("dec") != "" {
			return true
		}
	}
	return false
}

func hasUnsafeMutationDirective(query url.Values) bool {
	for _, key := range []string{"_inc", "_dec", "_push", "_pull", "_unshift"} {
		if query.Get(key) != "" {
			return true
		}
	}
	return false
}

// HasMutationDirectives checks for either array or numeric mutation directives.
func HasMutationDirectives(payload map[string]any, query url.Values) bool {
	return HasArrayDirectives(payload, query) || HasNumericDirectives(payload, query)
}

// ApplyMutationDirectives executes numeric and array directives in sequence.
func ApplyMutationDirectives(doc map[string]any, payload map[string]any, query url.Values) (map[string]any, error) {
	result := make(map[string]any, len(doc))
	for k, v := range doc {
		result[k] = v
	}

	if HasNumericDirectives(payload, query) {
		var err error
		result, err = ApplyNumericDirectives(result, payload, query)
		if err != nil {
			return nil, err
		}
	}

	if HasArrayDirectives(payload, query) {
		result = ApplyArrayDirectives(result, payload, query)
	}

	result["updatedAt"] = time.Now().UTC().Format(time.RFC3339)
	return result, nil
}

// ApplyNumericDirectives executes atomic increment and decrement operations.
func ApplyNumericDirectives(doc map[string]any, payload map[string]any, query url.Values) (map[string]any, error) {
	result := make(map[string]any, len(doc))
	for k, v := range doc {
		result[k] = v
	}

	// 1. Process top-level $inc and $dec
	if payload != nil {
		if incMap, ok := payload["$inc"].(map[string]any); ok {
			for field, delta := range incMap {
				newVal, err := adjustNumber(result[field], delta, 1, field)
				if err != nil {
					return nil, err
				}
				result[field] = newVal
			}
		}
		if decMap, ok := payload["$dec"].(map[string]any); ok {
			for field, delta := range decMap {
				newVal, err := adjustNumber(result[field], delta, -1, field)
				if err != nil {
					return nil, err
				}
				result[field] = newVal
			}
		}

		// 2. Process field-level directives: field: {"$inc": 1} / {"$dec": 1}
		for field, v := range payload {
			if sub, ok := v.(map[string]any); ok {
				if d, exists := sub["$inc"]; exists {
					newVal, err := adjustNumber(result[field], d, 1, field)
					if err != nil {
						return nil, err
					}
					result[field] = newVal
				}
				if d, exists := sub["$dec"]; exists {
					newVal, err := adjustNumber(result[field], d, -1, field)
					if err != nil {
						return nil, err
					}
					result[field] = newVal
				}
			}
		}
	}

	// 3. Process Query Directives: ?_inc=views:1&_dec=inventory:2
	if query != nil {
		for _, qKey := range []string{"_inc", "inc"} {
			for _, item := range getQueryList(query, qKey) {
				parts := strings.SplitN(item, ":", 2)
				if len(parts) == 2 {
					newVal, err := adjustNumber(result[parts[0]], parts[1], 1, parts[0])
					if err != nil {
						return nil, err
					}
					result[parts[0]] = newVal
				}
			}
		}
		for _, qKey := range []string{"_dec", "dec"} {
			for _, item := range getQueryList(query, qKey) {
				parts := strings.SplitN(item, ":", 2)
				if len(parts) == 2 {
					newVal, err := adjustNumber(result[parts[0]], parts[1], -1, parts[0])
					if err != nil {
						return nil, err
					}
					result[parts[0]] = newVal
				}
			}
		}
	}

	return result, nil
}

func getQueryList(q url.Values, key string) []string {
	var list []string
	for _, val := range q[key] {
		for _, part := range strings.Split(val, ",") {
			trimmed := strings.TrimSpace(part)
			if trimmed != "" {
				list = append(list, trimmed)
			}
		}
	}
	return list
}

func adjustNumber(current any, delta any, sign float64, fieldName string) (any, error) {
	curNum := parseNumericVal(current)
	deltaNum := parseNumericVal(delta)
	result := curNum + (deltaNum * sign)

	if result < 0 && (strings.Contains(strings.ToLower(fieldName), "seat") ||
		strings.Contains(strings.ToLower(fieldName), "inventory") ||
		strings.Contains(strings.ToLower(fieldName), "stock") ||
		strings.Contains(strings.ToLower(fieldName), "count") ||
		strings.Contains(strings.ToLower(fieldName), "view")) {
		return nil, fmt.Errorf("Numeric field '%s' cannot be less than minimum 0", fieldName)
	}

	if result == float64(int64(result)) {
		return int64(result), nil
	}
	return result, nil
}

func parseNumericVal(v any) float64 {
	if v == nil {
		return 0
	}
	switch val := v.(type) {
	case json.Number:
		if f, err := val.Float64(); err == nil {
			return f
		}
	case float64:
		return val
	case float32:
		return float64(val)
	case int:
		return float64(val)
	case int64:
		return float64(val)
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err == nil {
			return f
		}
	}
	return 0
}
