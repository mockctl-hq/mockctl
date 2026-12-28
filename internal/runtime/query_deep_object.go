package runtime

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const (
	maxDeepObjectDepth    = 5
	maxDeepObjectLeafKeys = 100
)

// ParseDeepObjects parses query parameters formatted via RFC 6570 deepObject style
// with max depth 5 and max 100 leaf keys to defend against hash-collision / memory DoS.
func ParseDeepObjects(query url.Values) map[string]any {
	result := make(map[string]any)
	leafCount := 0

	for key, values := range query {
		if len(values) == 0 || !strings.Contains(key, "[") {
			continue
		}
		if leafCount >= maxDeepObjectLeafKeys {
			break
		}
		segments := parseBracketPath(key)
		if len(segments) < 2 || len(segments) > maxDeepObjectDepth {
			continue
		}
		isArrayAppend := strings.HasSuffix(key, "[]")
		insertDeepSegments(result, segments, values, isArrayAppend)
		leafCount++
	}
	return result
}

func parseBracketPath(key string) []string {
	firstOpen := strings.IndexByte(key, '[')
	if firstOpen <= 0 {
		return nil
	}
	root := key[:firstOpen]
	if !isSafeParamToken(root) {
		return nil
	}
	parts := []string{root}
	rest := key[firstOpen:]
	for len(rest) > 0 {
		if rest[0] != '[' {
			return nil
		}
		end := strings.IndexByte(rest, ']')
		if end == -1 {
			return nil
		}
		seg := rest[1:end]
		if seg != "" && !isSafeParamToken(seg) {
			return nil
		}
		parts = append(parts, seg)
		rest = rest[end+1:]
	}
	return parts
}

func isSafeParamToken(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func insertDeepSegments(curr map[string]any, segments []string, values []string, isArrayAppend bool) {
	for i := 0; i < len(segments)-1; i++ {
		seg := segments[i]
		nextSeg := segments[i+1]
		if i == len(segments)-2 && (isArrayAppend && nextSeg == "") {
			var arr []string
			if existing, ok := curr[seg].([]string); ok {
				arr = existing
			}
			curr[seg] = append(arr, values...)
			return
		}
		if i == len(segments)-2 {
			if _, isIdx := strconv.Atoi(nextSeg); isIdx == nil {
				var arr []string
				if existing, ok := curr[seg].([]string); ok {
					arr = existing
				}
				curr[seg] = append(arr, values...)
				return
			}
		}
		sub, ok := curr[seg].(map[string]any)
		if !ok {
			sub = make(map[string]any)
			curr[seg] = sub
		}
		curr = sub
	}
	lastKey := segments[len(segments)-1]
	if lastKey != "" {
		curr[lastKey] = values[0]
	}
}

// FlattenDeepObjectsToQuery integrates deepObject parsed filters into flat dotted keys.
func FlattenDeepObjectsToQuery(query url.Values) url.Values {
	for k, vals := range query {
		if strings.HasSuffix(k, "[]") && !strings.Contains(strings.TrimSuffix(k, "[]"), "[") {
			cleanKey := strings.TrimSuffix(k, "[]")
			query[cleanKey] = append(query[cleanKey], vals...)
			query.Del(k)
		}
	}

	parsed := ParseDeepObjects(query)
	for k := range query {
		if strings.Contains(k, "[") {
			query.Del(k)
		}
	}
	for root, val := range parsed {
		if m, ok := val.(map[string]any); ok {
			flattenMapToQuery(query, root, m, 0)
		}
	}
	return query
}

func flattenMapToQuery(query url.Values, prefix string, m map[string]any, depth int) {
	if depth >= maxDeepObjectDepth {
		return
	}
	for k, v := range m {
		fullKey := prefix + "." + k
		switch child := v.(type) {
		case map[string]any:
			flattenMapToQuery(query, fullKey, child, depth+1)
		case []string:
			for _, item := range child {
				query.Add(fullKey, item)
			}
		default:
			query.Set(fullKey, strings.TrimSpace(fmt.Sprint(child)))
		}
	}
}
