package runtime

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// JSONPatchOperation models an RFC 6902 patch directive.
type JSONPatchOperation struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	From  string `json:"from,omitempty"`
	Value any    `json:"value,omitempty"`
}

// FormatJSONPatchError writes an RFC 6902 error response with status 422 in strict mode (RFC 6.151 / 6.239).
func FormatJSONPatchError(w http.ResponseWriter, err error, strict bool) {
	status := http.StatusUnprocessableEntity
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error":   "Unprocessable Entity",
		"status":  status,
		"message": err.Error(),
		"success": false,
	})
}

// MergePatch applies RFC 7396 JSON Merge Patch semantics recursively:
// objects merge deeply, null values delete keys, everything else replaces.
func MergePatch(target, patch map[string]any) map[string]any {
	if target == nil {
		target = map[string]any{}
	}
	for k, v := range patch {
		if v == nil {
			delete(target, k)
			continue
		}
		if pm, ok := v.(map[string]any); ok {
			tm, _ := target[k].(map[string]any)
			target[k] = MergePatch(tm, pm)
			continue
		}
		target[k] = v
	}
	return target
}

func deepCopyMap(m map[string]any) map[string]any {
	data, err := json.Marshal(m)
	if err != nil {
		return m
	}
	var copyMap map[string]any
	_ = UnmarshalWithUseNumber(data, &copyMap)
	return copyMap
}

func deepCopyVal(v any) any {
	if v == nil {
		return nil
	}
	data, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var res any
	_ = UnmarshalWithUseNumber(data, &res)
	return res
}

// applyJSONPatch evaluates a sequential list of RFC 6902 patch operations with atomic rollback.
func applyJSONPatch(target map[string]any, ops []JSONPatchOperation) (map[string]any, error) {
	out := deepCopyMap(target)

	for _, op := range ops {
		cleanPath := strings.TrimPrefix(op.Path, "/")
		parts := strings.Split(cleanPath, "/")

		switch op.Op {
		case "add", "replace":
			setNestedPath(out, parts, op.Value)
		case "remove":
			deleteNestedPath(out, parts)
		case "test":
			val, exists := getNestedPath(out, parts)
			if !exists || fmt.Sprintf("%v", val) != fmt.Sprintf("%v", op.Value) {
				foundStr := "null"
				if exists {
					foundStr = fmt.Sprintf("'%v'", val)
				}
				return nil, fmt.Errorf("RFC 6902 test operation failed at path '%s': expected '%v', found %s", op.Path, op.Value, foundStr)
			}
		case "copy":
			fromClean := strings.TrimPrefix(op.From, "/")
			fromVal, exists := getNestedPath(out, strings.Split(fromClean, "/"))
			if !exists {
				return nil, fmt.Errorf("RFC 6902 copy failed: source path '%s' does not exist", op.From)
			}
			setNestedPath(out, parts, deepCopyVal(fromVal))
		case "move":
			fromClean := strings.TrimPrefix(op.From, "/")
			fromVal, exists := getNestedPath(out, strings.Split(fromClean, "/"))
			if !exists {
				return nil, fmt.Errorf("RFC 6902 move failed: source path '%s' does not exist", op.From)
			}
			deleteNestedPath(out, strings.Split(fromClean, "/"))
			setNestedPath(out, parts, deepCopyVal(fromVal))
		default:
			return nil, fmt.Errorf("unsupported json patch op: %s", op.Op)
		}
	}
	return out, nil
}

func getNestedPath(doc map[string]any, parts []string) (any, bool) {
	if len(parts) == 0 {
		return doc, true
	}
	var current any = doc
	for _, part := range parts {
		switch node := current.(type) {
		case map[string]any:
			val, ok := node[part]
			if !ok {
				return nil, false
			}
			current = val
		case []any:
			idx, err := strconv.Atoi(part)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil, false
			}
			current = node[idx]
		default:
			return nil, false
		}
	}
	return current, true
}

func setNestedPath(doc map[string]any, parts []string, val any) {
	if len(parts) == 0 {
		return
	}
	var current any = doc
	for i := 0; i < len(parts)-1; i++ {
		p := parts[i]
		m, ok := current.(map[string]any)
		if !ok {
			return
		}
		if nextMap, ok := m[p].(map[string]any); ok {
			current = nextMap
		} else if nextSlice, ok := m[p].([]any); ok {
			current = nextSlice
		} else {
			newMap := make(map[string]any)
			m[p] = newMap
			current = newMap
		}
	}
	last := parts[len(parts)-1]
	switch node := current.(type) {
	case map[string]any:
		node[last] = val
	case []any:
		// Parent update when last parent was a map holding this slice
		if len(parts) >= 2 {
			parentKey := parts[len(parts)-2]
			parentMap := doc
			for i := 0; i < len(parts)-2; i++ {
				if next, ok := parentMap[parts[i]].(map[string]any); ok {
					parentMap = next
				} else {
					return
				}
			}
			if last == "-" {
				parentMap[parentKey] = append(node, val)
			} else if idx, err := strconv.Atoi(last); err == nil && idx >= 0 && idx < len(node) {
				node[idx] = val
				parentMap[parentKey] = node
			}
		}
	}
}

func deleteNestedPath(doc map[string]any, parts []string) {
	if len(parts) == 0 {
		return
	}
	current := doc
	for i := 0; i < len(parts)-1; i++ {
		p := parts[i]
		if nextSlice, ok := current[p].([]any); ok && i == len(parts)-2 {
			if idx, err := strconv.Atoi(parts[len(parts)-1]); err == nil && idx >= 0 && idx < len(nextSlice) {
				current[p] = append(nextSlice[:idx], nextSlice[idx+1:]...)
			}
			return
		}
		next, ok := current[p].(map[string]any)
		if !ok {
			return
		}
		current = next
	}
	delete(current, parts[len(parts)-1])
}
