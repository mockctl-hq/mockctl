package runtime

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// ToSlice converts various slice types to []any.
func ToSlice(arr any) []any {
	if arr == nil {
		return nil
	}
	switch v := arr.(type) {
	case []any:
		return v
	case []string:
		res := make([]any, len(v))
		for i, x := range v {
			res[i] = x
		}
		return res
	case []int:
		res := make([]any, len(v))
		for i, x := range v {
			res[i] = x
		}
		return res
	case []float64:
		res := make([]any, len(v))
		for i, x := range v {
			res[i] = x
		}
		return res
	case []int64:
		res := make([]any, len(v))
		for i, x := range v {
			res[i] = x
		}
		return res
	case []bool:
		res := make([]any, len(v))
		for i, x := range v {
			res[i] = x
		}
		return res
	case []map[string]any:
		res := make([]any, len(v))
		for i, x := range v {
			res[i] = x
		}
		return res
	default:
		rv := reflect.ValueOf(arr)
		if rv.Kind() == reflect.Slice {
			res := make([]any, rv.Len())
			for i := 0; i < rv.Len(); i++ {
				res[i] = rv.Index(i).Interface()
			}
			return res
		}
		return nil
	}
}

// ArrayJoin joins array elements with the specified separator.
func ArrayJoin(sep string, arr any) string {
	s := ToSlice(arr)
	if len(s) == 0 {
		return ""
	}
	parts := make([]string, len(s))
	for i, item := range s {
		parts[i] = fmt.Sprintf("%v", item)
	}
	return strings.Join(parts, sep)
}

// ArrayContains checks if an array contains the specified item.
func ArrayContains(item any, arr any) bool {
	s := ToSlice(arr)
	if len(s) == 0 {
		return false
	}
	target := fmt.Sprintf("%v", item)
	for _, el := range s {
		if fmt.Sprintf("%v", el) == target {
			return true
		}
	}
	return false
}

// ArrayReverse returns a new array with elements in reverse order.
func ArrayReverse(arr any) []any {
	s := ToSlice(arr)
	if len(s) == 0 {
		return []any{}
	}
	res := make([]any, len(s))
	for i := 0; i < len(s); i++ {
		res[i] = s[len(s)-1-i]
	}
	return res
}

// ArraySlice slices an array with safe boundary clamping.
func ArraySlice(start, end int, arr any) []any {
	s := ToSlice(arr)
	if len(s) == 0 {
		return []any{}
	}
	if start < 0 {
		start = 0
	}
	if start > len(s) {
		start = len(s)
	}
	if end < start {
		end = start
	}
	if end > len(s) {
		end = len(s)
	}
	return append([]any{}, s[start:end]...)
}

// ArrayLength returns the element count of an array.
func ArrayLength(arr any) int {
	s := ToSlice(arr)
	return len(s)
}

const maxObjectMergeDepth = 10

// ObjectMerge deeply merges multiple JSON objects into one map up to max depth 10 with cycle guard.
func ObjectMerge(objects ...any) map[string]any {
	result := make(map[string]any)
	visited := make(map[uintptr]bool)
	for _, obj := range objects {
		if m, ok := obj.(map[string]any); ok {
			deepMergeMap(result, m, 0, visited)
		}
	}
	return result
}

func deepMergeMap(dst, src map[string]any, depth int, visited map[uintptr]bool) {
	if depth >= maxObjectMergeDepth {
		for k, v := range src {
			dst[k] = v
		}
		return
	}
	ptr := reflect.ValueOf(src).Pointer()
	if ptr != 0 && visited[ptr] {
		return
	}
	if ptr != 0 {
		visited[ptr] = true
		defer delete(visited, ptr)
	}
	for k, v := range src {
		if srcMap, ok := v.(map[string]any); ok {
			if dstMap, exists := dst[k].(map[string]any); exists {
				deepMergeMap(dstMap, srcMap, depth+1, visited)
				continue
			}
		}
		dst[k] = v
	}
}

// ObjectKeys returns sorted top-level keys of an object.
func ObjectKeys(obj any) []string {
	m, ok := obj.(map[string]any)
	if !ok || len(m) == 0 {
		return []string{}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ObjectHasKey checks whether an object contains the given property key.
func ObjectHasKey(key string, obj any) bool {
	m, ok := obj.(map[string]any)
	if !ok {
		return false
	}
	_, exists := m[key]
	return exists
}

// BoolAnd evaluates logical AND across expressions with short-circuiting.
func BoolAnd(args ...any) bool {
	for _, arg := range args {
		if !IsTruthy(arg) {
			return false
		}
	}
	return true
}

// BoolOr evaluates logical OR across expressions with short-circuiting.
func BoolOr(args ...any) bool {
	for _, arg := range args {
		if IsTruthy(arg) {
			return true
		}
	}
	return false
}

// BoolNot inverts truthiness of the argument.
func BoolNot(arg any) bool {
	return !IsTruthy(arg)
}

// IsTruthy determines whether an arbitrary value evaluates to true.
func IsTruthy(v any) bool {
	if v == nil {
		return false
	}
	switch val := v.(type) {
	case bool:
		return val
	case string:
		return val != "" && val != "false" && val != "0"
	case int:
		return val != 0
	case int64:
		return val != 0
	case float64:
		return val != 0
	case []any:
		return len(val) > 0
	case map[string]any:
		return len(val) > 0
	default:
		return true
	}
}
