package runtime

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"

	"github.com/mockctl-hq/mockctl/internal/spec"
)

// CheckContains validates array elements against contains, minContains, and maxContains constraints.
func CheckContains(w http.ResponseWriter, payload any, contains map[string]*spec.ContainsConstraint, rootContains *spec.ContainsConstraint) bool {
	if rootContains != nil {
		if sl, ok := payload.([]any); ok {
			if !validateArrayContains(w, sl, rootContains, "root") {
				return false
			}
		}
	}

	if len(contains) == 0 {
		return true
	}

	obj, ok := payload.(map[string]any)
	if !ok {
		return true
	}

	for propName, constraint := range contains {
		val, exists := obj[propName]
		if !exists || val == nil {
			continue
		}
		sl, ok := val.([]any)
		if !ok {
			continue
		}
		if !validateArrayContains(w, sl, constraint, propName) {
			return false
		}
	}
	return true
}

func validateArrayContains(w http.ResponseWriter, items []any, c *spec.ContainsConstraint, field string) bool {
	if c == nil {
		return true
	}

	var rx *regexp.Regexp
	if c.Pattern != "" {
		if r, err := regexp.Compile(c.Pattern); err == nil {
			rx = r
		}
	}

	matchCount := 0
	for _, item := range items {
		if matchesContainsItem(item, c, rx) {
			matchCount++
		}
	}

	minC := 1
	if c.MinContains != nil {
		minC = *c.MinContains
	}

	if matchCount < minC {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error":   "CONTAINS_VALIDATION_FAILED",
			"field":   field,
			"message": fmt.Sprintf("Array %q contains %d matching elements, expected at least %d", field, matchCount, minC),
		})
		return false
	}

	if c.MaxContains != nil && matchCount > *c.MaxContains {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error":   "CONTAINS_VALIDATION_FAILED",
			"field":   field,
			"message": fmt.Sprintf("Array %q contains %d matching elements, expected at most %d", field, matchCount, *c.MaxContains),
		})
		return false
	}

	return true
}

func matchesContainsItem(item any, c *spec.ContainsConstraint, rx *regexp.Regexp) bool {
	if c.Const != nil {
		if fmt.Sprintf("%v", item) == fmt.Sprintf("%v", c.Const) {
			return true
		}
	}
	if rx != nil {
		if rx.MatchString(fmt.Sprintf("%v", item)) {
			return true
		}
	}
	if c.Type != "" {
		switch c.Type {
		case "string":
			if _, ok := item.(string); ok {
				return true
			}
		case "integer", "number":
			if f, ok := containsFloat(item); ok {
				if c.Minimum != nil && f < *c.Minimum {
					return false
				}
				if c.Maximum != nil && f > *c.Maximum {
					return false
				}
				return true
			}
		case "boolean":
			if _, ok := item.(bool); ok {
				return true
			}
		case "object":
			if m, ok := item.(map[string]any); ok {
				for _, req := range c.Required {
					if _, has := m[req]; !has {
						return false
					}
				}
				return true
			}
		}
	}
	return false
}

func containsFloat(item any) (float64, bool) {
	switch n := item.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}
