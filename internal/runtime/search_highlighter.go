package runtime

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// ApplySearchHighlighting adds _highlightResult to search results when ?_highlight= is specified (RFC 6.275).
func ApplySearchHighlighting(items []map[string]any, query url.Values) []map[string]any {
	hlParam := query.Get("_highlight")
	if hlParam == "" {
		hlParam = query.Get("highlight")
	}
	if hlParam == "" || len(items) == 0 {
		return items
	}

	searchVal := query.Get("q")
	if searchVal == "" {
		searchVal = query.Get("search")
	}
	searchVal = strings.TrimSpace(searchVal)
	if searchVal == "" {
		return items
	}

	tokens := strings.Fields(strings.ToLower(searchVal))
	if len(tokens) == 0 {
		return items
	}

	tag := query.Get("_highlight_tag")
	if tag == "" {
		tag = "mark"
	}
	openTag := "<" + tag + ">"
	closeTag := "</" + tag + ">"

	var targetFields map[string]bool
	if hlParam != "true" && hlParam != "1" {
		targetFields = make(map[string]bool)
		for _, f := range strings.Split(hlParam, ",") {
			targetFields[strings.TrimSpace(f)] = true
		}
	}

	snippetField := ""
	snippetLen := 0
	if snip := query.Get("_snippet"); snip != "" {
		parts := strings.Split(snip, ":")
		snippetField = strings.TrimSpace(parts[0])
		if len(parts) > 1 {
			snippetLen, _ = strconv.Atoi(parts[1])
		}
		if snippetLen <= 0 {
			snippetLen = 60
		}
	}

	result := make([]map[string]any, len(items))
	for i, item := range items {
		hlMap := make(map[string]any)
		for k, v := range item {
			if strings.HasPrefix(k, "_") {
				continue
			}
			if targetFields != nil && !targetFields[k] {
				continue
			}
			strVal, ok := v.(string)
			if !ok || strVal == "" {
				continue
			}

			highlighted, matchedTokens := highlightText(strVal, tokens, openTag, closeTag)
			if matchedTokens > 0 {
				matchLevel := "partial"
				if matchedTokens >= len(tokens) {
					matchLevel = "full"
				}

				if k == snippetField && snippetLen > 0 {
					highlighted = truncateSnippet(highlighted, openTag, snippetLen)
				}

				hlMap[k] = map[string]any{
					"value":      highlighted,
					"matchLevel": matchLevel,
				}
			}
		}

		cloned := make(map[string]any, len(item)+1)
		for k, v := range item {
			cloned[k] = v
		}
		cloned["_highlightResult"] = hlMap
		result[i] = cloned
	}

	return result
}

func highlightText(text string, tokens []string, openTag, closeTag string) (string, int) {
	lower := strings.ToLower(text)
	matchedCount := 0

	for _, tok := range tokens {
		if strings.Contains(lower, tok) {
			matchedCount++
		}
	}
	if matchedCount == 0 {
		return text, 0
	}

	res := text
	for _, tok := range tokens {
		re := regexp.MustCompile("(?i)" + regexp.QuoteMeta(tok))
		res = re.ReplaceAllStringFunc(res, func(m string) string {
			return openTag + m + closeTag
		})
	}

	return res, matchedCount
}

func truncateSnippet(highlighted, openTag string, maxLen int) string {
	idx := strings.Index(highlighted, openTag)
	if idx == -1 || len(highlighted) <= maxLen {
		return highlighted
	}

	start := idx - 20
	if start < 0 {
		start = 0
	}
	end := start + maxLen
	if end > len(highlighted) {
		end = len(highlighted)
	}

	prefix := ""
	if start > 0 {
		prefix = "..."
	}
	suffix := ""
	if end < len(highlighted) {
		suffix = "..."
	}

	return prefix + strings.TrimSpace(highlighted[start:end]) + suffix
}
