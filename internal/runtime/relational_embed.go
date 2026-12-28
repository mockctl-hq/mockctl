package runtime

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

// ApplyRelationalEmbedExpand handles ?_embed= and ?_expand= on single retrieved entity (RFC 6.226).
func ApplyRelationalEmbedExpand(ctx context.Context, state shared.StateStore, collection string, doc map[string]any, query url.Values) map[string]any {
	if doc == nil || state == nil {
		return doc
	}
	embedStr := query.Get("_embed")
	expandStr := query.Get("_expand")
	if embedStr == "" && expandStr == "" {
		return doc
	}

	result := cloneMap(doc)
	if embedStr != "" {
		for _, target := range strings.Split(embedStr, ",") {
			if t := strings.TrimSpace(target); t != "" {
				embedChildren(ctx, state, collection, result, t)
			}
		}
	}
	if expandStr != "" {
		for _, target := range strings.Split(expandStr, ",") {
			if t := strings.TrimSpace(target); t != "" {
				expandParent(ctx, state, collection, result, t)
			}
		}
	}
	return result
}

// ApplyRelationalEmbedExpandList handles ?_embed= and ?_expand= across entity slices (RFC 6.226).
func ApplyRelationalEmbedExpandList(ctx context.Context, state shared.StateStore, collection string, items []map[string]any, query url.Values) []map[string]any {
	if len(items) == 0 || state == nil {
		return items
	}
	if query.Get("_embed") == "" && query.Get("_expand") == "" {
		return items
	}
	res := make([]map[string]any, len(items))
	for i, item := range items {
		res[i] = ApplyRelationalEmbedExpand(ctx, state, collection, item, query)
	}
	return res
}

func embedChildren(ctx context.Context, state shared.StateStore, parentColl string, parentDoc map[string]any, childCollName string) {
	parentID := fmt.Sprint(parentDoc["id"])
	if parentID == "" || parentID == "<nil>" {
		return
	}

	childColl := resolveCollName(parentColl, childCollName)
	rawChildren, err := state.List(ctx, childColl)
	if err != nil || len(rawChildren) == 0 {
		parentDoc[childCollName] = []any{}
		return
	}

	fk := deriveSingular(parentColl) + "Id"
	var matched []any
	for _, child := range rawChildren {
		childFK := fmt.Sprint(child[fk])
		if childFK == "" || childFK == "<nil>" {
			childFK = fmt.Sprint(child["parentId"])
		}
		if childFK == parentID {
			matched = append(matched, child)
		}
	}
	if matched == nil {
		matched = []any{}
	}
	parentDoc[childCollName] = matched
}

func expandParent(ctx context.Context, state shared.StateStore, childColl string, childDoc map[string]any, parentName string) {
	singular := deriveSingular(parentName)
	fk := singular + "Id"
	parentID := fmt.Sprint(childDoc[fk])
	if parentID == "" || parentID == "<nil>" {
		parentID = fmt.Sprint(childDoc["parentId"])
	}
	if parentID == "" || parentID == "<nil>" {
		return
	}

	plural := parentName
	if !strings.HasSuffix(plural, "s") {
		plural = plural + "s"
	}
	parentColl := resolveCollName(childColl, plural)
	parent, err := state.Get(ctx, parentColl, parentID)
	if err != nil {
		return
	}
	childDoc[singular] = parent
}

func deriveSingular(name string) string {
	parts := strings.Split(strings.Trim(name, "/"), "/")
	last := parts[len(parts)-1]
	if strings.HasSuffix(last, "ies") {
		return strings.TrimSuffix(last, "ies") + "y"
	}
	return strings.TrimSuffix(last, "s")
}

func resolveCollName(baseColl, target string) string {
	if strings.Contains(baseColl, "/") {
		parts := strings.Split(baseColl, "/")
		parts[len(parts)-1] = target
		return strings.Join(parts, "/")
	}
	return target
}

func cloneMap(m map[string]any) map[string]any {
	cp := make(map[string]any, len(m))
	for k, v := range m {
		cp[k] = v
	}
	return cp
}
