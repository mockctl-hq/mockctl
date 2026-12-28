package spec

import (
	"net/http"
	"strings"
)

// inheritLifecycleMetadata propagates resource-level lifecycle metadata to
// DELETE routes. DELETE operations usually declare neither a request body nor
// a response schema (204 No Content), so x-on-delete policies and the
// deletedAt-driven soft-delete flag declared on the entity schema would
// otherwise never reach the delete handler.
//
// Policies are resolved per path first (any sibling operation), then per
// collection ("/parents/{parentId}" falls back to "/parents"). An explicit
// value on the DELETE operation itself always wins. pathPolicies carries
// x-on-delete declared directly on an OpenAPI path item.
func inheritLifecycleMetadata(routes []RouteDef, pathPolicies map[string]string) []RouteDef {
	byPath := make(map[string]string)
	byCollection := make(map[string]string)
	softByPath := make(map[string]bool)
	softByCollection := make(map[string]bool)
	for _, r := range routes {
		key := collectionPath(r.Path)
		if r.DeletePolicy != "" {
			if _, ok := byPath[r.Path]; !ok {
				byPath[r.Path] = r.DeletePolicy
			}
			if _, ok := byCollection[key]; !ok {
				byCollection[key] = r.DeletePolicy
			}
		}
		if r.SoftDelete {
			softByPath[r.Path] = true
			softByCollection[key] = true
		}
	}
	for path, policy := range pathPolicies {
		if policy == "" {
			continue
		}
		if _, ok := byPath[path]; !ok {
			byPath[path] = policy
		}
	}

	for i := range routes {
		r := &routes[i]
		if !strings.EqualFold(r.Method, http.MethodDelete) {
			continue
		}
		if r.DeletePolicy == "" {
			if policy, ok := byPath[r.Path]; ok {
				r.DeletePolicy = policy
			} else if policy, ok := byCollection[collectionPath(r.Path)]; ok {
				r.DeletePolicy = policy
			}
		}
		if !r.SoftDelete {
			key := collectionPath(r.Path)
			r.SoftDelete = softByPath[r.Path] || softByCollection[key]
		}
	}
	return routes
}

// collectionPath strips a trailing path-parameter segment so item routes map
// back to their collection ("/parents/{parentId}" -> "/parents").
func collectionPath(path string) string {
	segments := strings.Split(strings.TrimSuffix(path, "/"), "/")
	if len(segments) == 0 {
		return path
	}
	last := segments[len(segments)-1]
	if strings.Contains(last, "{") {
		return strings.Join(segments[:len(segments)-1], "/")
	}
	return path
}
