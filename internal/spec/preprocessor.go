package spec

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ghodss/yaml"
)

// PreprocessOpenAPI converts OpenAPI 3.1 multi-type arrays, $anchor, and $defs
// into standard OpenAPI 3.0 compatible definitions for kin-openapi parser.
func PreprocessOpenAPI(data []byte) []byte {
	var rootMap map[string]any
	if err := yaml.Unmarshal(data, &rootMap); err != nil {
		return data
	}
	// Empty/null documents unmarshal to a nil map without error; the
	// normalizers below would panic assigning into it (found by fuzzing).
	if rootMap == nil {
		return data
	}

	normalizeTypeArrays(rootMap)
	normalizeConstToEnum(rootMap)
	resolveDynamicRefsAndAnchors(rootMap)

	processed, err := json.Marshal(rootMap)
	if err != nil {
		return data
	}
	return processed
}

func resolveDynamicRefsAndAnchors(rootMap map[string]any) {
	anchors := make(map[string]string)

	components, ok := rootMap["components"].(map[string]any)
	if !ok {
		components = make(map[string]any)
		rootMap["components"] = components
	}

	schemas, ok := components["schemas"].(map[string]any)
	if !ok {
		schemas = make(map[string]any)
		components["schemas"] = schemas
	}

	// 1. Process root $defs
	if defs, ok := rootMap["$defs"].(map[string]any); ok {
		for name, defNode := range defs {
			if _, exists := schemas[name]; !exists {
				schemas[name] = defNode
			}
			anchors["#/$defs/"+name] = "#/components/schemas/" + name
			if m, ok := defNode.(map[string]any); ok {
				if a, ok := m["$anchor"].(string); ok {
					anchors["#"+a] = "#/components/schemas/" + name
				}
				if da, ok := m["$dynamicAnchor"].(string); ok {
					anchors["#"+da] = "#/components/schemas/" + name
				}
			}
		}
		delete(rootMap, "$defs")
	}

	// 2. Discover all other $anchor and $dynamicAnchor definitions
	discoverAnchors(rootMap, "#", anchors)

	// 3. Rewrite all $ref and $dynamicRef references matching anchors or $defs
	rewriteRefsWithRoot(rootMap, rootMap, anchors, nil, 0)
	stripAnchorExtensions(rootMap, 0)
}

const maxAnchorDepth = 10

func discoverAnchors(node any, currentPath string, anchors map[string]string) {
	discoverAnchorsBounded(node, currentPath, anchors, 0)
}

func discoverAnchorsBounded(node any, currentPath string, anchors map[string]string, depth int) {
	if depth > 64 {
		return
	}
	switch n := node.(type) {
	case map[string]any:
		if a, ok := n["$anchor"].(string); ok && a != "" {
			if _, exists := anchors["#"+a]; !exists {
				anchors["#"+a] = currentPath
			}
		}
		if da, ok := n["$dynamicAnchor"].(string); ok && da != "" {
			if _, exists := anchors["#"+da]; !exists {
				anchors["#"+da] = currentPath
			}
		}
		for k, v := range n {
			discoverAnchorsBounded(v, currentPath+"/"+k, anchors, depth+1)
		}
	case []any:
		for i, item := range n {
			discoverAnchorsBounded(item, fmt.Sprintf("%s/%d", currentPath, i), anchors, depth+1)
		}
	}
}

