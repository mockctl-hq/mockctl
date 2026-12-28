package storage

import (
	"context"
	"fmt"
	"strings"
)

// RegisterIndex registers a property as indexed for a collection (RFC 6.294).
func (m *MemoryStateStore) RegisterIndex(collection, field string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	c := strings.TrimPrefix(collection, "/")
	if m.indexes == nil {
		m.indexes = make(map[string]map[string]map[string][]string)
		m.indexedFields = make(map[string]map[string]bool)
	}
	if m.indexedFields[c] == nil {
		m.indexedFields[c] = make(map[string]bool)
	}
	m.indexedFields[c][field] = true

	if m.indexes[c] == nil {
		m.indexes[c] = make(map[string]map[string][]string)
	}
	m.indexes[c][field] = make(map[string][]string)

	// Rebuild index from existing docs
	for storeKey, docs := range m.store {
		if storeKey == c || strings.HasSuffix(storeKey, "/"+c) || strings.HasSuffix(c, "/"+storeKey) {
			for id, doc := range docs {
				if val, exists := doc[field]; exists && val != nil {
					valStr := fmt.Sprint(val)
					m.indexes[c][field][valStr] = append(m.indexes[c][field][valStr], id)
				}
			}
		}
	}
}

func (m *MemoryStateStore) rebuildAllIndexesLocked() {
	if len(m.indexedFields) == 0 {
		return
	}
	m.indexes = make(map[string]map[string]map[string][]string, len(m.indexedFields))
	for c, fields := range m.indexedFields {
		m.indexes[c] = make(map[string]map[string][]string, len(fields))
		for field := range fields {
			m.indexes[c][field] = make(map[string][]string)
			for storeKey, docs := range m.store {
				if storeKey == c || strings.HasSuffix(storeKey, "/"+c) || strings.HasSuffix(c, "/"+storeKey) {
					for id, doc := range docs {
						if val, exists := doc[field]; exists && val != nil {
							valStr := fmt.Sprint(val)
							m.indexes[c][field][valStr] = append(m.indexes[c][field][valStr], id)
						}
					}
				}
			}
		}
	}
}

// IsIndexedField checks if a field is indexed in a collection.
func (m *MemoryStateStore) IsIndexedField(collection, field string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	c := strings.TrimPrefix(collection, "/")
	if m.indexedFields == nil {
		return false
	}
	if m.indexedFields[c] != nil && m.indexedFields[c][field] {
		return true
	}
	for k, fields := range m.indexedFields {
		if (strings.HasSuffix(k, "/"+c) || strings.HasSuffix(c, "/"+k)) && fields[field] {
			return true
		}
	}
	return false
}

// FindByIndex retrieves matching documents using the secondary index in O(1).
// Returns (records, hit).
func (m *MemoryStateStore) FindByIndex(ctx context.Context, collection, field, value string) ([]map[string]any, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	c := strings.TrimPrefix(collection, "/")
	idxMap := m.indexes[c]
	if idxMap == nil {
		for k, v := range m.indexes {
			if strings.HasSuffix(k, "/"+c) || strings.HasSuffix(c, "/"+k) {
				idxMap = v
				c = k
				break
			}
		}
	}
	if idxMap == nil || idxMap[field] == nil {
		return nil, false
	}

	ids, exists := idxMap[field][value]
	if !exists {
		return []map[string]any{}, true
	}

	docs := m.store[c]
	if docs == nil {
		for k, d := range m.store {
			if strings.HasSuffix(k, "/"+c) || strings.HasSuffix(c, "/"+k) || k == c {
				docs = d
				break
			}
		}
	}
	if docs == nil {
		return []map[string]any{}, true
	}

	results := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		if doc, ok := docs[id]; ok {
			cloned := make(map[string]any, len(doc))
			for k, v := range doc {
				cloned[k] = v
			}
			results = append(results, cloned)
		}
	}
	return results, true
}

func (m *MemoryStateStore) indexOnInsert(c string, id string, payload map[string]any) {
	if m.indexedFields == nil || payload == nil {
		return
	}
	for k, fields := range m.indexedFields {
		if k == c || strings.HasSuffix(c, "/"+k) || strings.HasSuffix(k, "/"+c) {
			for field := range fields {
				if val, exists := payload[field]; exists && val != nil {
					valStr := fmt.Sprint(val)
					if m.indexes[k] == nil {
						m.indexes[k] = make(map[string]map[string][]string)
					}
					if m.indexes[k][field] == nil {
						m.indexes[k][field] = make(map[string][]string)
					}
					m.indexes[k][field][valStr] = append(m.indexes[k][field][valStr], id)
				}
			}
		}
	}
}

func (m *MemoryStateStore) indexOnDelete(c string, id string, doc map[string]any) {
	if m.indexes == nil || doc == nil {
		return
	}
	for k, idxMap := range m.indexes {
		if k == c || strings.HasSuffix(c, "/"+k) || strings.HasSuffix(k, "/"+c) {
			for field, valMap := range idxMap {
				if val, exists := doc[field]; exists && val != nil {
					valStr := fmt.Sprint(val)
					ids := valMap[valStr]
					var newIDs []string
					for _, curID := range ids {
						if curID != id {
							newIDs = append(newIDs, curID)
						}
					}
					if len(newIDs) > 0 {
						valMap[valStr] = newIDs
					} else {
						delete(valMap, valStr)
					}
				}
			}
		}
	}
}

func (m *MemoryStateStore) indexOnUpdate(c string, id string, oldDoc, newDoc map[string]any) {
	m.indexOnDelete(c, id, oldDoc)
	m.indexOnInsert(c, id, newDoc)
}
