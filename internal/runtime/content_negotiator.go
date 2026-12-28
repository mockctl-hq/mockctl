package runtime

import (
	"mime"
	"sort"
	"strconv"
	"strings"
)

type acceptRange struct {
	raw         string
	mediaType   string
	q           float64
	specificity int
}

// ParseAcceptRanges parses an RFC 9110 / RFC 7231 Accept header into sorted quality-weighted ranges.
func ParseAcceptRanges(header string) []acceptRange {
	if strings.TrimSpace(header) == "" {
		return nil
	}

	var ranges []acceptRange
	parts := strings.Split(header, ",")
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			continue
		}
		params := strings.Split(trimmed, ";")
		media := strings.ToLower(strings.TrimSpace(params[0]))
		q := 1.0
		hasNonQParams := false
		for _, param := range params[1:] {
			param = strings.TrimSpace(param)
			if strings.HasPrefix(strings.ToLower(param), "q=") {
				if parsedQ, err := strconv.ParseFloat(param[2:], 64); err == nil {
					q = parsedQ
					if q < 0 {
						q = 0
					} else if q > 1 {
						q = 1
					}
				}
			} else if param != "" {
				hasNonQParams = true
			}
		}

		spec := 2
		if media == "*/*" {
			spec = 0
		} else if strings.HasSuffix(media, "/*") {
			spec = 1
		} else if hasNonQParams {
			spec = 3
		}

		ranges = append(ranges, acceptRange{
			raw:         trimmed,
			mediaType:   media,
			q:           q,
			specificity: spec,
		})
	}

	sort.SliceStable(ranges, func(i, j int) bool {
		if ranges[i].q != ranges[j].q {
			return ranges[i].q > ranges[j].q
		}
		return ranges[i].specificity > ranges[j].specificity
	})

	return ranges
}

// NegotiateContentType selects the highest priority supported content type matching the Accept header.
func NegotiateContentType(acceptHeader string, supported []string, defaultType string) (string, bool) {
	ranges := ParseAcceptRanges(acceptHeader)
	if len(ranges) == 0 {
		return defaultType, true
	}
	for _, s := range supported {
		if strings.TrimSpace(strings.ToLower(s)) == "*/*" {
			if defaultType == "" {
				defaultType = "application/json"
			}
			return defaultType, true
		}
	}

	forbidden := make(map[string]bool)
	for _, r := range ranges {
		if r.q <= 0 {
			if r.mediaType == "*/*" {
				return "", false
			}
			for _, s := range supported {
				if matchMediaType(s, r.raw) || matchMediaType(s, r.mediaType) {
					forbidden[s] = true
				}
			}
		}
	}

	// Tier 1: Exact Parameter Matching (RFC 6.274)
	for _, r := range ranges {
		if r.q <= 0 {
			continue
		}
		for _, s := range supported {
			if !forbidden[s] && matchExactMediaTypeWithParams(s, r.raw) {
				return s, true
			}
		}
	}

	// Tier 2: Base Media Type Matching
	for _, r := range ranges {
		if r.q <= 0 {
			continue
		}
		for _, s := range supported {
			if !forbidden[s] && matchMediaType(s, r.mediaType) {
				if strings.Contains(r.raw, ";") && !strings.Contains(s, ";") {
					cleanParams := stripQualityParam(r.raw[strings.Index(r.raw, ";"):])
					if cleanParams != "" {
						return s + cleanParams, true
					}
				}
				return s, true
			}
		}
	}

	return "", false
}

func matchExactMediaTypeWithParams(supported, requested string) bool {
	sMedia, sParams, err1 := mime.ParseMediaType(supported)
	rMedia, rParams, err2 := mime.ParseMediaType(requested)
	if err1 != nil || err2 != nil {
		return false
	}
	delete(rParams, "q")
	if len(rParams) == 0 {
		return false
	}
	if sMedia != rMedia && rMedia != "*/*" {
		return false
	}
	for k, v := range rParams {
		if sParams[k] != v {
			return false
		}
	}
	return true
}

func stripQualityParam(params string) string {
	parts := strings.Split(params, ";")
	var kept []string
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" || strings.HasPrefix(strings.ToLower(trimmed), "q=") {
			continue
		}
		kept = append(kept, trimmed)
	}
	if len(kept) == 0 {
		return ""
	}
	return "; " + strings.Join(kept, "; ")
}

func matchMediaType(supported, pattern string) bool {
	if pattern == "*/*" {
		return true
	}
	s := strings.ToLower(strings.TrimSpace(supported))
	p := strings.ToLower(strings.TrimSpace(pattern))
	sBase := strings.TrimSpace(strings.Split(s, ";")[0])
	pBase := strings.TrimSpace(strings.Split(p, ";")[0])
	if sBase == pBase {
		return true
	}
	if strings.HasSuffix(pBase, "/*") {
		mainType := strings.TrimSuffix(pBase, "/*")
		return strings.HasPrefix(sBase, mainType+"/")
	}
	return false
}