func rewriteRefsWithRoot(rootMap map[string]any, node any, anchors map[string]string, scopeStack []map[string]string, hopCount int) {
	if hopCount > maxAnchorDepth*6 {
		return
	}
	switch n := node.(type) {
	case map[string]any:
		if da, ok := n["$dynamicAnchor"].(string); ok && da != "" {
			if target, exists := anchors["#"+da]; exists {
				scopeStack = append(scopeStack, map[string]string{"#" + da: target})
			}
		}
		if dynRef, ok := n["$dynamicRef"].(string); ok {
			delete(n, "$dynamicRef")
			if target, found := LookupDynamicScope(scopeStack, dynRef); found {
				n["$ref"] = target
			} else if target, found := anchors[dynRef]; found {
				n["$ref"] = target
			} else if strings.HasPrefix(dynRef, "#/$defs/") {
				n["$ref"] = "#/components/schemas/" + strings.TrimPrefix(dynRef, "#/$defs/")
			} else {
				n["$ref"] = dynRef
			}
		}

		if refVal, ok := n["$ref"].(string); ok {
			if target, found := anchors[refVal]; found {
				n["$ref"] = target
			} else if strings.HasPrefix(refVal, "#/$defs/") {
				n["$ref"] = "#/components/schemas/" + strings.TrimPrefix(refVal, "#/$defs/")
			}
			// Follow local fragment once to propagate enclosing dynamic scope if target itself contains nested dynamic refs
			if rootMap != nil && strings.HasPrefix(n["$ref"].(string), "#/") && hopCount < maxAnchorDepth {
				if resolved := resolveJSONPointerInMap(rootMap, strings.TrimPrefix(n["$ref"].(string), "#/")); resolved != nil {
					if m, isMap := resolved.(map[string]any); isMap {
						if da2, ok := m["$dynamicAnchor"].(string); ok && da2 != "" {
							scopeStack = append(scopeStack, map[string]string{"#" + da2: n["$ref"].(string)})
						}
					}
				}
			}
		}
		for _, v := range n {
			rewriteRefsWithRoot(rootMap, v, anchors, scopeStack, hopCount+1)
		}
	case []any:
		for _, item := range n {
			rewriteRefsWithRoot(rootMap, item, anchors, scopeStack, hopCount+1)
		}
	}
}

func stripAnchorExtensions(node any, depth int) {
	if depth > 64 {
		return
	}
	switch n := node.(type) {
	case map[string]any:
		delete(n, "$dynamicAnchor")
		delete(n, "$anchor")
		for _, v := range n {
			stripAnchorExtensions(v, depth+1)
		}
	case []any:
		for _, item := range n {
			stripAnchorExtensions(item, depth+1)
		}
	}
}

func normalizeTypeArrays(node any) {
	switch n := node.(type) {
	case map[string]any:
		processMapTypes(n)
		normalizeNumericExclusiveAndExamples(n)
		for _, v := range n {
			normalizeTypeArrays(v)
		}
	case []any:
		for _, item := range n {
			normalizeTypeArrays(item)
		}
	}
}

func processMapTypes(m map[string]any) {
	if m["prefixItems"] != nil && m["items"] == nil {
		m["items"] = map[string]any{}
	}
	typeVal, ok := m["type"]
	if !ok {
		return
	}
	sl, ok := typeVal.([]any)
	if !ok {
		return
	}

	var nonNull []any
	hasNull := false
	for _, item := range sl {
		if s, ok := item.(string); ok && s == "null" {
			hasNull = true
		} else {
			nonNull = append(nonNull, item)
		}
	}

	if hasNull {
		m["nullable"] = true
	}

	if len(nonNull) == 1 {
		m["type"] = nonNull[0]
	} else if len(nonNull) > 1 {
		delete(m, "type")
		var anyOf []any
		for _, t := range nonNull {
			entry := map[string]any{"type": t}
			if hasNull {
				entry["nullable"] = true
			}
			anyOf = append(anyOf, entry)
		}
		m["anyOf"] = anyOf
	}
}

// normalizeConstToEnum mirrors JSON Schema `const` into a single-value `enum` so
// that older kin-openapi versions (which ignore `const`, including inside `not`)
// still enforce the constraint.
func normalizeConstToEnum(node any) {
	switch v := node.(type) {
	case map[string]any:
		if c, ok := v["const"]; ok {
			if _, hasEnum := v["enum"]; !hasEnum {
				v["enum"] = []any{c}
			}
		}
		for _, child := range v {
			normalizeConstToEnum(child)
		}
	case []any:
		for _, child := range v {
			normalizeConstToEnum(child)
		}
	}
}
