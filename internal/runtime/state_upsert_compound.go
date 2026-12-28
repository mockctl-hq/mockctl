package runtime

import (
	"errors"
	"fmt"
)

var (
	// ErrCascadeCycle is returned when circular cascade or excessive depth is detected.
	ErrCascadeCycle = errors.New("RELATIONAL_CASCADE_CYCLE_DETECTED")
	// ErrCompoundUnique is returned when multi-field uniqueness is violated.
	ErrCompoundUnique = errors.New("COMPOUND_UNIQUE_CONSTRAINT_VIOLATION")
)

// FindExistingByField locates an existing entity matching a specific field value.
func FindExistingByField(coll map[string]map[string]any, field string, val any) (string, map[string]any, bool) {
	if coll == nil || field == "" || val == nil {
		return "", nil, false
	}
	targetStr := fmt.Sprint(val)
	for id, doc := range coll {
		if fmt.Sprint(doc[field]) == targetStr {
			return id, doc, true
		}
	}
	return "", nil, false
}

// CheckCompoundUniqueness verifies that payload does not violate declared multi-field tuples.
func CheckCompoundUniqueness(coll map[string]map[string]any, currentID string, payload map[string]any, tuples [][]string) ([]string, map[string]any, bool) {
	if coll == nil || len(tuples) == 0 {
		return nil, nil, false
	}

	for _, tuple := range tuples {
		if len(tuple) == 0 {
			continue
		}
		// Check if payload contains all fields in tuple
		allPresent := true
		for _, f := range tuple {
			if _, ok := payload[f]; !ok {
				allPresent = false
				break
			}
		}
		if !allPresent {
			continue
		}

		// Verify against existing docs
		for id, doc := range coll {
			if id == currentID {
				continue
			}
			matchesAll := true
			for _, f := range tuple {
				if fmt.Sprint(doc[f]) != fmt.Sprint(payload[f]) {
					matchesAll = false
					break
				}
			}
			if matchesAll {
				conflictVals := make(map[string]any, len(tuple))
				for _, f := range tuple {
					conflictVals[f] = payload[f]
				}
				return tuple, conflictVals, true
			}
		}
	}

	return nil, nil, false
}

// VerifyCascadeSafety guards against infinite cascade loops or deep hierarchies.
func VerifyCascadeSafety(visited map[string]bool, collection, id string, depth, maxDepth int) error {
	if maxDepth <= 0 {
		maxDepth = 8
	}
	if depth > maxDepth {
		return fmt.Errorf("%w: depth %d exceeded limit (%d) on %s/%s", ErrCascadeCycle, depth, maxDepth, collection, id)
	}

	key := collection + ":" + id
	if visited[key] {
		return fmt.Errorf("%w: circular dependency detected on %s/%s", ErrCascadeCycle, collection, id)
	}
	visited[key] = true
	return nil
}
