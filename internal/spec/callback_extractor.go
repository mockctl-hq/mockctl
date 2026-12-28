package spec

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// ExtractCallbackSpecs parses full callback expressions, HTTP methods, examples, and requestBody schemas from preprocessed operations.
func ExtractCallbackSpecs(ext map[string]any, doc *openapi3.Swagger) []CallbackSpec {
	raw, ok := ext["x-mockctl-callback-raw"]
	if !ok || raw == nil {
		return nil
	}
	var cbMap map[string]any
	switch v := raw.(type) {
	case map[string]any:
		cbMap = v
	case json.RawMessage:
		_ = json.Unmarshal(v, &cbMap)
	case []byte:
		_ = json.Unmarshal(v, &cbMap)
	}
	if len(cbMap) == 0 {
		return nil
	}
	names := make([]string, 0, len(cbMap))
	for n := range cbMap {
		names = append(names, n)
	}
	sort.Strings(names)

	var out []CallbackSpec
	for _, name := range names {
		exprMap, ok := cbMap[name].(map[string]any)
		if !ok {
			continue
		}
		exprs := make([]string, 0, len(exprMap))
		for e := range exprMap {
			exprs = append(exprs, e)
		}
		sort.Strings(exprs)
		for _, expr := range exprs {
			pathItem, ok := exprMap[expr].(map[string]any)
			if !ok {
				continue
			}
			for _, mName := range []string{"post", "put", "patch", "get", "delete"} {
				opMap, ok := pathItem[mName].(map[string]any)
				if !ok {
					continue
				}
				cs := CallbackSpec{
					Name:       name,
					Expression: expr,
					Method:     strings.ToUpper(mName),
				}
				cs.PayloadSchema, cs.Example = extractCallbackBodySpec(opMap, doc)
				out = append(out, cs)
			}
		}
	}
	return out
}

func extractCallbackBodySpec(opMap map[string]any, doc *openapi3.Swagger) (*NormalizedSchema, any) {
	rb, ok := opMap["requestBody"].(map[string]any)
	if !ok {
		return nil, nil
	}
	content, ok := rb["content"].(map[string]any)
	if !ok || len(content) == 0 {
		return nil, nil
	}
	var mt map[string]any
	if jm, ok := content["application/json"].(map[string]any); ok {
		mt = jm
	} else {
		keys := make([]string, 0, len(content))
		for k := range content {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		mt, _ = content[keys[0]].(map[string]any)
	}
	if mt == nil {
		return nil, nil
	}
	ex := mt["example"]
	rawSchema, ok := mt["schema"].(map[string]any)
	if !ok {
		return nil, ex
	}
	if refStr, ok := rawSchema["$ref"].(string); ok && doc != nil && doc.Components.Schemas != nil {
		refName := strings.TrimPrefix(refStr, "#/components/schemas/")
		if refSchema := doc.Components.Schemas[refName]; refSchema != nil {
			if norm, err := normalizeSchema(refSchema, make(map[string]bool), 0); err == nil {
				if ex == nil {
					ex = norm.Example
				}
				return norm, ex
			}
		}
	}
	b, err := json.Marshal(rawSchema)
	if err != nil {
		return nil, ex
	}
	var s openapi3.Schema
	if json.Unmarshal(b, &s) == nil {
		if norm, nErr := normalizeSchema(&openapi3.SchemaRef{Value: &s}, make(map[string]bool), 0); nErr == nil {
			if ex == nil {
				ex = norm.Example
			}
			return norm, ex
		}
	}
	return nil, ex
}
