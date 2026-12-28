package spec

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

// ExtractCallbacksFromExtensions extracts declared OpenAPI callback names preserved during preprocessing.
func ExtractCallbacksFromExtensions(ext map[string]any) []string {
	raw, ok := ext["x-mockctl-callbacks"]
	if !ok || raw == nil {
		return nil
	}
	return parseStringSlice(raw)
}

// ExtractSchemaExamplesList extracts OpenAPI 3.1 plural schema.examples arrays preserved during preprocessing.
func ExtractSchemaExamplesList(ext map[string]any) []any {
	raw, ok := ext["x-mock-examples-array"]
	if !ok || raw == nil {
		return nil
	}
	var out []any
	switch v := raw.(type) {
	case json.RawMessage:
		_ = json.Unmarshal(v, &out)
	case []byte:
		_ = json.Unmarshal(v, &out)
	case []any:
		return v
	}
	return out
}

// normalizeNumericExclusiveAndExamples translates OpenAPI 3.1 numeric exclusiveMinimum/Maximum
// and plural schema.examples arrays into kin-openapi compatible form while preserving the array.
func normalizeNumericExclusiveAndExamples(m map[string]any) {
	if exMin, ok := m["exclusiveMinimum"]; ok {
		if f, isNum := toFloat64(exMin); isNum {
			m["minimum"] = f
			m["exclusiveMinimum"] = true
		}
	}
	if exMax, ok := m["exclusiveMaximum"]; ok {
		if f, isNum := toFloat64(exMax); isNum {
			m["maximum"] = f
			m["exclusiveMaximum"] = true
		}
	}
	if exArr, ok := m["examples"].([]any); ok && len(exArr) > 0 {
		m["x-mock-examples-array"] = exArr
		if _, hasSingle := m["example"]; !hasSingle {
			m["example"] = exArr[0]
		}
		delete(m, "examples")
	}
	if cbMap, ok := m["callbacks"].(map[string]any); ok && len(cbMap) > 0 {
		names := make([]string, 0, len(cbMap))
		for k := range cbMap {
			names = append(names, k)
		}
		m["x-mockctl-callbacks"] = names
		m["x-mockctl-callback-raw"] = cbMap
	}
}

func toFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

// LookupDynamicScope resolves a $dynamicRef against an active dynamic scope stack (outermost wins per JSON Schema 2020-12).
func LookupDynamicScope(scopeStack []map[string]string, ref string) (string, bool) {
	key := ref
	if !strings.HasPrefix(key, "#") {
		key = "#" + key
	}
	for i := 0; i < len(scopeStack); i++ {
		if target, ok := scopeStack[i][key]; ok {
			return target, true
		}
	}
	return "", false
}

func loadExternalValue(filePath string) any {
	safePath, err := shared.ResolveContainedPath(".", filePath)
	if err != nil {
		return filePath
	}
	data, err := os.ReadFile(safePath) // #nosec G304 -- reads user-supplied OpenAPI spec paths
	if err != nil {
		if tdPath, e1 := shared.ResolveContainedPath("testdata", filePath); e1 == nil {
			if d, err2 := os.ReadFile(tdPath); err2 == nil { // #nosec G304 -- reads user-supplied OpenAPI spec paths
				data = d
			}
		}
		if data == nil {
			if msPath, e2 := shared.ResolveContainedPath("testdata/manual_specs", filePath); e2 == nil {
				if d, err3 := os.ReadFile(msPath); err3 == nil { // #nosec G304 -- reads user-supplied OpenAPI spec paths
					data = d
				}
			}
		}
		if data == nil {
			return filePath
		}
	}
	var jsonVal any
	if json.Unmarshal(data, &jsonVal) == nil {
		return jsonVal
	}
	return string(data)
}

func parseUniqueTogether(ext any) [][]string {
	var res [][]string
	switch v := ext.(type) {
	case json.RawMessage:
		_ = json.Unmarshal(v, &res)
		return res
	case []byte:
		_ = json.Unmarshal(v, &res)
		return res
	case [][]string:
		return v
	case []any:
		for _, item := range v {
			if tuple, ok := item.([]any); ok {
				var strTuple []string
				for _, f := range tuple {
					strTuple = append(strTuple, fmt.Sprint(f))
				}
				if len(strTuple) > 0 {
					res = append(res, strTuple)
				}
			} else if strTuple, ok := item.([]string); ok {
				res = append(res, strTuple)
			}
		}
	}
	return res
}

func parseFallbackString(ext any) string {
	switch v := ext.(type) {
	case json.RawMessage:
		var s string
		if err := json.Unmarshal(v, &s); err == nil {
			return s
		}
		return strings.Trim(string(v), "\"")
	case []byte:
		return strings.Trim(string(v), "\"")
	case string:
		return v
	default:
		return fmt.Sprint(v)
	}
}

func parseStringSlice(ext any) []string {
	var res []string
	switch v := ext.(type) {
	case json.RawMessage:
		_ = json.Unmarshal(v, &res)
	case []byte:
		_ = json.Unmarshal(v, &res)
	case []string:
		return v
	case []any:
		for _, item := range v {
			res = append(res, fmt.Sprint(item))
		}
	}
	return res
}
