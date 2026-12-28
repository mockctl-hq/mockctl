package runtime

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

func lookupNestedField(doc map[string]any, path string) (any, bool) {
	var cur any = doc
	for _, part := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = m[part]; !ok {
			return nil, false
		}
	}
	return cur, true
}

func compareValues(val any, op, target string) bool {
	if slice, ok := val.([]any); ok {
		for _, item := range slice {
			if compareSingleValue(item, op, target) {
				return true
			}
		}
		return false
	}
	return compareSingleValue(val, op, target)
}

func compareSingleValue(val any, op, target string) bool {
	switch op {
	case "in":
		return matchAnyDelimited(val, target)
	case "contains":
		return strings.Contains(strings.ToLower(fmt.Sprintf("%v", val)), strings.ToLower(target))
	case "ne":
		return !strings.EqualFold(fmt.Sprintf("%v", val), target)
	case "gt", "gte", "lt", "lte":
		fVal, err1 := strconv.ParseFloat(fmt.Sprintf("%v", val), 64)
		fTarget, err2 := strconv.ParseFloat(target, 64)
		if err1 == nil && err2 == nil {
			switch op {
			case "gt":
				return fVal > fTarget
			case "gte":
				return fVal >= fTarget
			case "lt":
				return fVal < fTarget
			case "lte":
				return fVal <= fTarget
			}
		}
		tVal, tErr1 := parseTimeComparable(fmt.Sprintf("%v", val))
		tTarget, tErr2 := parseTimeComparable(target)
		if tErr1 == nil && tErr2 == nil {
			switch op {
			case "gt":
				return tVal.After(tTarget)
			case "gte":
				return tVal.After(tTarget) || tVal.Equal(tTarget)
			case "lt":
				return tVal.Before(tTarget)
			case "lte":
				return tVal.Before(tTarget) || tVal.Equal(tTarget)
			}
		}
		return false
	default: // eq
		if b, ok := val.(bool); ok {
			if target == "" || strings.EqualFold(target, "true") || target == "1" || strings.EqualFold(target, "yes") {
				return b
			}
			if strings.EqualFold(target, "false") || target == "0" || strings.EqualFold(target, "no") {
				return !b
			}
		}
		if strings.EqualFold(fmt.Sprintf("%v", val), target) {
			return true
		}
		if strings.Contains(target, "|") || strings.Contains(target, ",") || strings.Contains(target, " ") {
			return matchAnyDelimited(val, target)
		}
		return false
	}
}

func parseTimeComparable(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339, s)
}

func matchAnyDelimited(val any, target string) bool {
	strVal := fmt.Sprintf("%v", val)
	delim := ","
	if strings.Contains(target, "|") {
		delim = "|"
	} else if strings.Contains(target, " ") {
		delim = " "
	}
	parts := strings.Split(target, delim)
	if len(parts) > 1000 {
		parts = parts[:1000]
	}
	for _, c := range parts {
		if strings.EqualFold(strings.TrimSpace(c), strVal) {
			return true
		}
	}
	return false
}

func flattenDocText(doc map[string]any) string {
	var sb strings.Builder
	for _, v := range doc {
		if m, ok := v.(map[string]any); ok {
			sb.WriteString(" " + flattenDocText(m))
		} else {
			sb.WriteString(fmt.Sprintf(" %v", v))
		}
	}
	return sb.String()
}
