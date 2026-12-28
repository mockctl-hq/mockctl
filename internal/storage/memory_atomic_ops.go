package storage

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

func checkUniquenessLocked(coll map[string]map[string]any, skipID string, payload map[string]any, uniqueFields []string, uniqueTuples [][]string) error {
	for _, uf := range uniqueFields {
		val, exists := payload[uf]
		if !exists || val == nil {
			continue
		}
		for existingID, doc := range coll {
			if existingID == skipID {
				continue
			}
			if eVal, ok := doc[uf]; ok && fmt.Sprint(eVal) == fmt.Sprint(val) {
				return fmt.Errorf("%w: unique constraint violation on field '%s' with value '%v'", shared.ErrConflict, uf, val)
			}
		}
	}
	for _, tuple := range uniqueTuples {
		if len(tuple) == 0 {
			continue
		}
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
		for existingID, doc := range coll {
			if existingID == skipID {
				continue
			}
			match := true
			for _, f := range tuple {
				if fmt.Sprint(doc[f]) != fmt.Sprint(payload[f]) {
					match = false
					break
				}
			}
			if match {
				vals := make(map[string]any, len(tuple))
				for _, f := range tuple {
					vals[f] = payload[f]
				}
				return &shared.CompoundUniqueError{Fields: tuple, Values: vals}
			}
		}
	}
	return nil
}

// ResetSession resets only records belonging to a specific session namespace without touching other tenants.
func (m *MemoryStateStore) ResetSession(sessID string, seed map[string]map[string]map[string]any) {
	if sessID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	prefix := "__sess:" + sessID + ":"
	for k := range m.store {
		if strings.HasPrefix(k, prefix) {
			delete(m.store, k)
		}
	}
	for coll, docs := range seed {
		if strings.HasPrefix(coll, "__sess:") {
			continue
		}
		target := prefix + coll
		m.store[target] = make(map[string]map[string]any, len(docs))
		for id, doc := range docs {
			m.store[target][id] = DeepCloneDoc(doc)
		}
	}
	m.rebuildAllIndexesLocked()
}

// InsertChecked atomically checks capacity, uniqueness constraints, and inserts payload under a single write lock.
func (m *MemoryStateStore) InsertChecked(ctx context.Context, collection, id string, payload map[string]any, uniqueFields []string, uniqueTuples [][]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	cKey := m.resolveCollection(ctx, collection)
	if m.store[cKey] == nil {
		m.store[cKey] = make(map[string]map[string]any)
	}
	limit := m.maxRecords
	if limit == 0 {
		limit = maxDocsPerCollection
	}
	if limit > 0 && len(m.store[cKey]) >= limit {
		return shared.ErrLimitReached
	}
	cloned := DeepCloneDoc(payload)
	if cloned == nil {
		cloned = make(map[string]any)
	}
	if id == "" {
		if pID, ok := cloned["id"].(string); ok && pID != "" {
			id = pID
		} else {
			id = uuid.NewString()
			cloned["id"] = id
		}
	} else {
		cloned["id"] = id
	}
	if _, exists := m.store[cKey][id]; exists {
		return shared.ErrAlreadyExists
	}
	if err := checkUniquenessLocked(m.store[cKey], "", cloned, uniqueFields, uniqueTuples); err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	cloned["createdAt"] = now
	cloned["updatedAt"] = now
	m.store[cKey][id] = cloned
	m.indexOnInsert(cKey, id, cloned)
	if payload != nil {
		payload["id"] = id
		payload["createdAt"] = now
		payload["updatedAt"] = now
	}
	return nil
}

