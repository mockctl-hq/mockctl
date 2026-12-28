package runtime

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

func filterAndSortRecords(items []map[string]any, query url.Values) []map[string]any {
	if len(items) == 0 {
		return nil
	}
	items = FilterExpired(items)

	var filtered []map[string]any
	for _, item := range items {
		if matchRecord(item, query) {
			filtered = append(filtered, item)
		}
	}
	if query.Get("q") != "" || query.Get("search") != "" {
		filtered, _, _ = ScoreAndFilterRecords(filtered, query)
		filtered = ApplySearchHighlighting(filtered, query)
	}
	if query.Get("_near") != "" || query.Get("near") != "" || query.Get("_bbox") != "" || query.Get("bbox") != "" {
		filtered = ApplySpatialFilter(filtered, query)
	}

	sortKey := firstNonEmptyQuery(query, "_sort", "sort")
	orderKey := firstNonEmptyQuery(query, "_order", "order")
	if sortKey != "" {
		SortCompound(filtered, sortKey, orderKey)
	}
	return filtered
}

func paginateFilteredRecords(filtered []map[string]any, query url.Values, reqURL string, macroState *MacroState) ([]map[string]any, int, string, string) {
	totalCount := len(filtered)
	if totalCount == 0 {
		return []map[string]any{}, 0, "", ""
	}

	// Tree traversal (?_tree=true or ?_depth=N)
	if query.Get("_tree") == "true" || query.Get("_depth") != "" {
		tree := BuildHierarchicalTree(filtered, query)
		return tree, len(tree), "", ""
	}

	// Random sampling (?_sample=N, ?_random=true, ?__shuffle=true)
	sampleCount := 0
	if query.Get("__shuffle") == "true" || query.Get("_shuffle") == "true" {
		sampleCount = len(filtered)
	} else if sStr := query.Get("_sample"); sStr != "" {
		if s, err := strconv.Atoi(sStr); err == nil && s > 0 {
			sampleCount = s
		}
	} else if query.Get("_random") == "true" {
		sampleCount = 1
		if lStr := query.Get("limit"); lStr != "" {
			if l, err := strconv.Atoi(lStr); err == nil && l > 0 {
				sampleCount = l
			}
		}
	}
	if sampleCount > 0 {
		seed := int64(0)
		if seedStr := query.Get("__seed"); seedStr != "" {
			seed, _ = strconv.ParseInt(seedStr, 10, 64)
			const maxSeedBound = int64(9007199254740991)
			if seed > maxSeedBound {
				seed = maxSeedBound
			} else if seed < -maxSeedBound {
				seed = -maxSeedBound
			}
		} else if defSeed := stateOrDefault(macroState).SeedValue(); defSeed != 0 {
			seed = defSeed
		}
		sampled := SampleRecords(filtered, sampleCount, seed)
		return sampled, len(sampled), "", ""
	}

	// Pagination
	page, limit, start := resolveOffsetPagination(query, totalCount)

	var sliced []map[string]any
	nextCursor := ""
	beforeID := firstNonEmptyQuery(query, "before", "_before")
	cursorID := firstNonEmptyQuery(query, "after", "cursor", "_after", "_cursor")
	if beforeID != "" {
		sliced, nextCursor = SliceWithBeforeCursor(filtered, beforeID, limit)
	} else if cursorID != "" || query.Has("after") || query.Has("cursor") {
		sliced, nextCursor = SliceWithCursor(filtered, cursorID, limit)
	} else {
		if start > totalCount {
			start = totalCount
		}
		end := start + limit
		if end > totalCount {
			end = totalCount
		}
		sliced = filtered[start:end]
	}

	// Property omission (?_omit=a,b) via unified safe negative projection
	omitFilter := query.Get("_omit")
	if omitFilter == "" {
		omitFilter = query.Get("omit")
	}
	if omitFilter != "" {
		sliced = ApplySparseFieldsets(sliced, "-"+strings.ReplaceAll(omitFilter, ",", ",-"))
	}

	// Sparse fieldsets (_fields / fields / _select / select)
	fieldFilter := query.Get("_fields")
	if fieldFilter == "" {
		fieldFilter = query.Get("fields")
	}
	if fieldFilter == "" {
		fieldFilter = query.Get("_select")
	}
	if fieldFilter == "" {
		fieldFilter = query.Get("select")
	}
	if fieldFilter != "" {
		sliced = ApplySparseFieldsets(sliced, fieldFilter)
	}

	// Highlighting & Snippets (?_highlight=true / ?_highlight=field1,field2 / ?_snippet=field:N)
	if query.Get("_highlight") != "" || query.Get("highlight") != "" {
		sliced = ApplySearchHighlighting(sliced, query)
	}

	if sliced == nil {
		sliced = []map[string]any{}
	}

	// Build RFC 8288 Link header if paginated
	cleanBase := strings.Split(reqURL, "?")[0]
	linkHeader := BuildPaginationLinks(cleanBase, query, page, limit, totalCount)

	return sliced, totalCount, linkHeader, nextCursor
}

