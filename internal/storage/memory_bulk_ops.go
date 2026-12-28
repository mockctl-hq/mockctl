package storage

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

// BulkDelete atomically deletes multiple IDs under a single write lock using staged validation.
func (m *MemoryStateStore) BulkDelete(ctx context.Context, collection string, ids []string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	cKey := m.resolveCollection(ctx, collection)
	coll, exists := m.store[cKey]
	if !exists {
		return 0, nil
	}
	policy := shared.DeletePolicyFromContext(ctx)

	staged := make(map[string]map[string]map[string]any, len(m.store))
	for k, docs := range m.store {
		staged[k] = make(map[string]map[string]any, len(docs))
		for did, doc := range docs {
			staged[k][did] = DeepCloneDoc(doc)
		}
	}

	deleted := 0
	for _, id := range ids {
		actualKey, found := MatchEntityKey(staged[cKey], id)
		if !found {
			continue
		}
		if err := handleRelationalDelete(staged, cKey, actualKey, collection, id, policy); err != nil {
			return 0, err
		}
		deleted++
	}
	m.store = staged
	for _, id := range ids {
		if doc, ok := coll[id]; ok {
			m.indexOnDelete(cKey, id, doc)
		}
	}
	return deleted, nil
}

// BulkPatch atomically applies partial updates to multiple records from an array under a single write lock.
func (m *MemoryStateStore) BulkPatch(ctx context.Context, collection string, patches []map[string]any) ([]map[string]any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	cKey := m.resolveCollection(ctx, collection)
	coll, exists := m.store[cKey]
	if !exists {
		return nil, shared.ErrNotFound
	}
	now := time.Now().UTC().Format(time.RFC3339)
	stagedDocs := make(map[string]map[string]any, len(patches))
	updated := make([]map[string]any, 0, len(patches))
	for _, p := range patches {
		id := ""
		if v, ok := p["id"]; ok {
			id = fmt.Sprint(v)
		}
		if id == "" {
			for k, v := range p {
				if strings.HasSuffix(strings.ToLower(k), "id") && v != nil {
					id = fmt.Sprint(v)
					break
				}
			}
		}
		if id == "" {
			return nil, shared.ErrInvalidPayload
		}
		actualKey, ok := MatchEntityKey(coll, id)
		if !ok {
			return nil, shared.ErrNotFound
		}
		baseDoc := stagedDocs[actualKey]
		if baseDoc == nil {
			baseDoc = coll[actualKey]
		}
		merged := deepMerge(DeepCloneDoc(baseDoc), DeepCloneDoc(p))
		merged["id"] = actualKey
		merged["updatedAt"] = now
		stagedDocs[actualKey] = merged
		updated = append(updated, DeepCloneDoc(merged))
	}
	for actualKey, merged := range stagedDocs {
		oldDoc := coll[actualKey]
		coll[actualKey] = merged
		m.indexOnUpdate(cKey, actualKey, oldDoc, merged)
	}
	return updated, nil
}

// RunTransaction executes fn against a deep-cloned staging store under a single exclusive write lock.
func (m *MemoryStateStore) RunTransaction(ctx context.Context, fn func(staged map[string]map[string]map[string]any) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	staged := make(map[string]map[string]map[string]any, len(m.store))
	for coll, docs := range m.store {
		staged[coll] = make(map[string]map[string]any, len(docs))
		for id, doc := range docs {
			staged[coll][id] = DeepCloneDoc(doc)
		}
	}
	if err := fn(staged); err != nil {
		return err
	}
	m.store = staged
	m.rebuildAllIndexesLocked()
	return nil
}

// PurgeExpired removes ephemeral TTL-expired records from all collections under write lock.
func (m *MemoryStateStore) PurgeExpired() int {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now().UTC()
	purged := 0
	for cKey, docs := range m.store {
		for id, doc := range docs {
			raw, ok := doc["_expiresAt"]
			if !ok || raw == nil {
				continue
			}
			expired := false
			switch v := raw.(type) {
			case string:
				if t, err := time.Parse(time.RFC3339, v); err == nil && now.After(t) {
					expired = true
				}
			case float64:
				if now.UnixMilli() > int64(v) {
					expired = true
				}
			}
			if expired {
				delete(docs, id)
				m.indexOnDelete(cKey, id, doc)
				purged++
			}
		}
	}
	return purged
}

// StartTTLSweeper launches a periodic background ticker purging expired records until stopCh closes.
func (m *MemoryStateStore) StartTTLSweeper(stopCh <-chan struct{}, interval time.Duration) {
	if interval <= 0 {
		interval = 1 * time.Second
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				m.PurgeExpired()
			}
		}
	}()
}
