package runtime

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"sort"
	"strconv"
	"strings"
	"time"
)

type sortCriterion struct {
	field  string
	isDesc bool
}

// SortCompound sorts records using compound multi-field criteria with tie-breaking.
func SortCompound(items []map[string]any, sortExpr, orderExpr string) {
	if len(items) <= 1 || sortExpr == "" {
		return
	}

	criteria := parseSortCriteria(sortExpr, orderExpr)
	if len(criteria) == 0 {
		return
	}

	sort.SliceStable(items, func(i, j int) bool {
		docA := items[i]
		docB := items[j]

		for _, crit := range criteria {
			valA, okA := docA[crit.field]
			valB, okB := docB[crit.field]

			if !okA && !okB {
				continue
			}
			if !okA {
				return false // nulls last
			}
			if !okB {
				return true // nulls last
			}

			cmp := compareSortValues(valA, valB)
			if cmp != 0 {
				if crit.isDesc {
					return cmp > 0
				}
				return cmp < 0
			}
		}
		return false
	})
}

func parseSortCriteria(sortExpr, orderExpr string) []sortCriterion {
	var criteria []sortCriterion
	sortParts := strings.Split(sortExpr, ",")
	orderParts := strings.Split(orderExpr, ",")

	for i, part := range sortParts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}

		field := part
		isDesc := false

		if strings.Contains(part, ":") {
			sub := strings.SplitN(part, ":", 2)
			field = strings.TrimSpace(sub[0])
			if strings.ToLower(strings.TrimSpace(sub[1])) == "desc" {
				isDesc = true
			}
		} else if strings.HasPrefix(field, "-") {
			field = strings.TrimPrefix(field, "-")
			isDesc = true
		} else if i < len(orderParts) && strings.ToLower(strings.TrimSpace(orderParts[i])) == "desc" {
			isDesc = true
		} else if len(orderParts) == 1 && strings.ToLower(strings.TrimSpace(orderParts[0])) == "desc" {
			isDesc = true
		}

		criteria = append(criteria, sortCriterion{field: field, isDesc: isDesc})
		if len(criteria) >= 5 {
			break
		}
	}

	return criteria
}

func compareSortValues(a, b any) int {
	// Try float comparison
	numA, isNumA := toFloat(a)
	numB, isNumB := toFloat(b)
	if isNumA && isNumB {
		if numA < numB {
			return -1
		}
		if numA > numB {
			return 1
		}
		return 0
	}

	// Try time comparison
	tA, isTA := toTime(a)
	tB, isTB := toTime(b)
	if isTA && isTB {
		if tA.Before(tB) {
			return -1
		}
		if tA.After(tB) {
			return 1
		}
		return 0
	}

	// Fallback to string comparison
	strA := fmt.Sprint(a)
	strB := fmt.Sprint(b)
	return strings.Compare(strA, strB)
}

func toFloat(v any) (float64, bool) {
	switch val := v.(type) {
	case json.Number:
		if f, err := val.Float64(); err == nil {
			return f, true
		}
	case float64:
		return val, true
	case int:
		return float64(val), true
	case int64:
		return float64(val), true
	case string:
		if f, err := strconv.ParseFloat(val, 64); err == nil {
			return f, true
		}
	}
	return 0, false
}

func toTime(v any) (time.Time, bool) {
	if s, ok := v.(string); ok && len(s) >= 10 {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t, true
		}
		if t, err := time.Parse("2006-01-02", s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// SampleRecords extracts a random subset of items using Fisher-Yates shuffle.
func SampleRecords(items []map[string]any, sampleCount int, seed int64) []map[string]any {
	if len(items) == 0 || sampleCount <= 0 {
		return []map[string]any{}
	}
	if sampleCount > len(items) {
		sampleCount = len(items)
	}

	copied := make([]map[string]any, len(items))
	copy(copied, items)

	var rng *rand.Rand
	if seed != 0 {
		sort.SliceStable(copied, func(i, j int) bool {
			idI := fmt.Sprintf("%v", copied[i]["id"])
			idJ := fmt.Sprintf("%v", copied[j]["id"])
			return idI < idJ
		})
		rng = rand.New(rand.NewSource(seed)) // #nosec G404 -- deterministic seeded shuffle is intended
	}

	for i := len(copied) - 1; i > 0; i-- {
		var j int
		if rng != nil {
			j = rng.Intn(i + 1)
		} else {
			j = rand.Intn(i + 1) // #nosec G404 -- deterministic seeded shuffle is intended
		}
		copied[i], copied[j] = copied[j], copied[i]
	}

	return copied[:sampleCount]
}
