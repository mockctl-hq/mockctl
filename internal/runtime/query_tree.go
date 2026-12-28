package runtime

import (
	"fmt"
	"net/url"
	"strconv"
	"sync/atomic"
)

var configuredMaxTreeDepth atomic.Int64

// SetMaxTreeDepth configures the default hierarchical ?_format=tree nesting ceiling.
func SetMaxTreeDepth(d int) {
	if d > 0 {
		configuredMaxTreeDepth.Store(int64(d))
	}
}

// GetMaxTreeDepth returns the effective hierarchical tree depth ceiling (default 10).
func GetMaxTreeDepth() int {
	if d := configuredMaxTreeDepth.Load(); d > 0 {
		return int(d)
	}
	return 10
}

// BuildHierarchicalTree converts flat entities into nested trees with children.
func BuildHierarchicalTree(items []map[string]any, query url.Values) []map[string]any {
	if len(items) == 0 {
		return []map[string]any{}
	}

	parentKey := query.Get("_parent_key")
	if parentKey == "" {
		parentKey = "parentId"
	}

	limit := GetMaxTreeDepth()
	maxDepth := limit
	if dStr := query.Get("_depth"); dStr != "" {
		if d, err := strconv.Atoi(dStr); err == nil && d > 0 {
			if d > limit {
				d = limit
			}
			maxDepth = d
		}
	}

	// Deep clone items to avoid mutating originals
	cloned := make([]map[string]any, len(items))
	for i, item := range items {
		node := make(map[string]any, len(item)+1)
		for k, v := range item {
			node[k] = v
		}
		cloned[i] = node
	}

	// Group children by parent ID
	childrenMap := make(map[string][]map[string]any)
	var roots []map[string]any

	for _, item := range cloned {
		pVal := getParentVal(item, parentKey)
		if pVal == "" || pVal == "0" || pVal == "<nil>" {
			roots = append(roots, item)
		} else {
			childrenMap[pVal] = append(childrenMap[pVal], item)
		}
	}

	// Recursive assembly with cycle detection
	for _, root := range roots {
		visited := make(map[string]bool)
		attachChildren(root, childrenMap, visited, 1, maxDepth)
	}

	if len(roots) == 0 && len(cloned) > 0 {
		// If no root has nil parent, treat all as roots bounded
		for _, item := range cloned {
			visited := make(map[string]bool)
			attachChildren(item, childrenMap, visited, 1, maxDepth)
		}
		return cloned
	}

	return roots
}

func getParentVal(item map[string]any, parentKey string) string {
	if val, ok := item[parentKey]; ok && val != nil {
		return fmt.Sprint(val)
	}
	if parentKey == "parentId" {
		if val, ok := item["parent_id"]; ok && val != nil {
			return fmt.Sprint(val)
		}
		if val, ok := item["parent"]; ok && val != nil {
			return fmt.Sprint(val)
		}
	}
	return ""
}

func attachChildren(parent map[string]any, childrenMap map[string][]map[string]any, visited map[string]bool, depth, maxDepth int) {
	id := fmt.Sprint(parent["id"])
	if id == "" || visited[id] || depth >= maxDepth {
		return
	}
	visited[id] = true

	children := childrenMap[id]
	if len(children) == 0 {
		return
	}

	var childNodes []map[string]any
	for _, child := range children {
		childID := fmt.Sprint(child["id"])
		if visited[childID] {
			continue // Skip cycle
		}
		// Fork visited set for branches
		branchVisited := make(map[string]bool, len(visited))
		for k, v := range visited {
			branchVisited[k] = v
		}
		attachChildren(child, childrenMap, branchVisited, depth+1, maxDepth)
		childNodes = append(childNodes, child)
	}

	parent["children"] = childNodes
}
