package spec

import (
	"fmt"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// BuildOperationIDMap maps each operationId to its full route path.
func BuildOperationIDMap(doc *openapi3.Swagger, globalBasePath string) map[string]string {
	if doc == nil {
		return nil
	}
	res := make(map[string]string)
	for pth, item := range doc.Paths {
		if item == nil {
			continue
		}
		bp := globalBasePath
		if len(item.Servers) > 0 {
			bp = extractBasePath(item.Servers[0].URL)
		}
		for _, op := range item.Operations() {
			if op != nil && op.OperationID != "" {
				res[op.OperationID] = bp + pth
			}
		}
	}
	return res
}

// ExtractResponseLinks extracts ResponseLink structures from response links.
func ExtractResponseLinks(links map[string]*openapi3.LinkRef, opIDToPath map[string]string, basePath string) []ResponseLink {
	if len(links) == 0 {
		return nil
	}
	var res []ResponseLink
	for rel, lRef := range links {
		if lRef == nil || lRef.Value == nil {
			continue
		}
		l := lRef.Value
		target := ""
		if l.OperationID != "" && opIDToPath != nil && opIDToPath[l.OperationID] != "" {
			target = opIDToPath[l.OperationID]
		} else if l.OperationRef != "" {
			target = strings.TrimPrefix(l.OperationRef, "#/paths/")
			target = strings.ReplaceAll(target, "~1", "/")
			if idx := strings.LastIndex(target, "/"); idx != -1 {
				method := target[idx+1:]
				if method == "get" || method == "post" || method == "put" || method == "delete" || method == "patch" {
					target = target[:idx]
				}
			}
			if basePath != "" && !strings.HasPrefix(target, basePath) {
				target = basePath + target
			}
		}
		if target == "" && l.OperationID != "" {
			target = basePath + "/" + l.OperationID
		}

		params := make(map[string]string)
		for k, v := range l.Parameters {
			params[k] = fmt.Sprint(v)
		}

		res = append(res, ResponseLink{
			Rel:         rel,
			OperationID: l.OperationID,
			TargetURL:   target,
			Parameters:  params,
		})
	}
	return res
}