// UpdateChecked atomically checks uniqueness constraints and updates/replaces a record under a single write lock.
func (m *MemoryStateStore) UpdateChecked(ctx context.Context, collection, id string, payload map[string]any, uniqueFields []string, uniqueTuples [][]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	cKey := m.resolveCollection(ctx, collection)
	coll, exists := m.store[cKey]
	if !exists {
		return shared.ErrNotFound
	}
	actualKey, exists := MatchEntityKey(coll, id)
	if !exists {
		return shared.ErrNotFound
	}
	cloned := DeepCloneDoc(payload)
	if cloned == nil {
		cloned = make(map[string]any)
	}
	if err := checkUniquenessLocked(coll, actualKey, cloned, uniqueFields, uniqueTuples); err != nil {
		return err
	}
	oldDoc := coll[actualKey]
	if oldDoc != nil {
		if createdAt, ok := oldDoc["createdAt"]; ok {
			cloned["createdAt"] = createdAt
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	cloned["updatedAt"] = now
	cloned["id"] = actualKey
	m.store[cKey][actualKey] = cloned
	m.indexOnUpdate(cKey, actualKey, oldDoc, cloned)
	if payload != nil {
		if cAt, ok := cloned["createdAt"]; ok {
			payload["createdAt"] = cAt
		}
		payload["updatedAt"] = now
		payload["id"] = actualKey
	}
	return nil
}

// UpsertByField atomically locates a record by natural key or inserts a new one under a single write lock.
func (m *MemoryStateStore) UpsertByField(ctx context.Context, collection, field, val string, payload map[string]any, uniqueFields []string, uniqueTuples [][]string, idGen func() string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	cKey := m.resolveCollection(ctx, collection)
	if m.store[cKey] == nil {
		m.store[cKey] = make(map[string]map[string]any)
	}
	coll := m.store[cKey]
	cloned := DeepCloneDoc(payload)
	if cloned == nil {
		cloned = make(map[string]any)
	}

	for existingID, doc := range coll {
		if fmt.Sprint(doc[field]) == val {
			merged := deepMerge(DeepCloneDoc(doc), cloned)
			if err := checkUniquenessLocked(coll, existingID, merged, uniqueFields, uniqueTuples); err != nil {
				return "", false, err
			}
			merged["id"] = existingID
			merged["updatedAt"] = time.Now().UTC().Format(time.RFC3339)
			coll[existingID] = merged
			m.indexOnUpdate(cKey, existingID, doc, merged)
			for k, v := range DeepCloneDoc(merged) {
				payload[k] = v
			}
			return existingID, true, nil
		}
	}

	limit := m.maxRecords
	if limit == 0 {
		limit = maxDocsPerCollection
	}
	if limit > 0 && len(coll) >= limit {
		return "", false, shared.ErrLimitReached
	}
	newID := ""
	if pID, ok := cloned["id"].(string); ok && pID != "" {
		newID = pID
	} else if idGen != nil {
		newID = idGen()
	} else {
		newID = uuid.NewString()
	}
	cloned["id"] = newID
	if err := checkUniquenessLocked(coll, "", cloned, uniqueFields, uniqueTuples); err != nil {
		return "", false, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	cloned["createdAt"] = now
	cloned["updatedAt"] = now
	coll[newID] = cloned
	m.indexOnInsert(cKey, newID, cloned)
	for k, v := range DeepCloneDoc(cloned) {
		payload[k] = v
	}
	return newID, false, nil
}

// MutateUnderLock atomically reads, transforms, and persists a document under a single write lock.
func (m *MemoryStateStore) MutateUnderLock(ctx context.Context, collection, id string, mutator func(doc map[string]any) error) (map[string]any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	cKey := m.resolveCollection(ctx, collection)
	coll, exists := m.store[cKey]
	if !exists {
		return nil, shared.ErrNotFound
	}
	actualKey, exists := MatchEntityKey(coll, id)
	if !exists {
		return nil, shared.ErrNotFound
	}
	oldDoc := coll[actualKey]
	working := DeepCloneDoc(oldDoc)
	if err := mutator(working); err != nil {
		return nil, err
	}
	working["id"] = actualKey
	working["updatedAt"] = time.Now().UTC().Format(time.RFC3339)
	coll[actualKey] = working
	m.indexOnUpdate(cKey, actualKey, oldDoc, working)
	return DeepCloneDoc(working), nil
}