func matchRecord(doc map[string]any, query url.Values) bool {
	// 1. Full-Text Search (?q= / ?search=) bounded to max 10 tokens
	searchVal := query.Get("q")
	if searchVal == "" {
		searchVal = query.Get("search")
	}
	if searchVal != "" {
		tokens := ParseSearchTokens(searchVal)
		docText := strings.ToLower(flattenDocText(doc))
		for _, token := range tokens {
			if !strings.Contains(docText, token) {
				return false
			}
		}
	}

	// 2. Query param filtering & operators
	hasRel := query.Get("_has")
	for key, values := range query {
		if strings.HasPrefix(key, "_") || isReservedPaginationOrSearchKey(key) {
			continue
		}
		if key == "ids" || key == "ids[]" {
			docID := fmt.Sprint(doc["id"])
			foundID := false
			for _, val := range values {
				for _, part := range strings.Split(val, ",") {
					if strings.TrimSpace(part) == docID {
						foundID = true
						break
					}
				}
				if foundID {
					break
				}
			}
			if !foundID {
				return false
			}
			continue
		}
		if hasRel != "" && strings.HasPrefix(key, hasRel+".") {
			continue
		}
		field, op := parseFieldAndOp(key)
		docVal, exists := getNestedField(doc, field)

		if op == "null" {
			if !exists || docVal == nil {
				continue
			}
			return false
		}
		if op == "exists" {
			want := len(values) == 0 || values[0] == "" || strings.EqualFold(values[0], "true") || values[0] == "1"
			if exists == want {
				continue
			}
			return false
		}
		if (op == "not_null" && (!exists || docVal == nil)) || !exists {
			return false
		}
		matched := false
		for _, v := range values {
			if compareValues(docVal, op, v) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func parseFieldAndOp(key string) (string, string) {
	for _, op := range []string{"not_null", "contains", "gte", "lte", "gt", "lt", "ne", "in", "null", "exists"} {
		if strings.HasSuffix(key, "_"+op) || strings.HasSuffix(key, "."+op) {
			return key[:len(key)-len(op)-1], op
		}
		if strings.HasSuffix(key, "["+op+"]") {
			return strings.TrimSuffix(key, "["+op+"]"), op
		}
	}
	return key, "eq"
}

func isReservedPaginationOrSearchKey(key string) bool {
	switch key {
	case "page", "limit", "per_page", "size", "page_size", "page[size]", "page[number]", "offset",
		"sort", "order", "q", "search", "fields", "select", "omit", "highlight", "aggregate", "groupBy",
		"after", "before", "cursor", "include_deleted", "with_trashed", "only_deleted", "near", "bbox", "onDelete", "cascade":
		return true
	}
	return false
}

func getNestedField(doc map[string]any, path string) (any, bool) {
	if val, ok := lookupNestedField(doc, path); ok {
		return val, true
	}
	if strings.HasPrefix(path, "filter.") {
		return lookupNestedField(doc, strings.TrimPrefix(path, "filter."))
	}
	return nil, false
}
