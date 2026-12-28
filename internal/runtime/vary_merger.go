package runtime

import (
	"net/http"
	"strings"
)

// MergeVaryHeader merges new Vary tokens into the response writer's Vary header without duplicates.
func MergeVaryHeader(w http.ResponseWriter, newTokens string) {
	existing := w.Header().Values("Vary")
	var allTokens []string
	if len(existing) > 0 {
		allTokens = append(allTokens, existing...)
	}
	allTokens = append(allTokens, newTokens)
	merged := CombineVaryTokens(allTokens...)
	if merged != "" {
		w.Header().Set("Vary", merged)
	}
}

// CombineVaryTokens deduplicates comma-separated tokens case-insensitively, preserving original casing.
func CombineVaryTokens(tokenGroups ...string) string {
	seen := make(map[string]bool)
	var result []string

	for _, group := range tokenGroups {
		for _, token := range strings.Split(group, ",") {
			trimmed := strings.TrimSpace(token)
			if trimmed == "" {
				continue
			}
			lower := strings.ToLower(trimmed)
			if !seen[lower] {
				seen[lower] = true
				result = append(result, trimmed)
			}
		}
	}

	return strings.Join(result, ", ")
}
