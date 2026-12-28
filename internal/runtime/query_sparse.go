package runtime

import (
	"strings"
)

// ProjectSparseFields extracts only designated fields from a document, supporting dotted nested paths.
func ProjectSparseFields(doc map[string]any, fields []string) map[string]any {
	if doc == nil || len(fields) == 0 {
		return doc
	}

	result := make(map[string]any)
	// Always preserve primary key if present
	if id, ok := doc["id"]; ok {
		result["id"] = id
	}

	for _, rawField := range fields {
		field := strings.TrimSpace(rawField)
		if field == "" {
			continue
		}

		if strings.Contains(field, ".") {
			// Nested path e.g. profile.role
			parts := strings.Split(field, ".")
			copyNestedField(result, doc, parts)
		} else {
			if val, ok := doc[field]; ok {
				result[field] = val
			}
		}
	}

	return result
}

func copyNestedField(dst, src map[string]any, parts []string) {
	if len(parts) == 0 {
		return
	}
	topKey := parts[0]
	val, ok := src[topKey]
	if !ok || val == nil {
		return
	}

	if len(parts) == 1 {
		dst[topKey] = val
		return
	}

	// Sub-map or array-of-maps traversal
	switch typedSrc := val.(type) {
	case map[string]any:
		subDst, exists := dst[topKey].(map[string]any)
		if !exists {
			subDst = make(map[string]any)
			dst[topKey] = subDst
		}
		copyNestedField(subDst, typedSrc, parts[1:])
	case []any:
		subDstSlice := make([]any, len(typedSrc))
		if existingSlice, ok := dst[topKey].([]any); ok && len(existingSlice) == len(typedSrc) {
			copy(subDstSlice, existingSlice)
		}
		for i, item := range typedSrc {
			if itemMap, ok := item.(map[string]any); ok {
				elemDst, _ := subDstSlice[i].(map[string]any)
				if elemDst == nil {
					elemDst = make(map[string]any)
				}
				copyNestedField(elemDst, itemMap, parts[1:])
				subDstSlice[i] = elemDst
			}
		}
		dst[topKey] = subDstSlice
	}
}

// ApplySparseFieldsets applies positive projection or negative omission across records.
func ApplySparseFieldsets(items []map[string]any, fieldFilter string) []map[string]any {
	if len(items) == 0 || fieldFilter == "" {
		return items
	}

	fields := strings.Split(fieldFilter, ",")
	isNegative := false
	for _, f := range fields {
		if strings.HasPrefix(strings.TrimSpace(f), "-") {
			isNegative = true
			break
		}
	}

	projected := make([]map[string]any, len(items))

	if isNegative {
		protectedMeta := map[string]bool{
			"id": true, "_score": true, "_highlightResult": true, "_snippet": true,
		}
		omits := make([]string, 0, len(fields))
		for _, f := range fields {
			clean := strings.TrimPrefix(strings.TrimSpace(f), "-")
			if clean == "" || protectedMeta[clean] || strings.ContainsAny(clean, "$[];\r\n") {
				continue
			}
			omits = append(omits, clean)
		}
		for i, doc := range items {
			newDoc := make(map[string]any, len(doc))
			for k, v := range doc {
				newDoc[k] = v
			}
			for _, o := range omits {
				delete(newDoc, o)
			}
			projected[i] = newDoc
		}
	} else {
		for i, doc := range items {
			projected[i] = ProjectSparseFields(doc, fields)
		}
	}

	return projected
}
