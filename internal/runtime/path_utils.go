package runtime

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
)

var (
	wildcardPatternRegex = regexp.MustCompile(`\{([a-zA-Z0-9_]+)[\*\+]\}`)
	compositeParamRegex  = regexp.MustCompile(`\{([a-zA-Z0-9_]+)\}`)
)

func translateWildcardPath(path string) string {
	path = wildcardPatternRegex.ReplaceAllString(path, "{$1...}")
	parts := strings.Split(path, "/")
	for i, p := range parts {
		if strings.Contains(p, "{") {
			if strings.Count(p, "{") > 1 || !strings.HasPrefix(p, "{") || !strings.HasSuffix(p, "}") {
				parts[i] = fmt.Sprintf("{seg_%d}", i)
			}
		}
	}
	return strings.Join(parts, "/")
}

func normalizeMatrixAndLabelPath(r *http.Request) {
	orig := r.URL.Path
	if idx := strings.Index(orig, ";"); idx != -1 {
		matrixPart := orig[idx+1:]
		for _, pair := range strings.Split(matrixPart, ";") {
			kv := strings.SplitN(pair, "=", 2)
			if len(kv) == 2 && kv[0] == "id" {
				r.URL.Path = orig[:idx] + "/" + kv[1]
				return
			}
		}
	}
	if dotIdx := strings.LastIndex(orig, "."); dotIdx != -1 && !strings.Contains(orig[dotIdx:], "/") {
		labelPart := orig[dotIdx+1:]
		if _, err := strconv.Atoi(labelPart); err == nil {
			r.URL.Path = orig[:dotIdx] + "/" + labelPart
		}
	}
}

// buildFlatPath extracts variables from the Go 1.22 mux and maps them into the path.
func buildFlatPath(r *http.Request, endpoint generator.EndpointHandler) string {
	return strings.TrimPrefix(r.URL.Path, "/")
}

// extractPathParams extracts named parameters declared as {param} in the endpoint pattern from actual request URL.
func extractPathParams(pattern, actual string) map[string]string {
	params := make(map[string]string)
	if strings.Contains(actual, ";") {
		semiIdx := strings.Index(actual, ";")
		for _, pair := range strings.Split(actual[semiIdx+1:], ";") {
			kv := strings.SplitN(pair, "=", 2)
			if len(kv) == 2 {
				params[kv[0]] = kv[1]
			}
		}
	}
	patternParts := strings.Split(strings.Trim(pattern, "/"), "/")
	actualParts := strings.Split(strings.Trim(actual, "/"), "/")
	if len(patternParts) > 0 && strings.HasPrefix(patternParts[len(patternParts)-1], "{") && strings.HasSuffix(patternParts[len(patternParts)-1], "}") {
		pName := strings.Trim(patternParts[len(patternParts)-1], "{}")
		if dotIdx := strings.LastIndex(actual, "."); dotIdx != -1 {
			labelPart := actual[dotIdx+1:]
			if _, err := strconv.Atoi(labelPart); err == nil {
				params[pName] = labelPart
			}
		}
	}
	if len(actualParts) < len(patternParts) {
		return params
	}
	offset := len(actualParts) - len(patternParts)
	for i, p := range patternParts {
		if strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}") && strings.Count(p, "{") == 1 {
			paramName := strings.Trim(p, "{}")
			rawVal := actualParts[offset+i]
			if unescaped, err := url.PathUnescape(rawVal); err == nil {
				rawVal = unescaped
			}
			params[paramName] = rawVal
		} else if strings.Contains(p, "{") {
			subParams := extractCompositeSegmentParams(p, actualParts[offset+i])
			for k, v := range subParams {
				params[k] = v
			}
		}
	}
	return params
}

func extractCompositeSegmentParams(patternSeg, actualSeg string) map[string]string {
	res := make(map[string]string)
	var sb strings.Builder
	sb.WriteString("^")
	lastIdx := 0
	matches := compositeParamRegex.FindAllStringSubmatchIndex(patternSeg, -1)
	for _, loc := range matches {
		sb.WriteString(regexp.QuoteMeta(patternSeg[lastIdx:loc[0]]))
		paramName := patternSeg[loc[2]:loc[3]]
		delim := "/"
		if loc[1] < len(patternSeg) {
			delim = string(patternSeg[loc[1]]) + "/"
		}
		sb.WriteString(fmt.Sprintf("(?P<%s>[^%s]+)", paramName, regexp.QuoteMeta(delim)))
		lastIdx = loc[1]
	}
	sb.WriteString(regexp.QuoteMeta(patternSeg[lastIdx:]))
	sb.WriteString("$")

	re, err := regexp.Compile(sb.String())
	if err != nil {
		return res
	}
	subMatch := re.FindStringSubmatch(actualSeg)
	if len(subMatch) == 0 {
		return res
	}
	for i, name := range re.SubexpNames() {
		if i != 0 && name != "" {
			val := subMatch[i]
			if unescaped, err := url.PathUnescape(val); err == nil {
				val = unescaped
			}
			res[name] = val
		}
	}
	return res
}

