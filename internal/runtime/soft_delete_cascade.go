package runtime

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

// CascadeSoftDelete recursively marks parent and dependent child entities as soft-deleted (RFC 6.278, 6.300).
func CascadeSoftDelete(ctx context.Context, state shared.StateStore, collection, id string, record map[string]any, cascade bool) error {
	now := time.Now().UTC().Format(time.RFC3339)
	record["deletedAt"] = now

	if !cascade {
		return state.Update(ctx, collection, id, record)
	}

	batchID := uuid.New().String()
	record["cascadeBatchId"] = batchID

	collsProvider, ok := state.(interface{ Collections() []string })
	if !ok {
		return state.Update(ctx, collection, id, record)
	}

	visited := map[string]bool{collection + ":" + id: true}
	cascadeSoftDeleteRec(ctx, state, collsProvider, collection, id, batchID, now, visited, 0, shared.GetMaxCascadeDepth())
	return state.Update(ctx, collection, id, record)
}

func cascadeSoftDeleteRec(ctx context.Context, state shared.StateStore, collsProvider interface{ Collections() []string }, collection, id, batchID, now string, visited map[string]bool, depth, maxDepth int) {
	if depth >= maxDepth {
		return
	}
	singular := strings.TrimSuffix(collection, "s")
	fkCandidates := []string{singular + "Id", singular + "_id", collection + "_id", "deptId", "departmentId"}

	for _, childColl := range collsProvider.Collections() {
		if childColl == collection {
			continue
		}
		isSubresource := strings.HasPrefix(childColl, collection+"/"+id+"/")
		items, err := state.List(ctx, childColl)
		if err != nil {
			continue
		}
		for _, item := range items {
			matches := isSubresource
			if !matches {
				for _, fk := range fkCandidates {
					if val, exists := item[fk]; exists && fmt.Sprint(val) == id {
						matches = true
						break
					}
				}
			}
			if !matches {
				continue
			}
			childID := extractItemID(item)
			if childID == "" {
				continue
			}
			visitKey := childColl + ":" + childID
			if visited[visitKey] {
				continue
			}
			visited[visitKey] = true
			item["deletedAt"] = now
			item["cascadeBatchId"] = batchID
			_ = state.Update(ctx, childColl, childID, item)
			cascadeSoftDeleteRec(ctx, state, collsProvider, childColl, childID, batchID, now, visited, depth+1, maxDepth)
		}
	}
}

// CascadeRestore un-deletes parent and any cascading soft-deleted children matching cascadeBatchId (RFC 6.278).
func CascadeRestore(ctx context.Context, state shared.StateStore, collection, id string, cascade bool) (map[string]any, error) {
	record, err := state.Get(ctx, collection, id)
	if err != nil {
		if strings.Contains(collection, "/") {
			sub := collection[strings.LastIndex(collection, "/")+1:]
			if rec, e := state.Get(ctx, sub, id); e == nil {
				record = rec
				err = nil
				collection = sub
			}
		}
		if err != nil {
			return nil, err
		}
	}

	delete(record, "deletedAt")
	batchID, hasBatch := record["cascadeBatchId"].(string)
	delete(record, "cascadeBatchId")

	if err := state.Update(ctx, collection, id, record); err != nil {
		return nil, err
	}

	if !cascade || !hasBatch || batchID == "" {
		return record, nil
	}

	collsProvider, ok := state.(interface{ Collections() []string })
	if !ok {
		return record, nil
	}

	for _, childColl := range collsProvider.Collections() {
		items, err := state.List(ctx, childColl)
		if err != nil {
			continue
		}

		for _, item := range items {
			if bVal, exists := item["cascadeBatchId"]; exists && fmt.Sprint(bVal) == batchID {
				delete(item, "deletedAt")
				delete(item, "cascadeBatchId")
				childID := extractItemID(item)
				if childID != "" {
					_ = state.Update(ctx, childColl, childID, item)
				}
			}
		}
	}

	return record, nil
}

func extractItemID(item map[string]any) string {
	for _, k := range []string{"id", "productId", "orderId", "employeeId", "empId", "departmentId", "deptId", "userId"} {
		if v, ok := item[k]; ok && v != nil {
			return fmt.Sprint(v)
		}
	}
	return ""
}
