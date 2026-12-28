package runtime

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

func lastPathParamName(path string) string {
	trimmed := strings.TrimSuffix(path, "/")
	if trimmed == "" {
		return ""
	}
	lastSeg := trimmed[strings.LastIndex(trimmed, "/")+1:]
	if strings.HasPrefix(lastSeg, "{") && strings.HasSuffix(lastSeg, "}") {
		return strings.Trim(lastSeg, "{}")
	}
	return ""
}

// applyPathPrimaryKey preserves the URI-addressed business key on replace
// mutations so a non-'id' primary key (e.g. orderNumber) is not lost when the
// request body omits it. The URI value takes precedence per RFC 9110.
func applyPathPrimaryKey(payload map[string]any, endpoint generator.EndpointHandler, pkValue string) {
	name := lastPathParamName(endpoint.Path)
	if payload == nil || name == "" || name == "id" || pkValue == "" {
		return
	}
	var val any = pkValue
	if t := endpoint.PathParamTypes[name]; strings.EqualFold(t, "integer") || strings.EqualFold(t, "int") {
		if n, err := strconv.Atoi(pkValue); err == nil {
			val = n
		}
	}
	payload[name] = val
}

func GeneratePrimaryKey(ctx context.Context, state shared.StateStore, vp shared.ValueProvider, collection string, endpoint generator.EndpointHandler, payload map[string]any) string {
	if payload == nil {
		return ""
	}
	pkField := "id"
	if endpoint.PrimaryKeyField != "" {
		pkField = endpoint.PrimaryKeyField
	}
	var rawID any
	if v, ok := payload[pkField]; ok && v != nil && fmt.Sprint(v) != "" {
		rawID = v
	} else if pkField == "id" {
		singular := strings.TrimSuffix(strings.TrimPrefix(collection, "api/v1/"), "s")
		colID := singular + "Id"
		colIDSnake := singular + "_id"
		if v, ok := payload[colID]; ok && v != nil && fmt.Sprint(v) != "" {
			pkField = colID
			rawID = v
		} else if v, ok := payload[colIDSnake]; ok && v != nil && fmt.Sprint(v) != "" {
			pkField = colIDSnake
			rawID = v
		}
	}
	if rawID != nil {
		return fmt.Sprint(rawID)
	}

	var templateMap map[string]any
	if tmpl, ok := endpoint.Responses[http.StatusCreated]; ok {
		if m, ok := tmpl.Body.(map[string]any); ok {
			templateMap = m
		}
	} else if tmpl, ok := endpoint.Responses[http.StatusOK]; ok {
		if m, ok := tmpl.Body.(map[string]any); ok {
			templateMap = m
		}
	}

	isInteger := false
	pkFromPath := false
	// Only the final path segment can identify this entity. Parent segments
	// (e.g. /departments/{deptId}/employees) must never be treated as the
	// child's primary key, otherwise the injected parent FK gets overwritten.
	lastParam := lastPathParamName(endpoint.Path)
	if lastParam != "" {
		for paramName, paramType := range endpoint.PathParamTypes {
			if paramName != lastParam {
				continue
			}
			if strings.EqualFold(paramType, "integer") || strings.EqualFold(paramType, "int") {
				isInteger = true
				pkField = paramName
				pkFromPath = true
			}
			break
		}
	}

	singular := strings.TrimSuffix(strings.TrimPrefix(collection, "api/v1/"), "s")
	if !isInteger && templateMap != nil {
		for k, v := range templateMap {
			if k == "id" || k == singular+"Id" || k == singular+"_id" {
				pkField = k
				switch v.(type) {
				case int, int64, float64:
					isInteger = true
				}
				break
			}
		}
	}

	// The schema-declared primary key type is authoritative over heuristics
	// derived from path parameters or response template value types. A numeric
	// path parameter is only kept when the schema does not contradict it.
	switch strings.ToLower(strings.TrimSpace(endpoint.PrimaryKeyType)) {
	case "integer", "int", "int32", "int64", "number":
		isInteger = true
	case "string":
		if !pkFromPath {
			isInteger = false
		}
	}

	if isInteger {
		nextID := 1
		if state != nil {
			if existing, err := state.List(ctx, collection); err == nil && len(existing) > 0 {
				maxID := 0
				for _, doc := range existing {
					for k, v := range doc {
						if k == pkField || k == "id" || k == singular+"Id" || k == singular+"_id" {
							if num, ok := toIntHelper(v); ok && num > maxID {
								maxID = num
							}
						}
					}
				}
				if maxID > 0 {
					nextID = maxID + 1
				} else {
					nextID = len(existing) + 1
				}
			}
		}
		payload[pkField] = nextID
		if pkField != "id" {
			payload["id"] = nextID
		}
		return fmt.Sprint(nextID)
	}

	idStr := ""
	if vp != nil {
		idStr = vp.GenerateUUID(ctx)
	} else {
		idStr = fmt.Sprintf("id-%d", time.Now().UnixNano())
	}
	payload[pkField] = idStr
	if pkField != "id" {
		payload["id"] = idStr
	}
	return idStr
}

func toIntHelper(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	case string:
		if parsed, err := strconv.Atoi(n); err == nil {
			return parsed, true
		}
	}
	return 0, false
}

// ApplyDefaultBodyProps injects schema-declared default values for omitted body fields (RFC 6.187).