// ApplyParameterDefaults injects default query and header values defined in OpenAPI contracts when omitted by clients.
func ApplyParameterDefaults(r *http.Request, defaultQueryParams, defaultHeaders map[string]string) {
	if len(defaultHeaders) > 0 {
		for hName, hVal := range defaultHeaders {
			if r.Header.Get(hName) == "" {
				r.Header.Set(hName, hVal)
			}
		}
	}
	if len(defaultQueryParams) > 0 {
		q := r.URL.Query()
		changed := false
		for qName, qVal := range defaultQueryParams {
			if !q.Has(qName) {
				q.Set(qName, qVal)
				changed = true
			}
		}
		if changed {
			r.URL.RawQuery = q.Encode()
		}
	}
}

// wrapEnvelopeIfNeeded wraps collection items in an envelope object if declared by the OpenAPI response schema.
func wrapEnvelopeIfNeeded(templateBody any, records []map[string]any, totalCount int, query url.Values, nextCursor ...string) any {
	tmplMap, ok := templateBody.(map[string]any)
	if !ok {
		return records
	}
	var arrayKey string
	for _, candidate := range []string{"data", "items", "results", "records"} {
		if _, exists := tmplMap[candidate]; exists {
			arrayKey = candidate
			break
		}
	}
	if arrayKey == "" {
		for k, v := range tmplMap {
			if _, isSlice := v.([]any); isSlice {
				arrayKey = k
				break
			}
		}
	}
	if arrayKey == "" {
		return records
	}

	envelope := make(map[string]any)
	for k, v := range tmplMap {
		envelope[k] = v
	}
	envelope[arrayKey] = records
	if _, ok := envelope["total"]; ok {
		envelope["total"] = totalCount
	}
	if _, ok := envelope["count"]; ok {
		envelope["count"] = len(records)
	}
	if _, ok := envelope["page"]; ok {
		if p, err := strconv.Atoi(query.Get("page")); err == nil && p > 0 {
			envelope["page"] = p
		}
	}
	if _, ok := envelope["limit"]; ok {
		if l, err := strconv.Atoi(firstNonEmptyQuery(query, "limit", "_limit", "per_page", "size", "page_size")); err == nil && l > 0 {
			envelope["limit"] = l
		}
	}
	cursorVal := ""
	if len(nextCursor) > 0 {
		cursorVal = nextCursor[0]
	}
	usedCursor := query.Has("after") || query.Has("cursor") || query.Has("before") || query.Has("_after") || query.Has("_cursor") || query.Has("_before")
	if _, hasNC := envelope["next_cursor"]; hasNC || usedCursor {
		if cursorVal != "" {
			envelope["next_cursor"] = cursorVal
		} else {
			envelope["next_cursor"] = nil
		}
	}
	if _, hasHM := envelope["has_more"]; hasHM || usedCursor {
		envelope["has_more"] = cursorVal != ""
	}
	return envelope
}

func lookupTemplateWithDefault(endpoint generator.EndpointHandler, code int) (int, generator.ResponseTemplate, bool) {
	if tmpl, ok := endpoint.Responses[code]; ok {
		return code, tmpl, true
	}
	if endpoint.DefaultResponse != nil {
		return code, *endpoint.DefaultResponse, true
	}
	return code, generator.ResponseTemplate{
		Headers: map[string]string{"Content-Type": "application/json"},
		Body:    map[string]any{"code": code, "message": http.StatusText(code)},
	}, true
}

// getMatchingTemplate finds the response template matching query/prefer/header overrides, 200 OK, or any defined response.
func getMatchingTemplate(endpoint generator.EndpointHandler, r *http.Request) (int, generator.ResponseTemplate, bool) {
	if qCode := r.URL.Query().Get("__code"); qCode != "" {
		if c, err := strconv.Atoi(qCode); err == nil {
			return lookupTemplateWithDefault(endpoint, c)
		}
	}
	for _, hKey := range []string{"X-Mockctl-Status", "X-Mockctl-Code"} {
		if hCode := strings.TrimSpace(r.Header.Get(hKey)); hCode != "" {
			if c, err := strconv.Atoi(hCode); err == nil {
				return lookupTemplateWithDefault(endpoint, c)
			}
		}
	}
	if prefer := r.Header.Get("Prefer"); prefer != "" {
		for _, sep := range []string{";", ","} {
			for _, part := range strings.Split(prefer, sep) {
				part = strings.TrimSpace(part)
				if strings.HasPrefix(part, "code=") {
					if c, err := strconv.Atoi(strings.TrimPrefix(part, "code=")); err == nil && c >= 100 && c <= 599 {
						return lookupTemplateWithDefault(endpoint, c)
					}
				}
			}
		}
	}
	if endpoint.MockStatus > 0 {
		return lookupTemplateWithDefault(endpoint, endpoint.MockStatus)
	}

	if tmpl, ok := endpoint.Responses[http.StatusOK]; ok {
		return http.StatusOK, tmpl, true
	}
	for st, tmpl := range endpoint.Responses {
		return st, tmpl, true
	}
	if endpoint.DefaultResponse != nil {
		return http.StatusOK, *endpoint.DefaultResponse, true
	}
	return 0, generator.ResponseTemplate{}, false
}
