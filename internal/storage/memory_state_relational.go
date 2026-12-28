package storage

import (
	"fmt"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

func matchFK(doc map[string]any, fkCamel, fkSnake, id, actualKey string) (string, bool) {
	for _, field := range []string{fkCamel, fkSnake} {
		if fkVal, ok := doc[field]; ok && fkVal != nil {
			s := fmt.Sprintf("%v", fkVal)
			if s == id || s == actualKey {
				return field, true
			}
		}
	}
	return "", false
}

const MaxCascadeDepth = 8

// SetMaxCascadeDepth delegates to shared.SetMaxCascadeDepth.
func SetMaxCascadeDepth(d int) { shared.SetMaxCascadeDepth(d) }

// GetMaxCascadeDepth delegates to shared.GetMaxCascadeDepth.
func GetMaxCascadeDepth() int { return shared.GetMaxCascadeDepth() }

func cloneRelationalStore(store map[string]map[string]map[string]any) map[string]map[string]map[string]any {
	snap := make(map[string]map[string]map[string]any, len(store))
	for coll, docs := range store {
		copiedDocs := make(map[string]map[string]any, len(docs))
		for id, doc := range docs {
			copiedDocs[id] = DeepCloneDoc(doc)
		}
		snap[coll] = copiedDocs
	}
	return snap
}

func restoreRelationalStore(store, snap map[string]map[string]map[string]any) {
	for k := range store {
		delete(store, k)
	}
	for k, v := range snap {
		store[k] = v
	}
}

func handleRelationalDelete(store map[string]map[string]map[string]any, cKey, actualKey, collection, id, policy string) error {
	snap := cloneRelationalStore(store)
	if err := cascadeDeleteRecursive(store, cKey, actualKey, collection, id, policy, 0, make(map[string]bool)); err != nil {
		restoreRelationalStore(store, snap)
		return err
	}
	return nil
}

func cascadeDeleteRecursive(store map[string]map[string]map[string]any, cKey, actualKey, collection, id, policy string, depth int, visited map[string]bool) error {
	maxD := GetMaxCascadeDepth()
	if depth > maxD {
		return &shared.CascadeCycleError{Target: cKey + ":" + actualKey, Depth: depth, MaxDepth: maxD}
	}
	visitKey := cKey + ":" + actualKey
	if visited[visitKey] {
		return &shared.CascadeCycleError{Target: visitKey, Depth: depth, MaxDepth: maxD}
	}
	visited[visitKey] = true

	prefix := cKey + "/" + actualKey + "/"
	singular := strings.TrimSuffix(collection, "s")
	fkField := singular + "Id"
	fkSnake := strings.ToLower(singular) + "_id"

	if policy == "restrict" {
		for c, docs := range store {
			if strings.HasPrefix(c, prefix) && len(docs) > 0 {
				return &shared.RelationalConflictError{Collection: c, Count: len(docs)}
			}
		}
		for c, docs := range store {
			if c == cKey {
				continue
			}
			count := 0
			for _, doc := range docs {
				if _, ok := matchFK(doc, fkField, fkSnake, id, actualKey); ok {
					count++
				}
			}
			if count > 0 {
				return &shared.RelationalConflictError{Collection: c, Count: count}
			}
		}
	}

	delete(store[cKey], actualKey)

	if policy == "set-null" {
		now := time.Now().UTC().Format(time.RFC3339)
		for _, docs := range store {
			for _, doc := range docs {
				if matchedField, ok := matchFK(doc, fkField, fkSnake, id, actualKey); ok {
					doc[matchedField] = nil
					doc["updatedAt"] = now
					if _, hasSnake := doc["updated_at"]; hasSnake {
						doc["updated_at"] = now
					}
				}
			}
		}
		return nil
	}

	// Default / cascade deletion: remove sub-resource collections and cascade flat child records referencing parent FK
	for c := range store {
		if strings.HasPrefix(c, prefix) {
			delete(store, c)
		}
	}
	for childColl, docs := range store {
		if childColl == cKey {
			continue
		}
		var childIDs []string
		for childID, doc := range docs {
			if _, ok := matchFK(doc, fkField, fkSnake, id, actualKey); ok {
				childIDs = append(childIDs, childID)
			}
		}
		for _, cid := range childIDs {
			baseChild := childColl
			if idx := strings.LastIndex(baseChild, "/"); idx != -1 {
				baseChild = baseChild[idx+1:]
			}
			if err := cascadeDeleteRecursive(store, childColl, cid, baseChild, cid, policy, depth+1, visited); err != nil {
				return err
			}
		}
	}
	return nil
}

func handleRelationalUpdate(store map[string]map[string]map[string]any, cKey, oldID, newID, collection, policy string, updatedDoc map[string]any) error {
	snap := cloneRelationalStore(store)
	if err := cascadeUpdateRecursive(store, cKey, oldID, newID, collection, policy, updatedDoc, 0, make(map[string]bool)); err != nil {
		restoreRelationalStore(store, snap)
		return err
	}
	return nil
}

func cascadeUpdateRecursive(store map[string]map[string]map[string]any, cKey, oldID, newID, collection, policy string, updatedDoc map[string]any, depth int, visited map[string]bool) error {
	maxD := GetMaxCascadeDepth()
	if depth > maxD {
		return &shared.CascadeCycleError{Target: cKey + ":" + oldID, Depth: depth, MaxDepth: maxD}
	}
	visitKey := cKey + ":" + oldID
	if visited[visitKey] {
		return &shared.CascadeCycleError{Target: visitKey, Depth: depth, MaxDepth: maxD}
	}
	visited[visitKey] = true

	prefixOld := cKey + "/" + oldID + "/"
	prefixNew := cKey + "/" + newID + "/"
	singular := strings.TrimSuffix(collection, "s")
	fkField := singular + "Id"
	fkSnake := strings.ToLower(singular) + "_id"

	if policy == "" || policy == "restrict" {
		for _, docs := range store {
			for _, doc := range docs {
				if _, ok := matchFK(doc, fkField, fkSnake, oldID, oldID); ok {
					return fmt.Errorf("%w: cannot update primary key: dependent child records exist with onUpdate: restrict", shared.ErrConflict)
				}
			}
		}
		for c, docs := range store {
			if strings.HasPrefix(c, prefixOld) && len(docs) > 0 {
				return fmt.Errorf("%w: cannot update primary key: dependent child sub-resources exist with onUpdate: restrict", shared.ErrConflict)
			}
		}
	}

	delete(store[cKey], oldID)
	updatedDoc["id"] = newID
	store[cKey][newID] = updatedDoc

	if policy == "cascade" {
		for _, docs := range store {
			for _, doc := range docs {
				if matchedField, ok := matchFK(doc, fkField, fkSnake, oldID, oldID); ok {
					doc[matchedField] = newID
				}
			}
		}
		for c, docs := range store {
			if strings.HasPrefix(c, prefixOld) {
				subName := strings.TrimPrefix(c, prefixOld)
				delete(store, c)
				newPrefix := prefixNew + subName
				store[newPrefix] = docs
				for cid, cdoc := range docs {
					if cdoc != nil {
						if err := cascadeUpdateRecursive(store, newPrefix, cid, cid, subName, policy, cdoc, depth+1, visited); err != nil {
							return err
						}
					}
				}
			}
		}
	} else if policy == "set-null" {
		for _, docs := range store {
			for _, doc := range docs {
				if matchedField, ok := matchFK(doc, fkField, fkSnake, oldID, oldID); ok {
					doc[matchedField] = nil
				}
			}
		}
	}

	return nil
}
