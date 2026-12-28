package storage

import (
	"sort"
	"strings"
	"time"
)

// DeepCloneValue recursively clones nested JSON maps and slices to eliminate shared pointer races.
func DeepCloneValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		cp := make(map[string]any, len(val))
		for k, item := range val {
			cp[k] = DeepCloneValue(item)
		}
		return cp
	case []any:
		cp := make([]any, len(val))
		for i, item := range val {
			cp[i] = DeepCloneValue(item)
		}
		return cp
	case []map[string]any:
		cp := make([]map[string]any, len(val))
		for i, item := range val {
			cp[i] = DeepCloneDoc(item)
		}
		return cp
	default:
		return val
	}
}

// DeepCloneDoc returns a deep copy of a document map.
func DeepCloneDoc(doc map[string]any) map[string]any {
	if doc == nil {
		return nil
	}
	cp, _ := DeepCloneValue(doc).(map[string]any)
	return cp
}

// GetSnapshot returns a full snapshot of the memory store for the State Inspector overlay.
func (m *MemoryStateStore) GetSnapshot() map[string]map[string]map[string]any {
	m.mu.RLock()
	defer m.mu.RUnlock()

	snapshot := make(map[string]map[string]map[string]any, len(m.store))
	for coll, docs := range m.store {
		snapshot[coll] = make(map[string]map[string]any, len(docs))
		for id, doc := range docs {
			snapshot[coll][id] = DeepCloneDoc(doc)
		}
	}
	return snapshot
}

// ResetCollection clears documents in a single collection.
func (m *MemoryStateStore) ResetCollection(collection string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.store, collection)
}

// LoadSnapshot replaces the current in-memory store with snapshot data.
func (m *MemoryStateStore) LoadSnapshot(snapshot map[string]map[string]map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.store = make(map[string]map[string]map[string]any, len(snapshot))
	for coll, docs := range snapshot {
		m.store[coll] = make(map[string]map[string]any, len(docs))
		for id, doc := range docs {
			m.store[coll][id] = DeepCloneDoc(doc)
		}
	}
	m.rebuildAllIndexesLocked()
}

// Collections returns the sorted list of collection names.
func (m *MemoryStateStore) Collections() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	colls := make([]string, 0, len(m.store))
	for c := range m.store {
		colls = append(colls, c)
	}
	sort.Strings(colls)
	return colls
}

// deepMerge recursively merges src map into dst map per RFC 7396 (null removes property), bounded at depth 16.
func deepMerge(dst, src map[string]any) map[string]any {
	return deepMergeBounded(dst, src, 0)
}

func deepMergeBounded(dst, src map[string]any, depth int) map[string]any {
	out := make(map[string]any)
	for k, v := range dst {
		out[k] = v
	}

	for k, vSrc := range src {
		if vSrc == nil {
			delete(out, k)
			continue
		}
		if depth < 16 {
			if vDst, ok := out[k]; ok {
				mapDst, okDst := vDst.(map[string]any)
				mapSrc, okSrc := vSrc.(map[string]any)
				if okDst && okSrc {
					out[k] = deepMergeBounded(mapDst, mapSrc, depth+1)
					continue
				}
			}
		}
		out[k] = vSrc
	}
	return out
}

// MigrateCollection applies declarative schema migrations (rename, backfill, remove) to a collection.
func (m *MemoryStateStore) MigrateCollection(collection string, rename map[string]string, backfill map[string]any, remove []string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var targetDocs map[string]map[string]any
	for cName, docs := range m.store {
		if cName == collection || strings.TrimPrefix(cName, "/") == strings.TrimPrefix(collection, "/") || strings.HasSuffix(cName, "/"+strings.TrimPrefix(collection, "/")) {
			targetDocs = docs
			break
		}
	}

	if len(targetDocs) == 0 {
		return 0, nil
	}

	count := 0
	now := time.Now().UTC().Format(time.RFC3339)
	for _, doc := range targetDocs {
		for oldKey, newKey := range rename {
			if val, ok := doc[oldKey]; ok {
				doc[newKey] = val
				delete(doc, oldKey)
			}
		}
		for bfKey, bfVal := range backfill {
			if _, ok := doc[bfKey]; !ok {
				doc[bfKey] = bfVal
			}
		}
		for _, remKey := range remove {
			delete(doc, remKey)
		}
		doc["updatedAt"] = now
		count++
	}

	return count, nil
}
