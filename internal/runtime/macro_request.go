package runtime

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

// ExtractRequestData extracts headers, query params, path, and body into a map.
func ExtractRequestData(r *http.Request) map[string]any {
	reqData := make(map[string]any)
	if r == nil {
		return reqData
	}

	reqData["method"] = r.Method
	reqData["path"] = r.URL.Path
	if meta := getResponseMetadata(r); meta != nil && meta.RoutePattern != "" {
		reqData["pathParams"] = extractNamedPathParams(meta.RoutePattern, r.URL.Path)
	}

	// Headers (case-insensitive indexing with CRLF sanitization)
	headers := make(map[string]any)
	for k, vv := range r.Header {
		val := ""
		if len(vv) > 0 {
			val = shared.StripCRLF(vv[0])
		}
		headers[k] = val
		headers[strings.ToLower(k)] = val
	}
	reqData["header"] = headers
	reqData["headers"] = headers

	// Query params
	queries := make(map[string]any)
	for k, vv := range r.URL.Query() {
		if len(vv) == 1 {
			queries[k] = vv[0]
		} else {
			queries[k] = vv
		}
	}
	reqData["query"] = queries

	// Seed extraction for deterministic macros (Section 6.117)
	seedStr := ""
	if qSeed := r.URL.Query().Get("__seed"); qSeed != "" {
		seedStr = qSeed
	} else if hSeed := r.Header.Get("X-Mockctl-Seed"); hSeed != "" {
		seedStr = hSeed
	} else if pref := r.Header.Get("Prefer"); strings.Contains(pref, "seed=") {
		for _, part := range strings.Split(pref, ";") {
			part = strings.TrimSpace(part)
			if strings.HasPrefix(part, "seed=") {
				seedStr = strings.TrimPrefix(part, "seed=")
				break
			}
		}
	}
	if seedStr != "" {
		if s, err := strconv.ParseInt(seedStr, 10, 64); err == nil {
			const maxSeedBound = int64(9007199254740991)
			if s > maxSeedBound {
				s = maxSeedBound
			} else if s < -maxSeedBound {
				s = -maxSeedBound
			}
			reqData["$seed"] = s
		}
	}

	// Body parsing
	if r.Body != nil && r.Body != http.NoBody {
		bodyBytes, err := io.ReadAll(r.Body)
		if err == nil && len(bodyBytes) > 0 {
			r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
			var parsed any
			if err := UnmarshalWithUseNumber(bodyBytes, &parsed); err == nil {
				reqData["body"] = parsed
			}
			reqData["raw_body"] = string(bodyBytes)
		} else {
			r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		}
	}

	return reqData
}

// ResolveRequestPath traverses dot/bracket/pointer paths inside reqData.
func ResolveRequestPath(reqData map[string]any, pathExpr string) any {
	if reqData == nil || pathExpr == "" {
		return nil
	}

	trimmed := strings.TrimPrefix(pathExpr, "$")
	trimmed = strings.TrimPrefix(trimmed, "request.")

	// Direct top-level match
	if val, ok := reqData[trimmed]; ok {
		return val
	}
	if strings.HasPrefix(trimmed, "path.") || strings.HasPrefix(trimmed, "path[") {
		if params, ok := reqData["pathParams"].(map[string]any); ok {
			tokens := tokenizePath(trimmed)
			if len(tokens) > 1 {
				var cur any = params
				for _, tok := range tokens[1:] {
					cur = stepPath(cur, tok)
				}
				if cur != nil {
					return cur
				}
			}
		}
	}

	// Handle JSON Pointer e.g. body#/order/items/0/id
	if idx := strings.Index(trimmed, "#/"); idx != -1 {
		prefix := trimmed[:idx]
		pointer := trimmed[idx+2:]
		target := reqData[prefix]
		return resolveJSONPointer(target, pointer)
	}

	// Parse path tokens e.g. body.order.items[0].id
	tokens := tokenizePath(trimmed)
	var current any = reqData

	for _, token := range tokens {
		if current == nil {
			return nil
		}
		current = stepPath(current, token)
	}

	return current
}

func tokenizePath(p string) []string {
	var tokens []string
	var current strings.Builder

	for i := 0; i < len(p); i++ {
		ch := p[i]
		switch ch {
		case '.':
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}
		case '[':
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}
		case ']':
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}
		default:
			current.WriteByte(ch)
		}
	}
	if current.Len() > 0 {
		tokens = append(tokens, current.String())
	}
	return tokens
}

func stepPath(curr any, token string) any {
	switch v := curr.(type) {
	case map[string]any:
		if val, ok := v[token]; ok {
			return val
		}
		if val, ok := v[strings.ToLower(token)]; ok {
			return val
		}
		// Headers (and other maps) may differ only by casing, e.g.
		// X-Correlation-ID vs the canonical X-Correlation-Id.
		for k, val := range v {
			if strings.EqualFold(k, token) {
				return val
			}
		}
		return nil
	case []any:
		if idx, err := strconv.Atoi(token); err == nil && idx >= 0 && idx < len(v) {
			return v[idx]
		}
		return nil
	case []string:
		if idx, err := strconv.Atoi(token); err == nil && idx >= 0 && idx < len(v) {
			return v[idx]
		}
		return nil
	default:
		return nil
	}
}

func resolveJSONPointer(target any, pointer string) any {
	parts := strings.Split(pointer, "/")
	var current = target
	for _, part := range parts {
		if part == "" {
			continue
		}
		// Unescape ~1 to / and ~0 to ~ (RFC 6901)
		part = strings.ReplaceAll(part, "~1", "/")
		part = strings.ReplaceAll(part, "~0", "~")
		current = stepPath(current, part)
	}
	return current
}

func extractNamedPathParams(pattern, actualPath string) map[string]any {
	patSegs := strings.Split(strings.Trim(pattern, "/"), "/")
	reqSegs := strings.Split(strings.Trim(actualPath, "/"), "/")
	out := make(map[string]any)
	for i := 0; i < len(patSegs) && i < len(reqSegs); i++ {
		seg := patSegs[i]
		if len(seg) > 2 && strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			if strings.Count(seg, "{") > 1 {
				for k, v := range extractCompositeSegmentParams(seg, reqSegs[i]) {
					out[k] = v
				}
				continue
			}
			name := seg[1 : len(seg)-1]
			out[name] = reqSegs[i]
		}
	}
	return out
}

// EchoStaticFields overlays matching request body, path param, and query scalar fields into a static response object (Section 6.75).
func EchoStaticFields(body any, reqData map[string]any) any {
	m, ok := body.(map[string]any)
	if !ok || m == nil || len(reqData) == 0 {
		return body
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	overlay := func(src map[string]any) {
		for k, v := range src {
			if _, exists := out[k]; exists && v != nil {
				out[k] = v
			}
		}
	}
	if qMap, ok := reqData["query"].(map[string]any); ok {
		overlay(qMap)
	}
	if pMap, ok := reqData["pathParams"].(map[string]any); ok {
		overlay(pMap)
	}
	if bMap, ok := reqData["body"].(map[string]any); ok {
		overlay(bMap)
	}
	return out
}
