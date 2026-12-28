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

// docMatchesID reports whether a specific stored doc (under key) matches id
// by key, id field, identifier fields, or numeric coercion — the same
// criteria MatchEntityKey uses, scoped to one doc.
func docMatchesID(key string, d map[string]any, id string) bool {
	if key == id || fmt.Sprint(d["id"]) == id {
		return true
	}
	for k, v := range d {
		if isIdentifierField(k) && fmt.Sprint(v) == id {
			return true
		}
	}
	if numVal, err := strconv.ParseFloat(id, 64); err == nil {
		for k, v := range d {
			if !isIdentifierField(k) {
				continue
			}
			switch num := v.(type) {
			case float64:
				if num == numVal {
					return true
				}
			case int:
				if float64(num) == numVal {
					return true
				}
			case int64:
				if float64(num) == numVal {
					return true
				}
			case string:
				if vNum, err := strconv.ParseFloat(num, 64); err == nil && vNum == numVal {
					return true
				}
			}
		}
	}
	return false
}

// ResolveUpdateKey picks the store key an Update/Patch should target.
//
// A caller commonly resolves a doc via an alternate identifier (e.g. path
// param "10" matching deptId=10 on several duplicate docs), edits that exact
// doc, then writes it back with the same path id. Plain MatchEntityKey on
// the write can then resolve to a *different* duplicate (map iteration
// order), producing a spurious primary-key collision. When the payload's
// own id identifies a doc that also matches the path id, prefer that doc so
// Get→Update round-trips stay consistent. Genuine renames (payload id not
// present in the store) and genuine collisions (payload id belongs to a doc
// that does not match the path id) keep their existing behavior.
func ResolveUpdateKey(coll map[string]map[string]any, id string, payloadID string) (string, bool) {
	actualKey, exists := MatchEntityKey(coll, id)
	if payloadID == "" || payloadID == id {
		return actualKey, exists
	}
	if byIDKey, ok := MatchEntityKey(coll, payloadID); ok {
		if doc := coll[byIDKey]; doc != nil && docMatchesID(byIDKey, doc, id) {
			return byIDKey, true
		}
	}
	return actualKey, exists
}
