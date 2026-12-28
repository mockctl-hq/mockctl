package runtime

import (
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// GroupedAggregationResult holds paginated aggregation results.
type GroupedAggregationResult struct {
	Groups     map[string]map[string]any `json:"groups"`
	Pagination GroupedPagination         `json:"pagination"`
}

type GroupedPagination struct {
	TotalGroups int    `json:"total_groups"`
	Page        int    `json:"page"`
	Limit       int    `json:"limit"`
	HasMore     bool   `json:"has_more"`
	NextCursor  string `json:"next_cursor,omitempty"`
}

// GroupAndPaginate computes aggregates by group key and paginates group bins.
func GroupAndPaginate(items []map[string]any, query url.Values) *GroupedAggregationResult {
	groupByKey := query.Get("_groupBy")
	if groupByKey == "" {
		groupByKey = query.Get("groupBy")
	}
	if groupByKey == "" {
		return nil
	}

	// Extract pagination
	page := 1
	limit := 10
	if pStr := query.Get("_page"); pStr != "" {
		if p, err := strconv.Atoi(pStr); err == nil && p > 0 {
			page = p
		}
	} else if pStr := query.Get("page"); pStr != "" {
		if p, err := strconv.Atoi(pStr); err == nil && p > 0 {
			page = p
		}
	}

	if lStr := query.Get("_limit"); lStr != "" {
		if l, err := strconv.Atoi(lStr); err == nil && l > 0 {
			limit = l
		}
	} else if lStr := query.Get("limit"); lStr != "" {
		if l, err := strconv.Atoi(lStr); err == nil && l > 0 {
			limit = l
		}
	}

	// 1. Bin items by group key
	bins := make(map[string][]map[string]any)
	for _, item := range items {
		gVal := fmt.Sprint(item[groupByKey])
		if gVal == "" || gVal == "<nil>" {
			gVal = "unassigned"
		}
		bins[gVal] = append(bins[gVal], item)
	}

	// 2. Sort group keys deterministically
	keys := make([]string, 0, len(bins))
	for k := range bins {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	totalGroups := len(keys)

	// 3. Slice keys for pagination (supports ?_after=<key> cursor or offset pagination)
	start := (page - 1) * limit
	if afterKey := query.Get("_after"); afterKey != "" {
		start = totalGroups
		for i, k := range keys {
			if k == afterKey {
				start = i + 1
				break
			}
		}
	}
	if start > totalGroups {
		start = totalGroups
	}
	end := start + limit
	if end > totalGroups {
		end = totalGroups
	}
	slicedKeys := keys[start:end]
	nextCursor := ""
	if end < totalGroups && len(slicedKeys) > 0 {
		nextCursor = slicedKeys[len(slicedKeys)-1]
	}

	// 4. Compute aggregates per group bin (supports multi comma-separated ops: sum/avg/min/max/count)
	aggregateExpr := query.Get("_aggregate")
	if aggregateExpr == "" {
		aggregateExpr = query.Get("aggregate")
	}

	groupsResult := make(map[string]map[string]any, len(slicedKeys))
	for _, k := range slicedKeys {
		binItems := bins[k]
		binMetrics := ComputeCollectionAggregates(binItems, aggregateExpr)
		binMetrics["count"] = len(binItems)
		groupsResult[k] = binMetrics
	}

	return &GroupedAggregationResult{
		Groups: groupsResult,
		Pagination: GroupedPagination{
			TotalGroups: totalGroups,
			Page:        page,
			Limit:       limit,
			HasMore:     end < totalGroups,
			NextCursor:  nextCursor,
		},
	}
}

// ComputeCollectionAggregates calculates summary metrics (count, sum, avg, min, max) across items.
func ComputeCollectionAggregates(items []map[string]any, aggExpr string) map[string]any {
	result := make(map[string]any)
	result["count"] = len(items)
	if aggExpr == "" {
		return result
	}

	parts := strings.Split(aggExpr, ",")
	type stat struct {
		sum   float64
		count int
		min   float64
		max   float64
	}
	fieldStats := make(map[string]stat)

	for _, item := range items {
		for k, v := range item {
			if f, ok := toFloat(v); ok {
				s := fieldStats[k]
				s.sum += f
				if s.count == 0 || f < s.min {
					s.min = f
				}
				if s.count == 0 || f > s.max {
					s.max = f
				}
				s.count++
				fieldStats[k] = s
			}
		}
	}

	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "count" || p == "" {
			continue
		}
		if !strings.Contains(p, ":") {
			continue
		}
		sub := strings.SplitN(p, ":", 2)
		op := strings.ToLower(strings.TrimSpace(sub[0]))
		field := strings.TrimSpace(sub[1])

		st := fieldStats[field]

		switch op {
		case "sum":
			if _, has := result["sum"]; !has {
				result["sum"] = make(map[string]float64)
			}
			result["sum"].(map[string]float64)[field] = st.sum
		case "avg":
			if _, has := result["avg"]; !has {
				result["avg"] = make(map[string]float64)
			}
			if st.count > 0 {
				avgVal := st.sum / float64(st.count)
				result["avg"].(map[string]float64)[field] = math.Round(avgVal*100) / 100
			} else {
				result["avg"].(map[string]float64)[field] = 0
			}
		case "min":
			if _, has := result["min"]; !has {
				result["min"] = make(map[string]float64)
			}
			result["min"].(map[string]float64)[field] = st.min
		case "max":
			if _, has := result["max"]; !has {
				result["max"] = make(map[string]float64)
			}
			result["max"].(map[string]float64)[field] = st.max
		}
	}

	return result
}
