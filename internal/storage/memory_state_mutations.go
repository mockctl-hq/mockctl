package storage

import (
	"context"
	"time"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

func (m *MemoryStateStore) Update(ctx context.Context, collection string, id string, payload map[string]any) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	cKey := m.resolveCollection(ctx, collection)
	coll, exists := m.store[cKey]
	if !exists {
		return shared.ErrNotFound
	}

	payloadID := ""
	if pID, ok := payload["id"].(string); ok {
		payloadID = pID
	}
	actualKey, exists := ResolveUpdateKey(coll, id, payloadID)
	if !exists {
		return shared.ErrNotFound
	}

	cloned := DeepCloneDoc(payload)
	if cloned == nil {
		cloned = make(map[string]any)
	}
	// Preserve createdAt / created_at if present in the old doc
	if oldDoc, ok := coll[actualKey]; ok {
		for _, ck := range []string{"createdAt", "created_at"} {
			if cVal, has := oldDoc[ck]; has {
				cloned[ck] = cVal
			}
		}
	}

	cloned["updatedAt"] = time.Now().UTC().Format(time.RFC3339)

	newID := actualKey
	if pID, ok := cloned["id"].(string); ok && pID != "" {
		newID = pID
	}

	oldDoc := coll[actualKey]
	if newID != actualKey {
		if _, exists := MatchEntityKey(coll, newID); exists {
			return shared.ErrConflict
		}
		policy := shared.UpdatePolicyFromContext(ctx)
		err := handleRelationalUpdate(m.store, cKey, actualKey, newID, collection, policy, cloned)
		if err == nil {
			m.indexOnUpdate(cKey, newID, oldDoc, cloned)
		}
		return err
	}

	cloned["id"] = actualKey
	m.store[cKey][actualKey] = cloned
	m.indexOnUpdate(cKey, actualKey, oldDoc, cloned)
	return nil
}

func (m *MemoryStateStore) Patch(ctx context.Context, collection string, id string, partial map[string]any) error {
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

	existing := coll[actualKey]
	merged := deepMerge(existing, partial)
	merged["updatedAt"] = time.Now().UTC().Format(time.RFC3339)

	// Re-resolve against the merged doc's id: if it identifies a different
	// doc that also matches the path id (duplicate business keys), re-base
	// the merge on that doc so Get→Patch round-trips stay consistent.
	if pID, ok := merged["id"].(string); ok && pID != "" {
		if resolvedKey, ok2 := ResolveUpdateKey(coll, id, pID); ok2 && resolvedKey != actualKey {
			actualKey = resolvedKey
			existing = coll[actualKey]
			merged = deepMerge(existing, partial)
			merged["updatedAt"] = time.Now().UTC().Format(time.RFC3339)
		}
	}

	newID := actualKey
	if pID, ok := merged["id"].(string); ok && pID != "" {
		newID = pID
	}

	if newID != actualKey {
		if _, exists := MatchEntityKey(coll, newID); exists {
			return shared.ErrConflict
		}
		policy := shared.UpdatePolicyFromContext(ctx)
		err := handleRelationalUpdate(m.store, cKey, actualKey, newID, collection, policy, merged)
		if err == nil {
			m.indexOnUpdate(cKey, newID, existing, merged)
		}
		return err
	}

	merged["id"] = actualKey
	m.store[cKey][actualKey] = merged
	m.indexOnUpdate(cKey, actualKey, existing, merged)
	return nil
}

func (m *MemoryStateStore) Delete(ctx context.Context, collection string, id string) error {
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
	oldDoc := coll[actualKey]

	policy := shared.DeletePolicyFromContext(ctx)
	err := handleRelationalDelete(m.store, cKey, actualKey, collection, id, policy)
	if err == nil {
		m.indexOnDelete(cKey, actualKey, oldDoc)
	}
	return err
}
