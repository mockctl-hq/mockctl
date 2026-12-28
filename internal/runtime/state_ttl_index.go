package runtime

import (
	"strconv"
	"time"
)

// ParseTTL parses TTL string or number into time.Duration.
func ParseTTL(v any) (time.Duration, bool) {
	if v == nil {
		return 0, false
	}
	switch val := v.(type) {
	case time.Duration:
		return val, true
	case string:
		if d, err := time.ParseDuration(val); err == nil {
			return d, true
		}
		if s, err := strconv.Atoi(val); err == nil {
			return time.Duration(s) * time.Second, true
		}
	case int:
		return time.Duration(val) * time.Second, true
	case float64:
		return time.Duration(val) * time.Second, true
	}
	return 0, false
}

// IsExpired checks if a record has exceeded its expiration timestamp.
func IsExpired(doc map[string]any) bool {
	if doc == nil {
		return false
	}
	expVal, ok := doc["_expiresAt"]
	if !ok {
		return false
	}
	switch exp := expVal.(type) {
	case time.Time:
		return time.Now().After(exp)
	case string:
		if t, err := time.Parse(time.RFC3339Nano, exp); err == nil {
			return time.Now().After(t)
		}
		if t, err := time.Parse(time.RFC3339, exp); err == nil {
			return time.Now().After(t)
		}
	}
	return false
}

// FilterExpired removes expired records from a slice.
func FilterExpired(docs []map[string]any) []map[string]any {
	var active []map[string]any
	for _, doc := range docs {
		if !IsExpired(doc) {
			active = append(active, doc)
		}
	}
	return active
}
