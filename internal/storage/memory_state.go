package storage

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

const maxDocsPerCollection = 10000

// MemoryStateStore implements shared.StateStore with an ephemeral, thread-safe map.
type MemoryStateStore struct {
	mu            sync.RWMutex
	store         map[string]map[string]map[string]any
	maxRecords    int
	indexes       map[string]map[string]map[string][]string
	indexedFields map[string]map[string]bool
}

// NewMemoryStateStore initializes an empty state store.
func NewMemoryStateStore() *MemoryStateStore {
	return &MemoryStateStore{
		store:         make(map[string]map[string]map[string]any),
		maxRecords:    10000,
		indexes:       make(map[string]map[string]map[string][]string),
		indexedFields: make(map[string]map[string]bool),
	}
}

// SetMaxRecords sets the capacity bound per collection (RFC 6.225). 0 = unlimited.
func (m *MemoryStateStore) SetMaxRecords(max int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if max <= 0 {
		m.maxRecords = -1
		return
	}
	m.maxRecords = max
}

// MaxRecords returns the collection capacity limit (0 indicates unlimited).
func (m *MemoryStateStore) MaxRecords() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.maxRecords < 0 {
		return 0
	}
	if m.maxRecords == 0 {
		return maxDocsPerCollection
	}
	return m.maxRecords
}

func (m *MemoryStateStore) resolveCollection(ctx context.Context, collection string) string {
	key := collection
	if sess := shared.SessionFromContext(ctx); sess != "" {
		key = "__sess:" + sess + ":" + collection
	}
	if _, ok := m.store[key]; ok {
		return key
	}
	if strings.Contains(collection, "/") {
		parts := strings.Split(collection, "/")
		lastSeg := parts[len(parts)-1]
		lastSegKey := lastSeg
		if sess := shared.SessionFromContext(ctx); sess != "" {
			lastSegKey = "__sess:" + sess + ":" + lastSeg
		}
		if _, ok := m.store[lastSegKey]; ok {
			return lastSegKey
		}
	}
	return key
}

func (m *MemoryStateStore) Insert(ctx context.Context, collection string, id string, payload map[string]any) error {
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

	if id == "" {
		// Attempt to extract from payload, otherwise generate
		if payloadID, ok := payload["id"].(string); ok && payloadID != "" {
			id = payloadID
		} else {
			id = uuid.NewString()
			payload["id"] = id
		}
	} else {
		payload["id"] = id
	}

	if _, exists := m.store[cKey][id]; exists {
		return shared.ErrAlreadyExists
	}

	cloned := DeepCloneDoc(payload)
	cloned["createdAt"] = time.Now().UTC().Format(time.RFC3339)
	cloned["updatedAt"] = cloned["createdAt"]

	m.store[cKey][id] = cloned
	m.indexOnInsert(cKey, id, cloned)
	return nil
}

func (m *MemoryStateStore) Get(ctx context.Context, collection string, id string) (map[string]any, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	cKey := m.resolveCollection(ctx, collection)
	coll, exists := m.store[cKey]
	if !exists {
		return nil, shared.ErrNotFound
	}

	actualKey, exists := MatchEntityKey(coll, id)
	if !exists {
		return nil, shared.ErrNotFound
	}

	return DeepCloneDoc(coll[actualKey]), nil
}

func (m *MemoryStateStore) List(ctx context.Context, collection string) ([]map[string]any, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	cKey := m.resolveCollection(ctx, collection)
	coll, exists := m.store[cKey]
	if !exists {
		return nil, shared.ErrNotFound
	}

	// Deterministic ordering: map iteration is random in Go, which made
	// collection responses (and their ETags) unstable across identical GETs.
	keys := make([]string, 0, len(coll))
	for k := range coll {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	results := make([]map[string]any, 0, len(coll))
	for _, k := range keys {
		results = append(results, DeepCloneDoc(coll[k]))
	}

	return results, nil
}

func (m *MemoryStateStore) Reset(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if sess := shared.SessionFromContext(ctx); sess != "" {
		prefix := "__sess:" + sess + ":"
		for k := range m.store {
			if strings.HasPrefix(k, prefix) {
				delete(m.store, k)
			}
		}
		return nil
	}

	m.store = make(map[string]map[string]map[string]any)
	m.indexes = make(map[string]map[string]map[string][]string)
	return nil
}

// ResetCollectionWithContext clears documents in a single collection respecting tenant session.
func (m *MemoryStateStore) ResetCollectionWithContext(ctx context.Context, collection string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.store, m.resolveCollection(ctx, collection))
}
