package runtime

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func applyHeaderOverridePair(w http.ResponseWriter, raw string) {
	parts := strings.SplitN(raw, ":", 2)
	if len(parts) != 2 {
		return
	}
	k := SanitizeHeaderVal(strings.TrimSpace(parts[0]))
	v := SanitizeHeaderVal(strings.TrimSpace(parts[1]))
	if k == "" {
		return
	}
	if strings.EqualFold(k, "Vary") {
		MergeVaryHeader(w, v)
	} else {
		w.Header().Set(k, v)
	}
}

func extractCollectionAndID(flatPath string) (string, string) {
	return extractCollectionAndIDWithPattern(flatPath, "")
}

func extractCollectionAndIDWithPattern(flatPath, pattern string) (string, string) {
	if flatPath == "" {
		return "", ""
	}
	if semiIdx := strings.Index(flatPath, ";"); semiIdx != -1 {
		coll := flatPath[:semiIdx]
		for _, pair := range strings.Split(flatPath[semiIdx+1:], ";") {
			kv := strings.SplitN(pair, "=", 2)
			if len(kv) == 2 && kv[0] == "id" {
				return coll, kv[1]
			}
		}
		return coll, ""
	}
	if dotIdx := strings.LastIndex(flatPath, "."); dotIdx != -1 && !strings.Contains(flatPath[dotIdx:], "/") {
		labelPart := flatPath[dotIdx+1:]
		if _, err := strconv.Atoi(labelPart); err == nil {
			return flatPath[:dotIdx], labelPart
		}
	}
	parts := strings.Split(flatPath, "/")
	if len(parts) == 0 {
		return "", ""
	}
	if pattern != "" {
		epParts := strings.Split(strings.Trim(pattern, "/"), "/")
		if len(epParts) > 0 {
			lastEp := epParts[len(epParts)-1]
			if strings.HasPrefix(lastEp, "{") && strings.HasSuffix(lastEp, "}") {
				rawID := parts[len(parts)-1]
				if unescaped, err := url.PathUnescape(rawID); err == nil {
					rawID = unescaped
				}
				return strings.Join(parts[:len(parts)-1], "/"), rawID
			}
			return flatPath, ""
		}
	}
	if len(parts)%2 == 0 {
		rawID := parts[len(parts)-1]
		if unescaped, err := url.PathUnescape(rawID); err == nil {
			rawID = unescaped
		}
		return strings.Join(parts[:len(parts)-1], "/"), rawID
	}
	return flatPath, ""
}

// SubResourceParent captures an extracted parent foreign key scope for nested OpenAPI sub-resources (e.g. /users/{userId}/posts).
type SubResourceParent struct {
	FieldName string
	AltField  string
	Value     string
}

// ExtractSubResourceParent inspects an OpenAPI path template (like /users/{userId}/posts/{id}) and concrete URL path.
// It only triggers when a {param} segment appears BEFORE a subsequent static child resource collection,
// ensuring normal single-resource paths (like /api/v1/products/{productId}) are unaffected.
func ExtractSubResourceParent(endpointPath, reqPath string) (SubResourceParent, bool) {
	epParts := strings.Split(strings.Trim(endpointPath, "/"), "/")
	reqParts := strings.Split(strings.Trim(reqPath, "/"), "/")
	if len(epParts) < 3 || len(epParts) != len(reqParts) {
		return SubResourceParent{}, false
	}

	for i := len(epParts) - 2; i >= 1; i-- {
		seg := epParts[i]
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			paramName := strings.TrimSuffix(strings.TrimPrefix(seg, "{"), "}")
			parentColl := epParts[i-1]
			singular := strings.TrimSuffix(parentColl, "s")
			altFK := singular + "Id"
			if paramName == "id" {
				paramName = altFK
			}
			return SubResourceParent{
				FieldName: paramName,
				AltField:  altFK,
				Value:     reqParts[i],
			}, true
		}
	}
	return SubResourceParent{}, false
}

// VerifySubResourceParentMatch checks whether a retrieved child document belongs to the parent ID in the URL path.
func VerifySubResourceParentMatch(doc map[string]any, parent SubResourceParent) bool {
	if doc == nil || parent.Value == "" {
		return true
	}
	for _, k := range []string{parent.FieldName, parent.AltField} {
		if k == "" {
			continue
		}
		if v, exists := doc[k]; exists && v != nil {
			return fmt.Sprint(v) == parent.Value
		}
	}
	return true
}

// InjectSubResourceParentFK injects the parent foreign key field into a child payload if omitted.
func InjectSubResourceParentFK(payload map[string]any, parent SubResourceParent) {
	if payload == nil || parent.Value == "" || parent.FieldName == "" {
		return
	}
	if _, exists := payload[parent.FieldName]; !exists {
		if _, altExists := payload[parent.AltField]; !altExists {
			payload[parent.FieldName] = parent.Value
		}
	}
}
