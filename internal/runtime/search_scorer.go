package runtime

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// ScoreAndFilterRecords evaluates in-memory full-text search relevance across collection items.
// If ?q= or ?search= is provided, scores candidate records, annotates them with _score, and sorts DESC by _score.
func ScoreAndFilterRecords(items []map[string]any, query url.Values) ([]map[string]any, float64, bool) {
	searchVal := query.Get("q")
	if searchVal == "" {
		searchVal = query.Get("search")
	}
	searchVal = strings.TrimSpace(searchVal)
	if searchVal == "" {
		return items, 0, false
	}

	searchLower := strings.ToLower(searchVal)
	tokens := ParseSearchTokens(searchLower)
	if len(tokens) == 0 {
		return items, 0, false
	}

	type scoredItem struct {
		doc   map[string]any
		score float64
	}

	var scored []scoredItem
	var maxScore float64

	for _, item := range items {
		score := computeRelevanceScore(item, searchLower, tokens)
		if score > 0 {
			cloned := make(map[string]any, len(item)+1)
			for k, v := range item {
				cloned[k] = v
			}
			cloned["_score"] = score
			if score > maxScore {
				maxScore = score
			}
			scored = append(scored, scoredItem{doc: cloned, score: score})
		}
	}

	hasCustomSort := query.Get("sort") != "" || query.Get("_sort") != ""
	if !hasCustomSort {
		sort.SliceStable(scored, func(i, j int) bool {
			return scored[i].score > scored[j].score
		})
	}

	result := make([]map[string]any, len(scored))
	for i, s := range scored {
		result[i] = s.doc
	}

	return result, maxScore, true
}

func computeRelevanceScore(doc map[string]any, fullSearch string, tokens []string) float64 {
	var totalScore float64
	allTokensMatched := true

	for _, tok := range tokens {
		var tokenScore float64
		for k, v := range doc {
			if strings.HasPrefix(k, "_") {
				continue
			}
			strVal := strings.ToLower(fmt.Sprintf("%v", v))
			if strVal == "" {
				continue
			}

			kLower := strings.ToLower(k)
			isTitleField := kLower == "name" || kLower == "title" || kLower == "header" || kLower == "subject"

			if strings.Contains(strVal, tok) {
				weight := 1.0
				if isTitleField {
					weight = 3.0
				}
				tokenScore += weight

				if strings.HasPrefix(strVal, tok) {
					tokenScore += 2.0
				}
			}

			if strings.Contains(strVal, fullSearch) {
				tokenScore += 5.0
			}
		}

		if tokenScore == 0 {
			allTokensMatched = false
			break
		}
		totalScore += tokenScore
	}

	if !allTokensMatched {
		return 0
	}
	return totalScore
}

// ParseSearchTokens splits search queries into lowercase tokens, preserving double-quoted phrases (max 10).
func ParseSearchTokens(raw string) []string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var tokens []string
	var cur strings.Builder
	inQuote := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '"' {
			if inQuote {
				if tok := strings.TrimSpace(cur.String()); tok != "" {
					tokens = append(tokens, tok)
				}
				cur.Reset()
				inQuote = false
			} else {
				if cur.Len() > 0 {
					tokens = append(tokens, cur.String())
					cur.Reset()
				}
				inQuote = true
			}
			continue
		}
		if !inQuote && (c == ' ' || c == '\t' || c == '\n' || c == '\r') {
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteByte(c)
	}
	if cur.Len() > 0 {
		if tok := strings.TrimSpace(cur.String()); tok != "" {
			tokens = append(tokens, tok)
		}
	}
	if len(tokens) > 10 {
		tokens = tokens[:10]
	}
	return tokens
}
