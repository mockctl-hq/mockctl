package runtime

import (
	"net/http"
	"strconv"
	"strings"
)

// CheckItemsRangePagination evaluates RFC 7233 Range: items=start-end collection slicing (RFC 6.163).
// Returns (slicedItems, isRange, isSatisfiable, start, end).
func CheckItemsRangePagination(r *http.Request, items []map[string]any, totalCount int) ([]map[string]any, bool, bool, int, int) {
	rangeH := r.Header.Get("Range")
	rangeUnit := r.Header.Get("Range-Unit")
	if rangeH == "" {
		return items, false, true, 0, 0
	}

	var spec string
	if strings.HasPrefix(rangeH, "items=") {
		spec = strings.TrimPrefix(rangeH, "items=")
	} else if rangeUnit == "items" {
		spec = rangeH
	} else {
		return items, false, true, 0, 0
	}

	parts := strings.Split(spec, "-")
	if len(parts) != 2 {
		return items, false, true, 0, 0
	}

	start, err1 := strconv.Atoi(parts[0])
	end, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || start < 0 || end < start {
		return items, false, true, 0, 0
	}

	if totalCount == 0 || start >= totalCount {
		return nil, true, false, start, end
	}

	actualEnd := end
	if actualEnd >= len(items) {
		actualEnd = len(items) - 1
	}

	sliced := items[start : actualEnd+1]
	return sliced, true, true, start, actualEnd
}
