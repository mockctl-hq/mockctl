package storage

import (
	"fmt"
	"strconv"
	"strings"
)

// isIdentifierField reports whether a property name conventionally identifies
// an entity (id, userId, orderNumber, invoice_code, sku, ...).
func isIdentifierField(name string) bool {
	lk := strings.ToLower(name)
	return lk == "id" || lk == "slug" || lk == "code" ||
		strings.HasSuffix(lk, "id") ||
		strings.HasSuffix(lk, "key") ||
		strings.HasSuffix(lk, "number") ||
		strings.HasSuffix(lk, "code") ||
		strings.HasSuffix(lk, "uuid")
}

// MatchEntityKey attempts exact string lookup first, followed by loose string
// representation matching and numeric equality coercion.
func MatchEntityKey(coll map[string]map[string]any, id string) (string, bool) {
	if coll == nil {
		return "", false
	}
	if _, exists := coll[id]; exists {
		return id, true
	}
	// 1. Exact string representation check across entity IDs
	for key, d := range coll {
		if key == id || fmt.Sprint(d["id"]) == id {
			return key, true
		}
		for k, v := range d {
			if isIdentifierField(k) && fmt.Sprint(v) == id {
				return key, true
			}
		}
	}
	// 2. Numeric equality comparison
	if numVal, err := strconv.ParseFloat(id, 64); err == nil {
		for key, d := range coll {
			for k, v := range d {
				if !isIdentifierField(k) {
					continue
				}
				switch num := v.(type) {
				case float64:
					if num == numVal {
						return key, true
					}
				case int:
					if float64(num) == numVal {
						return key, true
					}
				case int64:
					if float64(num) == numVal {
						return key, true
					}
				case string:
					if vNum, err := strconv.ParseFloat(num, 64); err == nil && vNum == numVal {
						return key, true
					}
				}
			}
		}
	}
	return "", false
}
