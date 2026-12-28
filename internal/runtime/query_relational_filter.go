package runtime

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

// FilterByCrossCollectionChild filters parent collection entities by child relation presence & attributes (RFC 6.266).
func FilterByCrossCollectionChild(ctx context.Context, state shared.StateStore, parentColl string, parents []map[string]any, query url.Values, declaredFKs ...map[string]string) []map[string]any {
	childRel := query.Get("_has")
	if childRel == "" || state == nil || len(parents) == 0 {
		return parents
	}

	childColl := resolveCollName(parentColl, childRel)
	children, _ := state.List(ctx, childColl)
	if len(children) == 0 {
		if cs, ok := state.(interface{ Collections() []string }); ok {
			for _, c := range cs.Collections() {
				if strings.HasSuffix(c, "/"+childRel) || c == childRel {
					if sub, err := state.List(ctx, c); err == nil && len(sub) > 0 {
						// If child record does not have explicit foreign key, extract from collection path
						parts := strings.Split(strings.Trim(c, "/"), "/")
						for i, part := range parts {
							if part == childRel && i >= 2 {
								parentPathID := parts[i-1]
								for _, item := range sub {
									if item["parentId"] == nil && item["deptId"] == nil && item[deriveSingular(parentColl)+"Id"] == nil {
										item["parentId"] = parentPathID
									}
								}
							}
						}
						children = append(children, sub...)
					}
				}
			}
		}
	}
	if len(children) == 0 {
		return []map[string]any{}
	}

	// 1. Extract child filter criteria: <childRel>.<field>=<val>
	prefix := childRel + "."
	childFilters := make(map[string]string)
	for k := range query {
		if strings.HasPrefix(k, prefix) {
			childFilters[strings.TrimPrefix(k, prefix)] = query.Get(k)
		}
	}

	// 2. Identify candidate foreign keys (declared x-foreign-key + heuristic conventions)
	singular := deriveSingular(parentColl)
	fkCandidates := []string{singular + "Id", strings.ToLower(singular) + "_id", "deptId", "parentId"}
	if len(declaredFKs) > 0 && len(declaredFKs[0]) > 0 {
		for field, target := range declaredFKs[0] {
			baseTarget := strings.Split(target, ".")[0]
			if strings.EqualFold(baseTarget, parentColl) || strings.EqualFold(baseTarget, singular) {
				fkCandidates = append([]string{field}, fkCandidates...)
			}
		}
	}

	// 3. Filter children
	matchingParentIDs := make(map[string]bool)
	for _, child := range children {
		matched := true
		for prop, expected := range childFilters {
			field, op := parseFieldAndOp(prop)
			val, exists := getNestedField(child, field)
			if !exists || !compareValues(val, op, expected) {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}

		for _, fk := range fkCandidates {
			pid := fmt.Sprint(child[fk])
			if pid != "" && pid != "<nil>" {
				matchingParentIDs[pid] = true
				break
			}
		}
	}

	// 4. Filter parents
	var result []map[string]any
	candidateKeys := []string{"id", singular + "Id", strings.ToLower(singular) + "_id", "deptId", "parentId"}
	for _, p := range parents {
		matchedParent := false
		for _, ck := range candidateKeys {
			if val, ok := p[ck]; ok && val != nil {
				sval := fmt.Sprint(val)
				if sval != "" && sval != "<nil>" && matchingParentIDs[sval] {
					matchedParent = true
					break
				}
			}
		}
		if matchedParent {
			result = append(result, p)
		}
	}
	if result == nil {
		return []map[string]any{}
	}
	return result
}
